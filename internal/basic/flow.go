package basic

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"TcNo-Acc-Switcher/internal/fsutil"
	"TcNo-Acc-Switcher/internal/paths"
	"TcNo-Acc-Switcher/internal/platform"
	"TcNo-Acc-Switcher/internal/security"
	"TcNo-Acc-Switcher/internal/stability"
	"TcNo-Acc-Switcher/internal/stats"
	"TcNo-Acc-Switcher/internal/tray"
	"TcNo-Acc-Switcher/internal/winutil"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type FlowDeps struct {
	PS *platform.PlatformService
}

type FlowContext struct {
	PlatformKey string
	Descriptor  platform.Descriptor
	Settings    platform.PlatformSettings
	Folder      string
	PathCtx     platform.PathTokenContext
}

const (
	electronKillForegroundWait   = 20 * time.Second
	electronKillForegroundSettle = 450 * time.Millisecond
)

func PrepareFlow(deps FlowDeps, platformKey string) (FlowContext, error) {
	migrateLegacyAccountLayouts(platformKey)
	d, err := readDescriptor(platformKey)
	if err != nil {
		return FlowContext{}, err
	}
	ps, err := platform.LoadPlatformSettings(platformKey)
	if err != nil {
		return FlowContext{}, err
	}
	folder, err := resolveExeFolder(deps, platformKey)
	if err != nil {
		return FlowContext{}, err
	}
	return FlowContext{
		PlatformKey: platformKey,
		Descriptor:  d,
		Settings:    ps,
		Folder:      folder,
		PathCtx:     platform.PathTokenContext{PlatformFolder: folder},
	}, nil
}

func readDescriptor(platformKey string) (platform.Descriptor, error) {
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return platform.Descriptor{}, err
	}
	raw, err := platform.LoadPlatformsJSON(exeDir)
	if err != nil {
		return platform.Descriptor{}, err
	}
	return platform.ParseDescriptor(raw, platformKey)
}

func resolveExeFolder(deps FlowDeps, platformKey string) (string, error) {
	if deps.PS == nil {
		return "", fmt.Errorf("platform service not set")
	}
	return deps.PS.GetPlatformInstallFolder(platformKey)
}

func CurrentLiveUniqueID(deps FlowDeps, platformKey string) (string, error) {
	platformKey = strings.TrimSpace(platformKey)
	if platformKey == "" {
		return "", nil
	}
	d, err := readDescriptor(platformKey)
	if err != nil {
		return "", err
	}
	folder, err := resolveExeFolder(deps, platformKey)
	if err != nil {
		return "", err
	}
	u, err := ReadUniqueID(platformKey, d, folder)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(u), nil
}

func SaveCurrent(deps FlowDeps, platformKey, accountName string) (err error) {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	defer finishActionBarStatus(&err)
	platform.EmitActionBarStatusI18n("Status_Init")
	closeSharedLevelDBHandles("SaveCurrent.begin")
	defer closeSharedLevelDBHandles("SaveCurrent.end")

	fc, err := PrepareFlow(deps, platformKey)
	if err != nil {
		return err
	}

	wasRunning := false
	if fc.Descriptor.ExitBeforeInteract || fc.Descriptor.ExitBeforeSave {
		wasRunning, err = winutil.ProcessImageRunning(fc.Descriptor.ExesToEnd)
		if err != nil {
			return err
		}
		if err := killPlatformExes(deps, fc); err != nil {
			return err
		}
	}
	platform.EmitActionBarStatusI18n("Status_ActionBar_SavingSession")

	return runSaveWithRelaunch(wasRunning, fc.Settings.AutoStart,
		func() error { return saveCurrentAfterKill(deps, accountName, fc) },
		func() error { return launchBasicNoStatus(deps, platformKey, nil) },
		func(err error) {
			logFlow().Warn("launcher could not restart after saving", "platform", platformKey, "err", err)
			reportFlowWarning("Toast_LaunchFailed", err.Error())
		})
}

