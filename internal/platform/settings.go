package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"TcNo-Acc-Switcher/internal/settingsfile"
)

const (
	settingsFileName         = settingsfile.FileName
	defaultPrereleaseUpdates = true
)

// AppSettings is stored as indented JSON in the user data folder (default locations) or next to the executable when user data is custom.
type AppSettings struct {
	Version int `json:"version"`

	Language string `json:"language"`

	Theme string `json:"theme,omitempty"`

	// Zero selects automatic handheld scaling; other values are window zoom factors.
	InterfaceScale float64 `json:"interfaceScale,omitempty"`

	ThemeAccentPreset string `json:"themeAccentPreset,omitempty"`
	ThemeAccentCustom string `json:"themeAccentCustom,omitempty"`

	// Stored without omitempty so false round-trips: omitted key plus normalize defaults would otherwise force true on load.
	AnimationsEnabled bool `json:"animationsEnabled"`

	// ControllerSupportEnabled controls app-wide gamepad polling.
	// Stored without omitempty so false round-trips: omitted key plus normalize defaults would otherwise force true on load.
	ControllerSupportEnabled bool `json:"controllerSupportEnabled"`

	CommandPaletteHotkey string `json:"commandPaletteHotkey,omitempty"`

	PlatformOrder []string `json:"platformOrder"`

	DisabledPlatforms []string `json:"disabledPlatforms"`

	// KnownPlatforms are the catalog platforms the enabled set already accounts
	// for. One missing here is new to this install and gets its default state
	// rather than counting as enabled because DisabledPlatforms does not list it.
	KnownPlatforms []string `json:"knownPlatforms,omitempty"`

	PlatformExePaths map[string]string `json:"platformExePaths,omitempty"`

	PlatformsJSONPath string `json:"platformsJsonPath,omitempty"`

	// UserDataPath is the absolute path to the TcNo Account Switcher user data folder.
	UserDataPath string `json:"userDataPath,omitempty"`

	// ProtocolEnabled registers the tcno:// URL scheme on Windows when true.
	ProtocolEnabled bool `json:"protocolEnabled,omitempty"`

	// OfflineMode blocks outbound HTTP (avatars, Steam APIs, etc.) when true.
	OfflineMode bool `json:"offlineMode,omitempty"`

	// PrereleaseUpdates includes GitHub pre-releases in update checks.
	// Stored without omitempty so an explicit opt-out survives a restart.
	PrereleaseUpdates bool `json:"prereleaseUpdates"`

	// DiscordRpc enables Discord rich presence integration.
	// Stored without omitempty so false round-trips: omitted key plus normalize defaults would otherwise force true on load.
	DiscordRpc bool `json:"discordRpc"`

	// DiscordRpcShare controls whether total switch count is shown in Discord status.
	DiscordRpcShare bool `json:"discordRpcShare,omitempty"`

	// ExitToTray keeps the app running when the main window is closed; the window is hidden instead.
	ExitToTray bool `json:"exitToTray,omitempty"`

	// MinimizeOnSwitch hides the main window after a successful account switch (when launch succeeds if AutoStart is on).
	MinimizeOnSwitch bool `json:"minimizeOnSwitch,omitempty"`

	// StartTrayWithWindows registers Windows startup with the -tray flag (Tray-only launch).
	StartTrayWithWindows bool `json:"startTrayWithWindows,omitempty"`

	// AlwaysRunAsAdmin re-launches the app elevated on startup when it is not already.
	AlwaysRunAsAdmin bool `json:"alwaysRunAsAdmin,omitempty"`

	// AddToSteam keeps the app in Steam's non-Steam game list, so it can be
	// launched from Big Picture and Game Mode.
	AddToSteam bool `json:"addToSteam,omitempty"`

	// AddToSteamManaged records that the toggle above has been on at least once,
	// which is what licenses the background pass to touch Steam's shortcut files.
	// It is never cleared: turning the option back off is exactly when the pass
	// still has to run, to remove the entry from the accounts it is still in.
	AddToSteamManaged bool `json:"addToSteamManaged,omitempty"`

	StartProgramCentered bool `json:"startProgramCentered,omitempty"`

	// WindowWidth and WindowHeight are the main window's last un-maximised size,
	// in device-independent pixels. Either being zero means no size has been
	// recorded yet, and WindowX/WindowY are not read: a stored 0 is a real
	// coordinate, so the size is what says whether a placement exists at all.
	WindowWidth  int `json:"windowWidth,omitempty"`
	WindowHeight int `json:"windowHeight,omitempty"`
	WindowX      int `json:"windowX,omitempty"`
	WindowY      int `json:"windowY,omitempty"`

	// WindowMaximised reopens the main window maximised, over the restored size
	// above so that un-maximising still lands on the size the user chose.
	WindowMaximised bool `json:"windowMaximised,omitempty"`

	// StreamerMode censors account identifiers and profile images unconditionally.
	StreamerMode bool `json:"streamerMode,omitempty"`

	// AutoStreamerMode turns censoring on for as long as broadcasting software is
	// running, without touching the StreamerMode override.
	AutoStreamerMode bool `json:"autoStreamerMode,omitempty"`

	// HideFromScreenshots excludes the app's windows from screen capture for as
	// long as it is on, the way the Steam Guard windows always are.
	HideFromScreenshots bool `json:"hideFromScreenshots,omitempty"`

	// StatsEnabled toggles local anonymous statistics collection.
	// Stored without omitempty so an explicit opt-out survives a restart.
	StatsEnabled bool `json:"statsEnabled"`

	// StatsShare toggles anonymous statistics submission.
	// Stored without omitempty so an explicit opt-out survives a restart.
	StatsShare bool `json:"statsShare"`

	// InstallerOptionsID is the last installer options file applied to these
	// settings, so each install's choices are applied once and can be changed
	// in the app afterwards.
	InstallerOptionsID string `json:"installerOptionsId,omitempty"`

	// CrashReportAutoSubmit uploads pending crash dumps on launch without prompting.
	// Stored without omitempty so false round-trips: omitted key plus normalize defaults would otherwise force true on load.
	CrashReportAutoSubmit bool `json:"crashReportAutoSubmit"`

	// AppBgImage is the filename (under wwwroot/backgrounds/) of the app-wide background image.
	AppBgImage string `json:"appBgImage,omitempty"`

	// AppBgOpacity is the opacity of the app-wide background (0.0–1.0). 0 means use default (0.6).
	AppBgOpacity float64 `json:"appBgOpacity,omitempty"`

	// AppBgBlur is the blur radius in px for the app-wide background. 0 means use default (4.0).
	AppBgBlur float64 `json:"appBgBlur,omitempty"`

	AppBgAlignment string `json:"appBgAlignment,omitempty"`

	AppBgFit string `json:"appBgFit,omitempty"`

	// AppBgLuma caches how bright AppBgImage is, measured once when the image is
	// set. Cached rather than recomputed on launch because decoding a 4K photo to
	// answer "is this dark?" on every start would be wasteful.
	AppBgLuma BackgroundLuma `json:"appBgLuma,omitempty"`

	// ThemeBgOverride is true when the user has explicitly set or cleared the app background,
	// overriding any background image bundled with the active theme.
	ThemeBgOverride bool `json:"themeBgOverride,omitempty"`

	// PlatformBgs stores per-platform background image settings keyed by platform name.
	PlatformBgs map[string]PlatformBgSettings `json:"platformBgs,omitempty"`
}

