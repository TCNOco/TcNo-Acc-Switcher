package shortcuts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"TcNo-Acc-Switcher/internal/platform"
	"TcNo-Acc-Switcher/internal/security"
	"TcNo-Acc-Switcher/internal/stats"
	"TcNo-Acc-Switcher/internal/winutil"
)

// Errors carry i18n keys, so the frontend can show them as they are.
var (
	ErrShortcutPropsUnsupported = errors.New("Shortcut_Properties_ErrUnsupported")
	ErrShortcutTargetMissing    = errors.New("Shortcut_Properties_ErrTargetMissing")
	ErrShortcutTargetNotExe     = errors.New("Shortcut_Properties_ErrTargetNotExe")
	ErrShortcutStartInMissing   = errors.New("Shortcut_Properties_ErrStartInMissing")
	ErrShortcutArgsInvalid      = errors.New("Shortcut_Properties_ErrArgsInvalid")
)

// maxShortcutArgs keeps the whole command line well inside CreateProcess's 32767 characters.
const maxShortcutArgs = 8000

// ShortcutProperties is the Shortcut tab of a game shortcut: what it starts now, what the
// imported file starts, and arguments the platform suggests adding.
type ShortcutProperties struct {
	FileName           string                             `json:"fileName"`
	Target             string                             `json:"target"`
	Arguments          string                             `json:"arguments"`
	WorkingDir         string                             `json:"workingDir"`
	OriginalTarget     string                             `json:"originalTarget"`
	OriginalArguments  string                             `json:"originalArguments"`
	OriginalWorkingDir string                             `json:"originalWorkingDir"`
	Customized         bool                               `json:"customized"`
	Suggestions        []platform.GameLaunchArgSuggestion `json:"suggestions"`
}

func (s *Service) GetShortcutProperties(platformKey, fileName string) (ShortcutProperties, error) {
	if err := security.RequireUnlocked(); err != nil {
		return ShortcutProperties{}, err
	}
	return getShortcutProperties(strings.TrimSpace(platformKey), fileName)
}

// SaveShortcutProperties stores an edit of the shortcut. Saving the file's own values back
// clears the edit, which is how the editor reverts.
func (s *Service) SaveShortcutProperties(platformKey, fileName, target, arguments, workingDir string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	platformKey = strings.TrimSpace(platformKey)
	if err := saveShortcutProperties(platformKey, fileName, target, arguments, workingDir); err != nil {
		return err
	}
	s.emitUpdated(platformKey)
	return nil
}

func getShortcutProperties(platformKey, fileName string) (ShortcutProperties, error) {
	fileName = filepath.Base(strings.TrimSpace(fileName))
	orig, err := originalShortcutDetails(platformKey, fileName)
	if err != nil {
		return ShortcutProperties{}, err
	}
	p := ShortcutProperties{
		FileName:           fileName,
		Target:             orig.Target,
		Arguments:          orig.Arguments,
		WorkingDir:         orig.WorkingDir,
		OriginalTarget:     orig.Target,
		OriginalArguments:  orig.Arguments,
		OriginalWorkingDir: orig.WorkingDir,
		Suggestions:        gameLaunchArgSuggestions(platformKey),
	}
	if o := shortcutOverride(platformKey, fileName); o != nil {
		p.Target, p.Arguments, p.WorkingDir = o.Target, o.Arguments, o.WorkingDir
		p.Customized = true
	}
	return p, nil
}

func saveShortcutProperties(platformKey, fileName, target, arguments, workingDir string) error {
	fileName = filepath.Base(strings.TrimSpace(fileName))
	orig, err := originalShortcutDetails(platformKey, fileName)
	if err != nil {
		return err
	}
	o := platform.ShortcutOverride{
		Target:     trimPathInput(target),
		Arguments:  strings.TrimSpace(arguments),
		WorkingDir: trimPathInput(workingDir),
	}
	if _, _, _, err := resolveOverride(&o); err != nil {
		return err
	}
	if o.Target == orig.Target && o.Arguments == orig.Arguments && o.WorkingDir == orig.WorkingDir {
		return setShortcutOverride(platformKey, fileName, nil)
	}
	return setShortcutOverride(platformKey, fileName, &o)
}

// originalShortcutDetails reads what the imported .lnk itself starts. Only .lnk files have
// a target and arguments to edit; a .url opens a link.
func originalShortcutDetails(platformKey, fileName string) (winutil.LnkDetails, error) {
	if fileName == "" || fileName == "." || !strings.HasSuffix(strings.ToLower(fileName), ".lnk") {
		return winutil.LnkDetails{}, ErrShortcutPropsUnsupported
	}
	if shortcutEntry(platformKey, fileName) == nil {
		return winutil.LnkDetails{}, fmt.Errorf("shortcut not found")
	}
	full, err := resolveShortcutPath(platformKey, fileName)
	if err != nil {
		return winutil.LnkDetails{}, err
	}
	d, err := winutil.ReadLnkDetails(full)
	if err != nil {
		// Some links point at shell items with no file path. The user can still give one.
		return winutil.LnkDetails{}, nil
	}
	return d, nil
}