func saveCurrentAfterKill(deps FlowDeps, accountName string, fc FlowContext) error {
	accountName = paths.WindowsFileName(strings.TrimSpace(accountName), 200)
	if accountName == "" {
		return fmt.Errorf("account name is empty or invalid after normalization")
	}
	if err := validateLiveLoginFiles(fc.Descriptor, fc.PathCtx); err != nil {
		return err
	}
	platform.EmitActionBarStatusI18n("Status_GetUniqueId")
	uid, err := ensureUniqueIDOnSave(fc.PlatformKey, fc.Descriptor, fc.PathCtx)
	if err != nil {
		return err
	}
	if strings.TrimSpace(uid) == "" {
		return fmt.Errorf("no current account ID found; sign in to the launcher before saving")
	}

	idsFileData, err := readIdsFile(fc.PlatformKey)
	if err != nil {
		return err
	}
	normalizeTagMaps(&idsFileData)
	if err := validateAccountSaveName(idsFileData.IDs, uid, accountName); err != nil {
		return err
	}

	normalDestRoot, err := accountCacheDir(fc.PlatformKey, accountName)
	if err != nil {
		return err
	}
	save, err := security.BeginAccountSave(fc.PlatformKey, uid, accountName, normalDestRoot)
	if err != nil {
		return err
	}
	defer security.CleanupAccountSave(save)
	destRoot := save.DestRoot
	if err := os.MkdirAll(destRoot, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", destRoot, err)
	}

	if isCredentialSessionFlow(fc) {
		if err := saveCredentialSessionSnapshot(destRoot, uid, fc); err != nil {
			return err
		}
	}

	regDump := map[string]regDumpEntry{}

	platform.EmitActionBarStatusI18n("Status_CopyingFiles")
	logLoginFilesOrder("saveCurrentAfterKill", fc)
	if !isCredentialSessionFlow(fc) {
		for liveKey, cacheRel := range fc.Descriptor.LoginFiles {
			if err := saveLoginEntry(fc, strings.TrimSpace(liveKey), cacheRel, destRoot, regDump); err != nil {
				return err
			}
		}
		if strings.EqualFold(strings.TrimSpace(fc.Descriptor.UniqueIdMethod), "REGKEY") {
			if err := saveUniqueIDRegistry(fc, regDump); err != nil {
				return err
			}
		}
	}

	if err := writeRegistryDump(destRoot, regDump); err != nil {
		return err
	}

	if err := validateSavedLoginFiles(fc, destRoot); err != nil {
		return err
	}
	if err := security.CommitAccountSave(save, normalDestRoot); err != nil {
		return err
	}

	ids, err := readIDs(fc.PlatformKey)
	if err != nil {
		return err
	}
	ids[uid] = accountName
	if err := writeIDs(fc.PlatformKey, ids); err != nil {
		return err
	}
	if err := touchLastUsed(fc.PlatformKey, uid); err != nil {
		return err
	}
	syncBasicTrayKnownAccountsFor(fc.PlatformKey, ids)

	platform.EmitActionBarStatusI18n("Status_HandlingImage")
	return queueAutomatedProfileImage(fc.PlatformKey, uid, accountName, fc.Descriptor, fc.Folder)
}

// saveLoginEntry copies one LoginFiles entry into the account cache: a Windows
// credential is sealed into its own file, a registry value or key goes into
// regDump, a JSON_SELECT fragment and a file or folder go under destRoot.
func saveLoginEntry(fc FlowContext, liveKey, cacheRel, destRoot string, regDump map[string]regDumpEntry) error {
	switch {
	case isCRED(liveKey):
		return saveCredentialLoginEntry(liveKey, cacheRel, destRoot)
	case isREG(liveKey):
		return saveRegistryLoginEntry(fc, liveKey, regDump)
	case isJSONSelect(liveKey):
		return saveJSONSelectLoginEntry(fc, liveKey, cacheRel, destRoot)
	default:
		return saveFileLoginEntry(fc, liveKey, cacheRel, destRoot)
	}
}

func regDumpValues(cells map[string]struct {
	Val any
	Typ uint32
}) regDumpEntry {
	inner := make(map[string]regDumpEntry, len(cells))
	for name, cell := range cells {
		inner[name] = regDumpEntry{V: registryValueStringForDump(cell.Val), T: cell.Typ}
	}
	return regDumpEntry{Values: inner}
}

