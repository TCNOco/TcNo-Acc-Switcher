package shortcuts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"TcNo-Acc-Switcher/internal/basic"
	"TcNo-Acc-Switcher/internal/crashlog"
	"TcNo-Acc-Switcher/internal/paths"
	"TcNo-Acc-Switcher/internal/platform"
	"TcNo-Acc-Switcher/internal/security"
	"TcNo-Acc-Switcher/internal/stats"
	"TcNo-Acc-Switcher/internal/steam"
	"TcNo-Acc-Switcher/internal/winutil"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type Service struct {
	ps *platform.PlatformService

	mu       sync.Mutex
	scanBusy map[string]struct{}
}

func NewService(ps *platform.PlatformService) *Service {
	return &Service{
		ps:       ps,
		scanBusy: map[string]struct{}{},
	}
}

func (s *Service) buildDTOs(platformKey string) ([]ShortcutDTO, error) {
	platformKey = strings.TrimSpace(platformKey)
	entries, err := loadEntries(platformKey)
	if err != nil {
		return nil, err
	}
	out := make([]ShortcutDTO, 0, len(entries))
	for _, e := range entries {
		fn := strings.TrimSpace(e.FileName)
		if fn == "" {
			continue
		}
		low := strings.ToLower(fn)
		customized := e.Override != nil && e.Override.Target != ""
		target := ""
		if customized {
			target = overrideTargetExe(e.Override)
		} else {
			target = shortcutTargetExe(platformKey, fn)
		}
		out = append(out, ShortcutDTO{
			FileName:      fn,
			DisplayName:   removeShortcutExt(fn),
			IconURL:       iconPublicURL(platformKey, fn),
			Pinned:        e.Pinned,
			IsPlatformExe: false,
			IsURL:         strings.HasSuffix(low, ".url"),
			TargetExe:     target,
			Customized:    customized,
		})
	}
	return out, nil
}

func (s *Service) emitUpdated(platformKey string) {
	app := application.Get()
	if app == nil {
		return
	}
	list, err := s.buildDTOs(platformKey)
	if err != nil {
		list = nil
	}
	sc, hot := 0, 0
	for _, x := range list {
		sc++
		if x.Pinned {
			hot++
		}
	}
	_ = stats.SyncPlatformCounts(platformKey, -1, sc, hot)
	app.Event.Emit(UpdatedEvent, ListPayload{PlatformKey: platformKey, Shortcuts: list})
}

func (s *Service) ListShortcuts(platformKey string) ([]ShortcutDTO, error) {
	if err := security.RequireUnlocked(); err != nil {
		return nil, err
	}
	return s.buildDTOs(strings.TrimSpace(platformKey))
}

func (s *Service) ScanShortcuts(platformKey string) error {
	platformKey = strings.TrimSpace(platformKey)
	if platformKey == "" || security.AppLocked() {
		return nil
	}
	s.mu.Lock()
	if _, ok := s.scanBusy[platformKey]; ok {
		s.mu.Unlock()
		return nil
	}
	s.scanBusy[platformKey] = struct{}{}
	s.mu.Unlock()

	go func() {
		defer crashlog.Capture()
		defer func() {
			s.mu.Lock()
			delete(s.scanBusy, platformKey)
			s.mu.Unlock()
		}()
		_ = s.reconcile(platformKey)
	}()
	return nil
}

func (s *Service) RunShortcut(platformKey, fileName string, admin bool, selectedUniqueID string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	platformKey = strings.TrimSpace(platformKey)
	selectedUniqueID = strings.TrimSpace(selectedUniqueID)
	if selectedUniqueID == "" {
		return RunShortcut(platformKey, fileName, admin)
	}

	needSwap := true
	if strings.EqualFold(platformKey, "Steam") {
		if active, err := steam.CurrentLiveSteamID64(); err == nil {
			needSwap = active == "" || !strings.EqualFold(strings.TrimSpace(active), selectedUniqueID)
		}
	} else {
		active, err := basic.CurrentLiveUniqueID(basic.FlowDeps{PS: s.ps}, platformKey)
		if err != nil {
			needSwap = true
		} else {
			needSwap = active == "" || !strings.EqualFold(strings.TrimSpace(active), selectedUniqueID)
		}
	}

	if needSwap {
		if strings.EqualFold(platformKey, "Steam") {
			if err := steam.SwapToAccount(selectedUniqueID, -1, nil); err != nil {
				return err
			}
		} else {
			if err := basic.SwapTo(basic.FlowDeps{PS: s.ps}, platformKey, selectedUniqueID, nil); err != nil {
				return err
			}
		}
	}
	return RunShortcut(platformKey, fileName, admin)
}