func shortcutEntry(platformKey, fileName string) *platform.GameShortcutEntry {
	entries, err := loadEntries(platformKey)
	if err != nil {
		return nil
	}
	for i := range entries {
		if strings.EqualFold(strings.TrimSpace(entries[i].FileName), fileName) {
			return &entries[i]
		}
	}
	return nil
}

func shortcutOverride(platformKey, fileName string) *platform.ShortcutOverride {
	if e := shortcutEntry(platformKey, fileName); e != nil && e.Override != nil && e.Override.Target != "" {
		return e.Override
	}
	return nil
}

func setShortcutOverride(platformKey, fileName string, o *platform.ShortcutOverride) error {
	fileName = filepath.Base(strings.TrimSpace(fileName))
	cached, err := loadEntries(platformKey)
	if err != nil {
		return err
	}
	// The settings cache hands out its own slice: edit a copy, so a failed save leaves it intact.
	entries := slices.Clone(cached)
	found := false
	for i := range entries {
		if strings.EqualFold(strings.TrimSpace(entries[i].FileName), fileName) {
			entries[i].Override = o
			found = true
		}
	}
	if !found {
		return fmt.Errorf("shortcut not found")
	}
	return saveEntries(platformKey, entries)
}

func gameLaunchArgSuggestions(platformKey string) []platform.GameLaunchArgSuggestion {
	out := []platform.GameLaunchArgSuggestion{}
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return out
	}
	raw, err := platform.LoadPlatformsJSON(exeDir)
	if err != nil {
		return out
	}
	d, err := platform.ParseDescriptor(raw, platformKey)
	if err != nil {
		return out
	}
	for _, sg := range d.Extras.GameLaunchArgSuggestions {
		if sg.Arg = strings.TrimSpace(sg.Arg); sg.Arg != "" {
			out = append(out, sg)
		}
	}
	return out
}

// trimPathInput drops the quotes people paste around paths with spaces.
func trimPathInput(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// resolveOverride checks an edit and turns it into what to start: the program, its
// arguments split the way Windows splits a command line, and the folder to start in
// (the program's own folder when none is given).
func resolveOverride(o *platform.ShortcutOverride) (target string, args []string, workingDir string, err error) {
	target = platform.ExpandWindowsPath(o.Target)
	if target == "" || !filepath.IsAbs(target) {
		return "", nil, "", ErrShortcutTargetMissing
	}
	if st, statErr := os.Stat(target); statErr != nil || st.IsDir() {
		return "", nil, "", ErrShortcutTargetMissing
	}
	switch strings.ToLower(filepath.Ext(target)) {
	case ".exe", ".com":
	default:
		return "", nil, "", ErrShortcutTargetNotExe
	}
	if len(o.Arguments) > maxShortcutArgs || strings.ContainsAny(o.Arguments, "\x00\r\n") {
		return "", nil, "", ErrShortcutArgsInvalid
	}
	workingDir = filepath.Dir(target)
	if wd := strings.TrimSpace(o.WorkingDir); wd != "" {
		workingDir = platform.ExpandWindowsPath(wd)
		if st, statErr := os.Stat(workingDir); statErr != nil || !st.IsDir() {
			return "", nil, "", ErrShortcutStartInMissing
		}
	}
	return target, splitCommandLineArgs(o.Arguments), workingDir, nil
}

// runShortcutOverride starts the edited target in place of the shortcut file.
func runShortcutOverride(platformKey string, o *platform.ShortcutOverride, admin bool) error {
	target, args, wd, err := resolveOverride(o)
	if err != nil {
		return err
	}
	opts := winutil.StartOpts{WorkingDir: wd}
	if admin {
		opts.Admin = true
	} else if winutil.IsProcessElevated() {
		// Match how the shortcut file itself is opened: through the desktop shell, not as admin.
		opts.AsDesktopUser = true
	}
	if err := winutil.Start(target, args, opts); err != nil {
		return err
	}
	_ = stats.IncrementGamesLaunched(platformKey)
	return nil
}

// splitCommandLineArgs splits arguments the way the Microsoft C runtime does, so each one
// reaches the game exactly as it would from the same text in a Windows shortcut:
// whitespace separates arguments outside quotes; 2n backslashes before a quote become n and
// the quote toggles quoting; 2n+1 backslashes before a quote become n and a literal quote;
// other backslashes are literal; "" inside quotes is a literal quote.
func splitCommandLineArgs(s string) []string {
	var out []string
	var cur strings.Builder
	inArg, inQuote := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\':
			n := 0
			for i < len(s) && s[i] == '\\' {
				n++
				i++
			}
			inArg = true
			if i < len(s) && s[i] == '"' {
				cur.WriteString(strings.Repeat(`\`, n/2))
				if n%2 == 1 {
					cur.WriteByte('"')
					continue
				}
			} else {
				cur.WriteString(strings.Repeat(`\`, n))
			}
			i-- // let the loop see the quote or the next character
		case c == '"':
			inArg = true
			if inQuote && i+1 < len(s) && s[i+1] == '"' {
				cur.WriteByte('"')
				i++
				continue
			}
			inQuote = !inQuote
		case (c == ' ' || c == '\t') && !inQuote:
			if inArg {
				out = append(out, cur.String())
				cur.Reset()
				inArg = false
			}
		default:
			inArg = true
			cur.WriteByte(c)
		}
	}
	if inArg {
		out = append(out, cur.String())
	}
	return out
}