func saveRegistryLoginEntry(fc FlowContext, liveKey string, regDump map[string]regDumpEntry) error {
	required := fc.Descriptor.AllFilesRequired
	platform.EmitActionBarStatusI18n("Status_UpdatingRegistry")
	enc := stripREG(liveKey)
	if kp, ok := winutil.RegistryKeyPathForAllValuesSpecifier(enc); ok {
		all, err := winutil.RegistryReadAllValuesInKey(kp)
		if err != nil {
			if required {
				return fmt.Errorf("registry read all values %s: %w", liveKey, err)
			}
			logFlow().Debug("skipping optional registry enumerate failure", "key", liveKey, "err", err)
			return nil
		}
		regDump[liveKey] = regDumpValues(all)
		return nil
	}
	if kp, vglob, ok := splitRegistryKeyPathAndValueGlob(enc); ok {
		matched, err := winutil.RegistryReadValuesMatchingNameGlob(kp, vglob)
		if err != nil {
			if required {
				return fmt.Errorf("registry read glob values %s: %w", liveKey, err)
			}
			logFlow().Debug("skipping optional registry glob read failure", "key", liveKey, "err", err)
			return nil
		}
		if len(matched) == 0 && required {
			return fmt.Errorf("registry glob %s matched no values", liveKey)
		}
		regDump[liveKey] = regDumpValues(matched)
		return nil
	}
	v, typ, err := winutil.RegistryRead(enc)
	if err != nil {
		if required {
			return fmt.Errorf("registry read %s: %w", liveKey, err)
		}
		logFlow().Debug("skipping optional registry read failure", "key", liveKey, "err", err)
		return nil
	}
	regDump[liveKey] = regDumpEntry{V: registryValueStringForDump(v), T: typ}
	return nil
}