// PlatformBgSettings holds background image configuration for a single platform.
type PlatformBgSettings struct {
	// Image is the filename (under wwwroot/backgrounds/) of the platform background.
	Image string `json:"image,omitempty"`
	// Opacity is the opacity (0.0–1.0). 0 means use default (0.6).
	Opacity float64 `json:"opacity,omitempty"`
	// Blur is the blur radius in px. 0 means use default (4.0).
	Blur      float64 `json:"blur,omitempty"`
	Alignment string  `json:"alignment,omitempty"`
	Fit       string  `json:"fit,omitempty"`
	// Luma caches how bright Image is, measured once when the image is set.
	Luma BackgroundLuma `json:"luma,omitempty"`
}

// AppBackgroundInfo is returned to the frontend with background image state.
type AppBackgroundInfo struct {
	HasImage        bool    `json:"hasImage"`
	ImageURL        string  `json:"imageUrl"`
	Opacity         float64 `json:"opacity"`
	Blur            float64 `json:"blur"`
	Alignment       string  `json:"alignment"`
	Fit             string  `json:"fit"`
	ThemeBgOverride bool    `json:"themeBgOverride"`
	// Luma is unset (Measured false) for backgrounds chosen before the app started
	// measuring them; the frontend samples those on a canvas instead.
	Luma BackgroundLuma `json:"luma"`
}