func (s *Service) CreateAccountShortcut(platformKey, uniqueID, displayName, stateSuffix, stateTitle, accountLogin string) (ShortcutResult, error) {
	if err := security.RequireUnlocked(); err != nil {
		return ShortcutResult{}, err
	}
	return CreateAccountShortcut(platformKey, uniqueID, displayName, stateSuffix, stateTitle, accountLogin)
}

func (s *Service) CreateGameAccountShortcut(platformKey, uniqueID, accountDisplayName, accountLogin, gameFileName string) (ShortcutResult, error) {
	if err := security.RequireUnlocked(); err != nil {
		return ShortcutResult{}, err
	}
	return CreateGameAccountShortcut(platformKey, uniqueID, accountDisplayName, accountLogin, gameFileName)
}

func (s *Service) ResolveAccountShortcutStem(platformKey, uniqueID, displayName, accountLogin string) string {
	if security.AppLocked() {
		return ""
	}
	return ResolvedAccountShortcutStem(platformKey, uniqueID, displayName, accountLogin)
}

func (s *Service) CreatePlatformShortcut(platformKey string) (ShortcutResult, error) {
	if err := security.RequireUnlocked(); err != nil {
		return ShortcutResult{}, err
	}
	return CreatePlatformShortcut(platformKey)
}

func (s *Service) DeletePlatformShortcut(platformKey string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	return DeletePlatformShortcut(platformKey)
}

func (s *Service) PlatformShortcutExists(platformKey string) (bool, error) {
	if err := security.RequireUnlocked(); err != nil {
		return false, err
	}
	return PlatformShortcutExists(platformKey)
}

func (s *Service) ReportSVGRenderResult(id, pngBase64, errMsg string) {
	winutil.DeliverSVGRenderResult(id, pngBase64, errMsg)
}

func (s *Service) HideShortcut(platformKey, fileName string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	if err := HideShortcut(platformKey, fileName); err != nil {
		return err
	}
	s.emitUpdated(strings.TrimSpace(platformKey))
	return nil
}

func (s *Service) SaveShortcutOrder(platformKey string, pinned, dropdown []string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	platformKey = strings.TrimSpace(platformKey)
	cur, err := loadEntries(platformKey)
	if err != nil {
		return err
	}
	want := make(map[string]struct{}, len(cur))
	overrides := make(map[string]*platform.ShortcutOverride)
	for _, e := range cur {
		low := strings.ToLower(strings.TrimSpace(e.FileName))
		want[low] = struct{}{}
		if e.Override != nil {
			overrides[low] = e.Override
		}
	}
	seen := make(map[string]struct{})
	var norm []platform.GameShortcutEntry
	for _, raw := range pinned {
		fn := filepath.Base(strings.TrimSpace(raw))
		if fn == "" {
			continue
		}
		low := strings.ToLower(fn)
		if _, ok := want[low]; !ok {
			return fmt.Errorf("unknown shortcut in pinned list: %s", fn)
		}
		if _, dup := seen[low]; dup {
			return fmt.Errorf("duplicate shortcut: %s", fn)
		}
		seen[low] = struct{}{}
		norm = append(norm, platform.GameShortcutEntry{FileName: fn, Pinned: true, Override: overrides[low]})
	}
	for _, raw := range dropdown {
		fn := filepath.Base(strings.TrimSpace(raw))
		if fn == "" {
			continue
		}
		low := strings.ToLower(fn)
		if _, ok := want[low]; !ok {
			return fmt.Errorf("unknown shortcut in dropdown list: %s", fn)
		}
		if _, dup := seen[low]; dup {
			return fmt.Errorf("duplicate shortcut: %s", fn)
		}
		seen[low] = struct{}{}
		norm = append(norm, platform.GameShortcutEntry{FileName: fn, Pinned: false, Override: overrides[low]})
	}
	if len(seen) != len(want) {
		return fmt.Errorf("order must include every shortcut exactly once")
	}
	if err := saveEntries(platformKey, norm); err != nil {
		return err
	}
	s.emitUpdated(platformKey)
	return nil
}

func (s *Service) OpenShortcutFolder(platformKey string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	platformKey = strings.TrimSpace(platformKey)
	root, err := paths.LoginCacheDir(platformKey)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "Shortcuts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return platform.OpenPathInFileManager(dir)
}