func saveJSONSelectLoginEntry(fc FlowContext, liveKey, cacheRel, destRoot string) error {
	first, last := false, false
	var fp, jp, delimiter string
	var ok bool
	switch {
	case isJSONSelectFirst(liveKey):
		first = true
		fp, jp, delimiter, ok = parseJSONSelectWithDelimiter("JSON_SELECT_FIRST", liveKey)
	case isJSONSelectLast(liveKey):
		last = true
		fp, jp, delimiter, ok = parseJSONSelectWithDelimiter("JSON_SELECT_LAST", liveKey)
	default:
		fp, jp, ok = parseJSONSelectPlain(liveKey)
	}
	if !ok {
		return fmt.Errorf("bad JSON_SELECT key")
	}
	fp = expandPlatformPath(fp, fc.Folder, fc.PathCtx)
	emitUpdatingFileStatus(fp)
	data, err := os.ReadFile(fp)
	if err != nil {
		if fc.Descriptor.AllFilesRequired {
			return fmt.Errorf("read %s: %w", fp, err)
		}
		logFlow().Debug("skipping missing optional login file", "path", fp, "err", err)
		return nil
	}
	chunk, err := json.Marshal(selectJSONLoginValue(gjson.GetBytes(data, jp), first, last, delimiter))
	if err != nil {
		return err
	}
	dst := filepath.Join(destRoot, filepath.FromSlash(cacheRel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
	}
	if err := fsutil.WriteFileAtomic(dst, chunk, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	logFlow().Debug("wrote login fragment cache", "dst", dst)
	return nil
}

// selectJSONLoginValue returns the selected value as text. JSON_SELECT_FIRST and
// JSON_SELECT_LAST pick one element of an array, or one part of a delimited string
// (comma by default); plain JSON_SELECT keeps the whole value.
func selectJSONLoginValue(res gjson.Result, first, last bool, delimiter string) string {
	selected := strings.TrimSpace(res.String())
	if !first && !last {
		return selected
	}
	if res.IsArray() && len(res.Array()) > 0 {
		a := res.Array()
		if first {
			return strings.TrimSpace(a[0].String())
		}
		return strings.TrimSpace(a[len(a)-1].String())
	}
	if selected == "" {
		return selected
	}
	if delimiter == "" {
		delimiter = ","
	}
	parts := strings.Split(selected, delimiter)
	if first {
		return strings.TrimSpace(parts[0])
	}
	return strings.TrimSpace(parts[len(parts)-1])
}

func saveFileLoginEntry(fc FlowContext, liveKey, cacheRel, destRoot string) error {
	required := fc.Descriptor.AllFilesRequired
	src := expandPlatformPath(liveKey, fc.Folder, fc.PathCtx)
	dst := filepath.Join(destRoot, filepath.FromSlash(cacheRel))
	emitUpdatingFileStatus(src)
	if hasGlobPattern(src) {
		matches, _ := filepath.Glob(src)
		globDestRoot := globDestinationRoot(destRoot, cacheRel)
		if err := os.MkdirAll(globDestRoot, 0o755); err != nil {
			return fmt.Errorf("mkdir %s: %w", globDestRoot, err)
		}
		for _, m := range matches {
			st, err := os.Stat(m)
			if err != nil {
				if required {
					return fmt.Errorf("stat %s: %w", m, err)
				}
				logFlow().Debug("glob match missing", "path", m, "err", err)
				continue
			}
			if st.IsDir() {
				if err := copyDir(m, filepath.Join(globDestRoot, filepath.Base(m))); err != nil && required {
					return err
				}
				continue
			}
			if err := copyFileToDir(m, globDestRoot); err != nil && required {
				return err
			}
		}
		return nil
	}
	st, err := os.Stat(src)
	if err != nil {
		if required {
			return fmt.Errorf("login file not found: %s: %w", src, err)
		}
		logFlow().Debug("skipping missing optional login path", "path", src, "err", err)
		return nil
	}
	if st.IsDir() {
		if err := copyDir(src, dst); err != nil {
			return copyOpErr(fc.PlatformKey, "save", src, err)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
	}
	if err := copyFile(src, dst); err != nil {
		return copyOpErr(fc.PlatformKey, "save", src, err)
	}
	return nil
}

// saveUniqueIDRegistry adds a REGKEY unique ID to regDump when LoginFiles did not
// already capture it, so a restore can put the ID back with the login.
func saveUniqueIDRegistry(fc FlowContext, regDump map[string]regDumpEntry) error {
	required := fc.Descriptor.AllFilesRequired
	platform.EmitActionBarStatusI18n("Status_UpdatingRegistry")
	uidKey := strings.TrimSpace(fc.Descriptor.UniqueIdFile)
	enc := stripREG(uidKey)
	if enc == "" {
		return nil
	}
	mapKey := uidKey
	if !isREG(mapKey) {
		mapKey = "REG:" + enc
	}
	if _, exists := regDump[mapKey]; exists {
		return nil
	}
	if kp, vglob, ok := splitRegistryKeyPathAndValueGlob(enc); ok {
		matched, err := winutil.RegistryReadValuesMatchingNameGlob(kp, vglob)
		switch {
		case err != nil:
			if required {
				return fmt.Errorf("registry read unique id %s: %w", uidKey, err)
			}
			logFlow().Debug("skipping optional unique id registry read failure", "key", uidKey, "err", err)
		case len(matched) == 0:
			if required {
				return fmt.Errorf("registry glob unique id %s matched no values", uidKey)
			}
			logFlow().Debug("skipping optional unique id registry glob: no matches", "key", uidKey)
		default:
			regDump[mapKey] = regDumpValues(matched)
		}
		return nil
	}
	v, typ, err := winutil.RegistryRead(enc)
	if err != nil {
		if required {
			return fmt.Errorf("registry read unique id %s: %w", uidKey, err)
		}
		logFlow().Debug("skipping optional unique id registry read failure", "key", uidKey, "err", err)
		return nil
	}
	regDump[mapKey] = regDumpEntry{V: registryValueStringForDump(v), T: typ}
	return nil
}

func writeRegistryDump(destRoot string, regDump map[string]regDumpEntry) error {
	if len(regDump) == 0 {
		return nil
	}
	platform.EmitActionBarStatusI18n("Status_UpdatingRegistry")
	b, err := json.MarshalIndent(regDump, "", "  ")
	if err != nil {
		return err
	}
	regPath := filepath.Join(destRoot, "reg.json")
	if err := fsutil.WriteFileAtomic(regPath, b, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", regPath, err)
	}
	logFlow().Debug("wrote registry dump cache", "path", regPath)
	return nil
}

func ensureUniqueIDOnSave(platformKey string, d platform.Descriptor, ctx platform.PathTokenContext) (string, error) {
	if strings.EqualFold(strings.TrimSpace(d.UniqueIdMethod), "CREATE_ID_FILE") {
		p := platform.ExpandPathTokens(platform.ExpandWindowsPath(d.UniqueIdFile), ctx)
		if data, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(data))) > 0 {
			return strings.TrimSpace(string(data)), nil
		}
		b := make([]byte, 8)
		if _, err := rand.Read(b); err != nil {
			return "", fmt.Errorf("generate unique id: %w", err)
		}
		id := hex.EncodeToString(b)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", wrapNeedsAdminIfPermission(fmt.Errorf("mkdir %s: %w", filepath.Dir(p), err))
		}
		if err := fsutil.WriteFileAtomic(p, []byte(id), 0o644); err != nil {
			return "", wrapNeedsAdminIfPermission(fmt.Errorf("write %s: %w", p, err))
		}
		return id, nil
	}
	return ReadUniqueID(platformKey, d, ctx.PlatformFolder)
}