func defaultSettings() AppSettings {
	return AppSettings{
		Version:                  1,
		Language:                 "en-US",
		PlatformExePaths:         map[string]string{},
		PlatformOrder:            nil,
		DisabledPlatforms:        nil,
		StatsEnabled:             true,
		StatsShare:               true,
		PrereleaseUpdates:        defaultPrereleaseUpdates,
		CrashReportAutoSubmit:    true,
		DiscordRpc:               true,
		DiscordRpcShare:          false,
		AnimationsEnabled:        true,
		ControllerSupportEnabled: true,
		CommandPaletteHotkey:     "Ctrl+K",
		AppBgAlignment:           defaultBgAlignment,
		AppBgFit:                 defaultBgFit,
	}
}

// normalizeAppSettingsShape enforces what has to hold of any settings value,
// whatever produced it: a version and a language, a map rather than nil, values
// inside the set their field allows, and the interlocks between related fields.
// It applies no defaults, so it is safe to run on settings heading out to disk
// as well as on ones read in.
func normalizeAppSettingsShape(s *AppSettings) {
	if s == nil {
		return
	}
	if s.Version == 0 {
		s.Version = 1
	}
	if s.Language == "" {
		s.Language = "en-US"
	}
	if !validInterfaceScale(s.InterfaceScale) {
		s.InterfaceScale = 0
	}
	if s.PlatformExePaths == nil {
		s.PlatformExePaths = map[string]string{}
	}
	s.AppBgAlignment = normalizeBackgroundAlignment(s.AppBgAlignment)
	s.AppBgFit = normalizeBackgroundFit(s.AppBgFit)
	for key, background := range s.PlatformBgs {
		background.Alignment = normalizeBackgroundAlignment(background.Alignment)
		background.Fit = normalizeBackgroundFit(background.Fit)
		s.PlatformBgs[key] = background
	}
	s.CommandPaletteHotkey = normalizeCommandPaletteHotkey(s.CommandPaletteHotkey)
	if !s.DiscordRpc {
		s.DiscordRpcShare = false
	}
	if s.OfflineMode {
		s.DiscordRpc = false
		s.DiscordRpcShare = false
	}
}

// normalizeAppSettingsDefaults turns on the settings that default to on for a
// file written before they existed, then applies the shape rules.
//
// raw is the decoded JSON object, consulted only to tell a key that was absent
// from one the user explicitly set to false. Only call this on settings read
// from disk: for a struct that never came from JSON every key reads as absent,
// and every setting that defaults to on is turned back on.
func normalizeAppSettingsDefaults(s *AppSettings, raw map[string]json.RawMessage) {
	if s == nil {
		return
	}
	if _, ok := raw["statsEnabled"]; !ok {
		s.StatsEnabled = true
	}
	if _, ok := raw["statsShare"]; !ok {
		s.StatsShare = true
	}
	if _, ok := raw["prereleaseUpdates"]; !ok {
		s.PrereleaseUpdates = defaultPrereleaseUpdates
	}
	if _, ok := raw["crashReportAutoSubmit"]; !ok {
		s.CrashReportAutoSubmit = true
	}
	if _, ok := raw["discordRpc"]; !ok {
		s.DiscordRpc = true
	}
	if _, ok := raw["animationsEnabled"]; !ok {
		s.AnimationsEnabled = true
	}
	// A file from before the flag existed, with the option already on, is a user
	// who has turned it on - which is what the flag records.
	if _, ok := raw["addToSteamManaged"]; !ok {
		s.AddToSteamManaged = s.AddToSteam
	}
	if _, ok := raw["controllerSupportEnabled"]; !ok {
		s.ControllerSupportEnabled = true
	}
	normalizeAppSettingsShape(s)
}

func resolveSettingsSavePath(exeDir string, s AppSettings) (string, error) {
	userDataDir, err := ResolveUserDataDir(exeDir, s)
	if err != nil {
		return "", err
	}
	if settingsfile.IsDefaultUserDataDir(userDataDir, exeDir) {
		if err := os.MkdirAll(userDataDir, 0o755); err != nil {
			return "", err
		}
		return filepath.Join(userDataDir, settingsFileName), nil
	}
	return filepath.Join(filepath.Clean(exeDir), settingsFileName), nil
}

// LoadAppSettings reads TcNo-Acc-Switcher.settings.json from the resolved location.
func LoadAppSettings(exeDir string) (AppSettings, error) {
	return loadSettings(exeDir)
}

// SaveAppSettings writes TcNo-Acc-Switcher.settings.json atomically.
func SaveAppSettings(exeDir string, s AppSettings) error {
	return saveSettingsAtomic(exeDir, s)
}