func Login(deps FlowDeps, fc FlowContext, accountName string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	closeSharedLevelDBHandles("Login.begin")
	defer closeSharedLevelDBHandles("Login.end")

	normalSrcRoot, err := accountCacheDir(fc.PlatformKey, accountName)
	if err != nil {
		return err
	}
	uniqueID := uniqueIDForAccountName(fc.PlatformKey, accountName)
	if isCredentialSessionFlow(fc) {
		restore, cleanup, err := prepareCredentialSessionRestore(fc, accountName, uniqueID)
		if err != nil {
			return err
		}
		defer cleanup()
		return restore()
	}
	srcRoot, cleanup, err := security.AccountRestoreDir(fc.PlatformKey, uniqueID, accountName, normalSrcRoot)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := validateSavedLoginFiles(fc, srcRoot); err != nil {
		return fmt.Errorf("saved session for %q is incomplete: %w", accountName, err)
	}
	regDump, err := readRegistryDump(srcRoot)
	if err != nil {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(fc.Descriptor.UniqueIdMethod), "REGKEY") {
		platform.EmitActionBarStatusI18n("Status_UpdatingRegistry")
		if err := restoreUniqueIDRegistry(fc, regDump, uniqueID); err != nil {
			return err
		}
	}

	logLoginFilesOrder("Login", fc)
	for liveKey, cacheRel := range fc.Descriptor.LoginFiles {
		if err := restoreLoginEntry(fc, strings.TrimSpace(liveKey), cacheRel, srcRoot, regDump); err != nil {
			return err
		}
	}
	return applyConfigOverrides(fc)
}

// uniqueIDForAccountName finds the saved account's unique ID in ids.json, or ""
// when the name is unknown or the file cannot be read.
func uniqueIDForAccountName(platformKey, accountName string) string {
	ids, err := readIDs(platformKey)
	if err != nil {
		return ""
	}
	wantName := strings.TrimSpace(accountName)
	for uid, name := range ids {
		if strings.TrimSpace(name) == wantName {
			return strings.TrimSpace(uid)
		}
	}
	return ""
}

func readRegistryDump(srcRoot string) (map[string]regDumpEntry, error) {
	regData, _ := os.ReadFile(filepath.Join(srcRoot, "reg.json"))
	if len(regData) == 0 {
		return nil, nil
	}
	regDump, err := regDumpFromJSON(regData)
	if err != nil {
		return nil, fmt.Errorf("reg.json: %w", err)
	}
	return regDump, nil
}

// restoreUniqueIDRegistry writes the account's ID back to a REGKEY unique-ID
// value, keeping the value name and type the save captured where it can.
func restoreUniqueIDRegistry(fc FlowContext, regDump map[string]regDumpEntry, targetID string) error {
	uidKey := strings.TrimSpace(fc.Descriptor.UniqueIdFile)
	enc := stripREG(uidKey)
	if enc == "" || targetID == "" {
		return nil
	}
	mapKey := uidKey
	if !isREG(mapKey) {
		mapKey = "REG:" + enc
	}
	if kp, vglob, ok := splitRegistryKeyPathAndValueGlob(enc); ok {
		if bundle, ok := regDump[mapKey]; ok && len(bundle.Values) > 0 {
			if vn := firstValueNameMatchingGlob(bundle.Values, vglob); vn != "" {
				return writeRegistryFromRegDump("REG:"+kp+":"+vn, regDumpEntry{V: targetID, T: bundle.Values[vn].T})
			}
		}
		if vn, _, typ, err := winutil.RegistryReadFirstValueMatchingNameGlob(kp, vglob); err == nil && vn != "" {
			return writeRegistryFromRegDump("REG:"+kp+":"+vn, regDumpEntry{V: targetID, T: typ})
		}
	} else if e, ok := regDumpLookup(regDump, uidKey); ok {
		return writeRegistryFromRegDump(uidKey, regDumpEntry{V: targetID, T: e.T})
	}
	return winutil.RegistryWrite(enc, targetID)
}

// restoreLoginEntry puts one LoginFiles entry back from the account cache.
func restoreLoginEntry(fc FlowContext, liveKey, cacheRel, srcRoot string, regDump map[string]regDumpEntry) error {
	switch {
	case isCRED(liveKey):
		return restoreCredentialLoginEntry(liveKey, cacheRel, srcRoot)
	case isREG(liveKey):
		platform.EmitActionBarStatusI18n("Status_UpdatingRegistry")
		if e, ok := regDumpLookup(regDump, liveKey); ok {
			return writeRegistryFromRegDump(liveKey, e)
		}
		return nil
	case isJSONSelect(liveKey):
		return restoreJSONSelectLoginEntry(fc, liveKey, cacheRel, srcRoot)
	default:
		return restoreFileLoginEntry(fc, liveKey, cacheRel, srcRoot)
	}
}

func restoreJSONSelectLoginEntry(fc FlowContext, liveKey, cacheRel, srcRoot string) error {
	var fp, jp string
	var ok bool
	switch {
	case isJSONSelectFirst(liveKey):
		fp, jp, ok = parseJSONSelect("JSON_SELECT_FIRST", liveKey)
	case isJSONSelectLast(liveKey):
		fp, jp, ok = parseJSONSelect("JSON_SELECT_LAST", liveKey)
	default:
		fp, jp, ok = parseJSONSelectPlain(liveKey)
	}
	if !ok {
		return fmt.Errorf("bad JSON_SELECT")
	}
	fp = expandPlatformPath(fp, fc.Folder, fc.PathCtx)
	emitUpdatingFileStatus(fp)
	cacheFile := filepath.Join(srcRoot, filepath.FromSlash(cacheRel))
	chunk, err := os.ReadFile(cacheFile)
	if err != nil {
		return fmt.Errorf("read %s: %w", cacheFile, err)
	}
	data, err := os.ReadFile(fp)
	if os.IsNotExist(err) {
		data = []byte("{}")
	} else if err != nil {
		return fmt.Errorf("read %s: %w", fp, err)
	}
	ns, err := sjson.SetRawBytes(data, jp, chunk)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(fp), err)
	}
	if err := fsutil.WriteFileAtomic(fp, ns, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", fp, err)
	}
	logFlow().Debug("merged JSON login file", "path", fp)
	return nil
}

func restoreFileLoginEntry(fc FlowContext, liveKey, cacheRel, srcRoot string) error {
	required := fc.Descriptor.AllFilesRequired
	src := filepath.Join(srcRoot, filepath.FromSlash(cacheRel))
	dst := expandPlatformPath(liveKey, fc.Folder, fc.PathCtx)
	emitUpdatingFileStatus(dst)
	if hasGlobPattern(dst) {
		globDstRoot := globPatternBaseDir(dst)
		if err := os.MkdirAll(globDstRoot, 0o755); err != nil {
			return fmt.Errorf("mkdir %s: %w", globDstRoot, err)
		}
		st, err := os.Stat(src)
		if err != nil {
			if required {
				return fmt.Errorf("stat %s: %w", src, err)
			}
			logFlow().Debug("skipping missing optional restore source", "path", src, "err", err)
			return nil
		}
		if !st.IsDir() {
			if err := copyFileToDir(src, globDstRoot); err != nil && required {
				return err
			}
			return nil
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			if required {
				return fmt.Errorf("readdir %s: %w", src, err)
			}
			logFlow().Debug("skipping restore source readdir failure", "path", src, "err", err)
			return nil
		}
		for _, entry := range entries {
			from := filepath.Join(src, entry.Name())
			to := filepath.Join(globDstRoot, entry.Name())
			if entry.IsDir() {
				if err := copyDir(from, to); err != nil && required {
					return err
				}
				continue
			}
			if err := copyFile(from, to); err != nil && required {
				return err
			}
		}
		return nil
	}
	st, err := os.Stat(src)
	if err != nil {
		if required {
			return fmt.Errorf("restore source not found: %s: %w", src, err)
		}
		logFlow().Debug("skipping missing optional restore source", "path", src, "err", err)
		return nil
	}
	if st.IsDir() {
		if err := copyDir(src, dst); err != nil {
			return copyOpErr(fc.PlatformKey, "restore", src, err)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(dst), err)
	}
	if err := copyFile(src, dst); err != nil {
		return copyOpErr(fc.PlatformKey, "restore", src, err)
	}
	return nil
}