var (
	settingsCache struct {
		mu       sync.RWMutex
		exeDir   string
		path     string
		settings AppSettings
		loaded   bool
	}
)

func loadSettingsFromDisk(exeDir string) (AppSettings, error) {
	s, _, err := loadSettingsFromDiskAt(exeDir)
	return s, err
}

func loadSettingsFromDiskAt(exeDir string) (AppSettings, string, error) {
	path, found := settingsfile.Discover(exeDir)
	if !found {
		if migrated, migratedPath, ok, err := migrateLegacyWindowSettings(exeDir); err != nil {
			return AppSettings{}, "", err
		} else if ok {
			return migrated, migratedPath, nil
		}
		return defaultSettings(), "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return defaultSettings(), "", nil
		}
		return AppSettings{}, "", err
	}
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(data, &raw)
	var s AppSettings
	if err := json.Unmarshal(data, &s); err != nil {
		return AppSettings{}, "", err
	}
	normalizeAppSettingsDefaults(&s, raw)

	savePath, err := resolveSettingsSavePath(exeDir, s)
	if err != nil {
		return AppSettings{}, "", err
	}
	if savePath != path {
		if err := atomicWriteBytes(savePath, data, 0o644); err != nil {
			return AppSettings{}, "", err
		}
		_ = os.Remove(path)
		path = savePath
	}
	return s, path, nil
}

func loadSettings(exeDir string) (AppSettings, error) {
	settingsCache.mu.RLock()
	if settingsCache.loaded && settingsCache.exeDir == exeDir {
		s := settingsCache.settings
		settingsCache.mu.RUnlock()
		return s, nil
	}
	settingsCache.mu.RUnlock()

	settingsCache.mu.Lock()
	defer settingsCache.mu.Unlock()

	if settingsCache.loaded && settingsCache.exeDir == exeDir {
		return settingsCache.settings, nil
	}

	s, path, err := loadSettingsFromDiskAt(exeDir)
	if err != nil {
		return s, err
	}
	settingsCache.exeDir = exeDir
	settingsCache.path = path
	settingsCache.settings = s
	settingsCache.loaded = true
	return s, nil
}

func saveSettingsAtomic(exeDir string, s AppSettings) error {
	// Shape only: never the defaults pass, which would read every absent JSON key
	// as a default-on setting and turn back on the ones the user switched off.
	normalizeAppSettingsShape(&s)
	path, err := resolveSettingsSavePath(exeDir, s)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicWriteBytes(path, data, 0o644); err != nil {
		return err
	}

	settingsCache.mu.Lock()
	prevPath := settingsCache.path
	settingsCache.exeDir = exeDir
	settingsCache.path = path
	settingsCache.settings = s
	settingsCache.loaded = true
	settingsCache.mu.Unlock()

	if prevPath != "" && prevPath != path {
		_ = os.Remove(prevPath)
	}

	return nil
}

func settingsFileExists(exeDir string) bool {
	_, ok := settingsfile.Discover(exeDir)
	return ok
}

func atomicWriteBytes(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := f.Name()
	cleanup := func() { _ = os.Remove(tmpPath) }
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		cleanup()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return err
	}
	if perm != 0 {
		if err := os.Chmod(tmpPath, perm); err != nil {
			cleanup()
			return err
		}
	}
	if err := os.Rename(tmpPath, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

var (
	exeDirOnce sync.Once
	exeDirVal  string
	exeDirErr  error
)

// ResetPathSingletonsForTest resets all cached path singletons for the given exe dir.
// Call once per test, before any flow operations. Do not use t.Parallel().
func ResetPathSingletonsForTest(exeDir string) {
	exeDirVal = exeDir
	exeDirErr = nil
	exeDirOnce = sync.Once{}
	exeDirOnce.Do(func() {})
	settingsCache.mu.Lock()
	settingsCache.exeDir = ""
	settingsCache.path = ""
	settingsCache.loaded = false
	settingsCache.mu.Unlock()
	ResetUserDataPathsForTest(exeDir, PortableUserDataDir(exeDir))
}

// ResolveExeDir returns the directory containing the running executable.
func ResolveExeDir() (string, error) {
	exeDirOnce.Do(func() {
		exe, err := os.Executable()
		if err != nil {
			exeDirErr = err
			return
		}
		exeDirVal = filepath.Dir(exe)
	})
	return exeDirVal, exeDirErr
}