func ClearCurrentLogin(deps FlowDeps, fc FlowContext) error {
	if isCredentialSessionFlow(fc) {
		return clearCredentialSession(fc)
	}
	ctx := fc.PathCtx
	folder := fc.Folder
	for _, p := range fc.Descriptor.PathListToClear {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if isCRED(p) {
			if err := clearCredentialLoginEntry(p); err != nil {
				return err
			}
			continue
		}
		if isREG(p) {
			platform.EmitActionBarStatusI18n("Status_UpdatingRegistry")
			enc := stripREG(p)
			if _, ok := winutil.RegistryKeyPathForAllValuesSpecifier(enc); ok {
				_ = winutil.RegistryClearLoginKey(enc, fc.Descriptor.RegDeleteOnClear)
				continue
			}
			if kp, vglob, ok := splitRegistryKeyPathAndValueGlob(enc); ok {
				_ = winutil.RegistryClearValuesMatchingNameGlob(kp, vglob, fc.Descriptor.RegDeleteOnClear)
				continue
			}
			if fc.Descriptor.RegDeleteOnClear {
				_ = winutil.RegistryDelete(enc)
			} else {
				_ = winutil.RegistryWrite(enc, "")
			}
			continue
		}
		if isJSONEmptyValue(p) {
			fp, jp, ok := parseJSONPathAction("JSON_EMPTY_VALUE", p)
			if !ok {
				return fmt.Errorf("bad JSON_EMPTY_VALUE")
			}
			fp = expandPlatformPath(fp, folder, ctx)
			emitUpdatingFileStatus(fp)
			data, err := os.ReadFile(fp)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return fmt.Errorf("read %s: %w", fp, err)
			}
			ns, err := sjson.SetBytes(data, jp, "")
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
				return fmt.Errorf("mkdir %s: %w", filepath.Dir(fp), err)
			}
			if err := fsutil.WriteFileAtomic(fp, ns, 0o644); err != nil {
				return fmt.Errorf("write %s: %w", fp, err)
			}
			logFlow().Debug("cleared JSON value on session clear", "path", fp, "jsonPath", jp)
			continue
		}
		pattern, err := platform.ResolveSafeDeletePattern(p, ctx)
		if err != nil {
			return err
		}
		for _, target := range platform.ExpandDeletePatternMatches(pattern) {
			emitUpdatingFileStatus(target)
			if err := platform.ValidateDeleteTargetPath(target); err != nil {
				return err
			}
			logFlow().Debug("delete on session clear", "path", target)
			if rerr := fsutil.RemoveAllWithRetry(target, 2*time.Second, os.RemoveAll); rerr != nil {
				logFlow().Warn("delete on session clear partial failure (target may be partially removed)", "path", target, "err", rerr)
			}
		}
	}
	return nil
}

func SwapTo(deps FlowDeps, platformKey, uniqueID string, extraLaunchArgs []string) (err error) {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	defer finishActionBarStatus(&err)
	platform.EmitActionBarStatusI18n("Status_Init")
	closeSharedLevelDBHandles("SwapTo.begin")
	defer closeSharedLevelDBHandles("SwapTo.end")

	fc, err := PrepareFlow(deps, platformKey)
	if err != nil {
		return err
	}
	d := fc.Descriptor
	ps := fc.Settings
	folder := fc.Folder
	ids, err := readIDs(platformKey)
	if err != nil {
		return err
	}
	accName, ok := ids[uniqueID]
	if !ok || strings.TrimSpace(accName) == "" {
		return fmt.Errorf("unknown account id")
	}
	platform.EmitActionBarStatusI18n("Status_GetUniqueId")
	cur, curErr := ReadUniqueID(platformKey, d, folder)
	if curErr == nil &&
		strings.TrimSpace(cur) != "" &&
		strings.EqualFold(strings.TrimSpace(cur), strings.TrimSpace(uniqueID)) &&
		len(extraLaunchArgs) == 0 {
		logFlow().Debug("swap short-circuit: already on requested account", "platform", platformKey, "uniqueID", uniqueID)
		return nil
	}
	// Check the destination before closing or clearing the current session.
	if err := validateSavedLoginSession(fc, accName, uniqueID); err != nil {
		return err
	}
	switchFiles, err := resolveSwitchFilesToClear(fc)
	if err != nil {
		return err
	}
	var restorePrepared func() error
	if isCredentialSessionFlow(fc) && shouldRestoreSavedSession(fc, cur, uniqueID, curErr) {
		var cleanup func()
		restorePrepared, cleanup, err = prepareCredentialSessionRestore(fc, accName, uniqueID)
		if err != nil {
			return err
		}
		defer cleanup()
	}
	initialUniqueIDReadFailed := curErr != nil
	if curErr != nil {
		if isCredentialSessionFlow(fc) {
			logFlow().Warn("swap: session unique ID unreadable; will retry after closing launcher", "platform", platformKey, "err", curErr)
		} else {
			logFlow().Warn("swap: current unique ID unreadable; will proceed without saving previous session", "platform", platformKey, "err", curErr)
		}
	}

	if err := killPlatformExes(deps, fc); err != nil {
		return err
	}

	if isCredentialSessionFlow(fc) && initialUniqueIDReadFailed {
		cur, curErr = ReadUniqueID(platformKey, d, folder)
		if curErr != nil {
			logFlow().Warn("swap: session unique ID still unreadable after closing launcher", "platform", platformKey, "err", curErr)
		}
	}
	if curErr == nil && strings.TrimSpace(cur) != "" {
		if prevName, ok := ids[cur]; ok {
			needsFreshSnapshot := !strings.EqualFold(strings.TrimSpace(cur), strings.TrimSpace(uniqueID)) ||
				(isCredentialSessionFlow(fc) && initialUniqueIDReadFailed)
			if needsFreshSnapshot {
				platform.EmitActionBarStatusI18n("Status_ActionBar_SavingSession")
				if err := saveCurrentAfterKill(deps, prevName, fc); err != nil {
					return wrapNeedsAdminIfPermission(err)
				}
			}
		}
	}

	if restorePrepared != nil && shouldRestoreSavedSession(fc, cur, uniqueID, curErr) {
		platform.EmitActionBarStatusI18n("Status_ActionBar_RestoringAccount")
		if err := restorePrepared(); err != nil {
			return wrapNeedsAdminIfPermission(err)
		}
	} else if !isCredentialSessionFlow(fc) {
		platform.EmitActionBarStatusI18n("Status_ActionBar_ClearingSession")
		if err := ClearCurrentLogin(deps, fc); err != nil {
			return wrapNeedsAdminIfPermission(err)
		}
		platform.EmitActionBarStatusI18n("Status_ActionBar_RestoringAccount")
		if err := Login(deps, fc, accName); err != nil {
			return wrapNeedsAdminIfPermission(err)
		}
	}
	clearSwitchFiles(switchFiles)
	_ = touchLastUsed(fc.PlatformKey, uniqueID)
	recordBasicTrayRecent(platformKey, uniqueID)
	stability.OnSuccessfulSwitch(platformKey)
	if err := stats.IncrementSwitches(platformKey); err != nil {
		return err
	}
	platform.TriggerDiscordPresenceRefresh()
	if !ps.AutoStart {
		tray.MaybeHideMainWindow()
		return nil
	}
	platform.EmitActionBarStatusI18nPlatform("Status_StartingPlatform", platformKey)
	if !launchAfterCompletedSwitch(platformKey, func() error { return launchBasicNoStatus(deps, platformKey, extraLaunchArgs) }) {
		return nil
	}
	tray.MaybeHideMainWindow()
	return nil
}

func LaunchBasic(deps FlowDeps, platformKey string, extraLaunchArgs []string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	defer platform.EmitActionBarStatus("")
	platform.EmitActionBarStatusI18nPlatform("Status_StartingPlatform", platformKey)
	return launchBasicNoStatus(deps, platformKey, extraLaunchArgs)
}

func AddNew(deps FlowDeps, platformKey string) (err error) {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	defer finishActionBarStatus(&err)
	platform.EmitActionBarStatusI18n("Status_Init")
	closeSharedLevelDBHandles("AddNew.begin")
	defer closeSharedLevelDBHandles("AddNew.end")

	fc, err := PrepareFlow(deps, platformKey)
	if err != nil {
		return err
	}
	switchFiles, err := resolveSwitchFilesToClear(fc)
	if err != nil {
		return err
	}
	if err := killPlatformExes(deps, fc); err != nil {
		return err
	}
	accounts, err := readIDs(platformKey)
	if err != nil {
		return err
	}
	currentID, readErr := ReadUniqueID(platformKey, fc.Descriptor, fc.Folder)
	if readErr != nil {
		logFlow().Debug("Add New: no active session to refresh", "platform", platformKey, "err", readErr)
		currentID = ""
	}
	if err := resetLoginPreservingKnownSession(currentID, accounts, func(name string) error {
		platform.EmitActionBarStatusI18n("Status_ActionBar_SavingSession")
		return saveCurrentAfterKill(deps, name, fc)
	}, func() error {
		closeSharedLevelDBHandles("AddNew.beforeClear")
		platform.EmitActionBarStatusI18n("Status_ActionBar_ClearingSession")
		return clearLoginForAddNew(deps, fc)
	}); err != nil {
		return err
	}
	clearSwitchFiles(switchFiles)
	if !fc.Settings.AutoStart {
		tray.MaybeHideMainWindow()
		return nil
	}
	platform.EmitActionBarStatusI18nPlatform("Status_StartingPlatform", platformKey)
	if err := launchBasicNoStatus(deps, platformKey, nil); err != nil {
		return err
	}
	tray.MaybeHideMainWindow()
	return nil
}

func LaunchBasicAs(deps FlowDeps, platformKey string, forceAdmin bool, extraLaunchArgs []string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	defer platform.EmitActionBarStatus("")
	platform.EmitActionBarStatusI18nPlatform("Status_StartingPlatform", platformKey)
	return launchBasicNoStatusAs(deps, platformKey, forceAdmin, extraLaunchArgs)
}
