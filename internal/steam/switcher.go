package steam

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"TcNo-Acc-Switcher/internal/actionlog"
	"TcNo-Acc-Switcher/internal/fsutil"
	"TcNo-Acc-Switcher/internal/platform"
	"TcNo-Acc-Switcher/internal/security"
	"TcNo-Acc-Switcher/internal/stability"
	"TcNo-Acc-Switcher/internal/stats"
	"TcNo-Acc-Switcher/internal/tray"
	"TcNo-Acc-Switcher/internal/winutil"
)

var steamKillNames = []string{
	"steam.exe",
	"SERVICE:Steam Client Service",
	"steamwebhelper.exe",
	"GameOverlayUI.exe",
}

const steamOfflineLaunchArg = "-offline"

// SwapToAccount: empty steamID64 clears AutoLoginUser (Add New). personaState -1 uses Steam_OverrideState; < -1 skips localconfig persona edit. extraLaunchArgs append after settings argv.
func SwapToAccount(steamID64 string, personaState int, extraLaunchArgs []string) (err error) {
	attempt := actionlog.BeginSwitch("Steam", steamID64)
	attempt.Account(steamDiagnosticIDs(steamID64, "", "")...)
	result := "incomplete"
	defer func() { attempt.Finish(result, err) }()
	attempt.Next("require_unlocked")
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			platform.EmitActionBarStatusI18n("Status_FailedLog")
			return
		}
		platform.EmitActionBarStatus("")
	}()
	platform.EmitActionBarStatusI18n("Status_Init")

	attempt.Next("load_settings")
	st, err := LoadSettings()
	if err != nil {
		return err
	}
	attempt.Note(map[string]any{
		"flow": "steam_client_switch", "auto_start": st.AutoStart,
		"offline": steamOfflineModeEnabled(st), "closing_method": st.ClosingMethod,
		"run_as_admin": st.RunAsAdmin, "app_elevated": winutil.IsProcessElevated(),
		"show_account_chooser": st.ShowSteamSwitcher, "extra_argument_count": len(extraLaunchArgs),
	})
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return err
	}
	app, err := platform.LoadAppSettings(exeDir)
	if err != nil {
		return err
	}
	raw, err := platform.LoadPlatformsJSON(exeDir)
	if err != nil {
		return err
	}
	attempt.Next("resolve_install")
	root, err := ResolveInstallFolder(exeDir, st, app, raw)
	if err != nil {
		return err
	}
	// The root the account list was built from, not just the configured one: a
	// swap has to write the same loginusers.vdf the listed accounts were read
	// out of, or it would create a second one beside a Steam nobody runs.
	root = accountsRoot(root)
	if root == "" {
		return fmt.Errorf("steam install folder not found")
	}
	steamRunning := steamIsRunning()
	attempt.Note(map[string]any{"steam_root": root, "steam_process_observed_before": steamRunning})
	recordSteamSwitchState(attempt, root, steamID64, false)

	if users, readErr := ParseLoginUsers(LoginUsersPath(root)); readErr == nil {
		if alreadyOnSteamAccount(users, steamID64, steamRunning, extraLaunchArgs) {
			result = "skipped_matching_account_markers"
			return nil
		}
	}

	// Before anything is closed: a switch that cannot produce a login name has
	// nothing to write, and finding that out after the kill left the user with
	// Steam restarted and no account selected.
	attempt.Next("preflight_target")
	if err := preflightSwitchTarget(root, strings.TrimSpace(steamID64)); err != nil {
		return err
	}
	pS := personaState
	if pS == -1 {
		pS = st.SteamOverrideState
	}
	gameMode := platform.InGamescopeSession()
	attempt.Note(map[string]any{"game_mode": gameMode})
	// Everything below closes Steam, and in Game Mode this process is inside
	// Steam's tree and dies with it - before any of the writing happens. The
	// helper is outside that tree and finishes the job.
	if shouldHandOffSwitch(gameMode, runningAsSwitchHelper()) {
		attempt.Next("handoff_helper")
		err = handOffSwitch(steamID64, pS)
		result = "handed_off_to_helper"
		return err
	}

	attempt.Next("close_steam")
	platform.EmitActionBarStatusI18nPlatform("Status_ClosingPlatform", "Steam")
	if err := winutil.ErrIfCannotKill(steamKillNames, winutil.ClosingMethod(st.ClosingMethod)); err != nil {
		platform.EmitActionBarStatusI18nPlatform("Status_ClosingPlatformFailed", "Steam")
		return err
	}
	stopSteamLaunchWatch()
	if closeErr := winutil.KillByNameWithOpts(steamKillNames, winutil.ClosingMethod(st.ClosingMethod), nativeQuitOpts(root)); closeErr != nil {
		attempt.Warning("close_steam", closeErr)
		steamLog().Warn("kill steam processes", slog.Any("err", closeErr))
	}
	attempt.Note(map[string]any{"steam_process_observed_after_close": steamIsRunning()})

	attempt.Next("update_login")
	platform.EmitActionBarStatusI18n("Status_ActionBar_UpdatingSteamLogin")
	if err := writeLoginUsersAndAutoLogin(root, steamID64, steamOfflineModeEnabled(st)); err != nil {
		return err
	}
	attempt.Next("verify_login_file")
	recordSteamSwitchState(attempt, root, steamID64, true)

	attempt.Next("update_preferences")
	if preferenceErr := setShowSteamSwitcher(root, st.ShowSteamSwitcher); preferenceErr != nil {
		attempt.Warning("account_chooser_setting", preferenceErr)
		steamLog().Warn("config.vdf AlwaysShowUserChooser", slog.Any("err", preferenceErr))
	}
	if pS >= 0 && strings.TrimSpace(steamID64) != "" {
		platform.EmitActionBarStatusI18n("Status_ActionBar_UpdatingSteamPersona")
		platform.EmitActionBarStatusI18nVars("Status_UpdatingFile", map[string]string{"file": "localconfig.vdf"})
		if personaErr := setPersonaStateLocalConfig(root, steamID64, pS); personaErr != nil {
			attempt.Warning("persona_setting", personaErr)
			steamLog().Warn("localconfig ePersonaState", slog.Any("err", personaErr))
		}
	}

	attempt.Next("record_switch")
	RecordTrayRecentAfterSwap(steamID64)
	// These existing counters track settings changes, not authenticated logins.
	stability.OnSuccessfulSwitch("Steam")
	if err := stats.IncrementSwitches("Steam"); err != nil {
		return err
	}
	platform.TriggerDiscordPresenceRefresh()

	if !startsSteamAfterSwap(st.AutoStart, gameMode) {
		attempt.Note(map[string]any{"launch": "skipped_auto_start_disabled"})
		result = "settings_applied_launch_disabled"
		tray.MaybeHideMainWindow()
		return nil
	}

	attempt.Next("launch_steam")
	platform.EmitActionBarStatusI18nPlatform("Status_StartingPlatform", "Steam")
	args := buildSteamArgs(st, extraLaunchArgs)
	exe := SteamExePath(root)
	opts := winutil.StartOpts{
		Admin:         st.RunAsAdmin,
		HideWindow:    false,
		WorkingDir:    root,
		AsDesktopUser: winutil.IsProcessElevated() && !st.RunAsAdmin,
	}
	// Never record raw launch arguments: they can contain passwords or tokens.
	attempt.Note(map[string]any{"executable": exe, "argument_count": len(args), "as_desktop_user": opts.AsDesktopUser})
	if err := winutil.Start(exe, args, opts); err != nil {
		return err
	}
	watchSteamLaunch(exe, args, opts)
	attempt.Note(map[string]any{"steam_process_observed_after_launch": steamIsRunning()})
	result = "launch_requested_login_unverified"
	tray.MaybeHideMainWindow()
	return nil
}

// alreadyOnSteamAccount reports whether a swap has nothing left to do.
//
// The markers in loginusers.vdf outlive the client, so a match alone does not
// mean the account is open: with Steam closed the swap still has to start it.
func alreadyOnSteamAccount(users []LoginUser, steamID64 string, steamRunning bool, extraLaunchArgs []string) bool {
	target := strings.TrimSpace(steamID64)
	if target == "" || !steamRunning || len(extraLaunchArgs) > 0 {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(ActiveSessionSteamID64(users)), target)
}

func LaunchSteamOnly(extraLaunchArgs []string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	defer platform.EmitActionBarStatus("")
	platform.EmitActionBarStatusI18nPlatform("Status_StartingPlatform", "Steam")

	st, err := LoadSettings()
	if err != nil {
		return err
	}
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return err
	}
	app, err := platform.LoadAppSettings(exeDir)
	if err != nil {
		return err
	}
	raw, err := platform.LoadPlatformsJSON(exeDir)
	if err != nil {
		return err
	}
	root, err := ResolveInstallFolder(exeDir, st, app, raw)
	if err != nil {
		return err
	}
	if root == "" {
		return fmt.Errorf("steam install folder not found")
	}
	args := buildSteamArgs(st, extraLaunchArgs)
	exe := SteamExePath(root)
	opts := winutil.StartOpts{
		Admin:         st.RunAsAdmin,
		HideWindow:    false,
		WorkingDir:    root,
		AsDesktopUser: winutil.IsProcessElevated() && !st.RunAsAdmin,
	}
	return winutil.Start(exe, args, opts)
}

func LaunchSteamOnlyAs(forceAdmin bool, extraLaunchArgs []string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	defer platform.EmitActionBarStatus("")
	platform.EmitActionBarStatusI18nPlatform("Status_StartingPlatform", "Steam")

	st, err := LoadSettings()
	if err != nil {
		return err
	}
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return err
	}
	app, err := platform.LoadAppSettings(exeDir)
	if err != nil {
		return err
	}
	raw, err := platform.LoadPlatformsJSON(exeDir)
	if err != nil {
		return err
	}
	root, err := ResolveInstallFolder(exeDir, st, app, raw)
	if err != nil {
		return err
	}
	if root == "" {
		return fmt.Errorf("steam install folder not found")
	}
	args := buildSteamArgs(st, extraLaunchArgs)
	exe := SteamExePath(root)
	admin := st.RunAsAdmin
	if forceAdmin {
		admin = true
	}
	opts := winutil.StartOpts{
		Admin:         admin,
		HideWindow:    false,
		WorkingDir:    root,
		AsDesktopUser: winutil.IsProcessElevated() && !admin,
	}
	return winutil.Start(exe, args, opts)
}

func buildSteamArgs(st Settings, extraLaunchArgs []string) []string {
	args := append([]string{}, platform.LaunchArgTokens(st.LaunchArguments)...)
	if len(extraLaunchArgs) > 0 {
		args = append(args, extraLaunchArgs...)
	}
	return args
}

func steamOfflineModeEnabled(st Settings) bool {
	return platform.HasLaunchArgToken(st.LaunchArguments, steamOfflineLaunchArg)
}

func writeLoginUsersAndAutoLogin(steamRoot, selectedID64 string, offlineMode bool) error {
	loginPath := LoginUsersPath(steamRoot)
	selected := strings.TrimSpace(selectedID64)

	users, err := ParseLoginUsers(loginPath)
	if err != nil {
		// A file Steam or a cleaning tool deleted is the case the account store
		// exists for: start from nothing and re-create the target row below.
		// Any other read failure may mean a file that is there but unreadable,
		// and overwriting that would destroy the user's remaining accounts.
		if !os.IsNotExist(err) {
			return err
		}
		users = nil
	}

	// A switch target Steam has never seen - a Steam Guard login-only account,
	// or one whose row was wiped - is re-created from the switcher's own store,
	// so the flag pass and the AutoLoginUser handoff below have a row to act on.
	if selected != "" && !hasLoginUser(users, selected) {
		u, ok := knownAccountAsLoginUser(selected)
		if !ok {
			return fmt.Errorf("steam account %s is unknown to Steam and to the switcher", selected)
		}
		// A row with neither name is junk: AutoLoginUser is the login name, so
		// Steam cannot preselect it, and ParseLoginUsers drops nameless rows on
		// the next read anyway. Leave Steam's file alone and let the cleared
		// AutoLoginUser below put Steam on its account chooser instead.
		if strings.TrimSpace(u.AccountName) == "" && strings.TrimSpace(u.PersonaName) == "" {
			steamLog().Warn("stored Steam account has no login or persona name; Steam will open its account chooser",
				slog.String("steamId", tailSteamID(selected)))
		} else {
			steamLog().Info("re-creating a loginusers.vdf row from the account store",
				slog.String("steamId", tailSteamID(selected)))
			users = append(users, u)
		}
	}

	var autoUser string
	for i := range users {
		u := &users[i]
		u.MostRecent = "0"
		u.AutoLogin = "0"
		u.RememberPassword = "0"
		if selected == "" {
			continue
		}
		if strings.TrimSpace(u.SteamID64) == selected {
			u.MostRecent = "1"
			u.AutoLogin = "1"
			u.RememberPassword = "1"
			if offlineMode {
				u.WantsOffline = "1"
				u.SkipOfflineWarn = "1"
			} else {
				u.WantsOffline = "0"
				u.SkipOfflineWarn = "0"
			}
			autoUser = u.AccountName
		}
	}

	if data, err := os.ReadFile(loginPath); err == nil && len(data) > 0 {
		_ = fsutil.WriteFileAtomic(strings.TrimSuffix(loginPath, ".vdf")+".vdf_last", data, 0o644)
	}

	kv := LoginUsersToKeyValue(users)
	out := KeyValueToText(kv)
	platform.EmitActionBarStatusI18nVars("Status_UpdatingFile", map[string]string{"file": "loginusers.vdf"})
	if err := fsutil.WriteFileAtomic(loginPath, out, 0o644); err != nil {
		return err
	}

	return writeAutoLogin(steamRoot, autoUser)
}

func setShowSteamSwitcher(steamRoot string, show bool) error {
	path := filepath.Join(steamRoot, "config", "config.vdf")
	platform.EmitActionBarStatusI18nVars("Status_UpdatingFile", map[string]string{"file": "config.vdf"})
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	s := string(raw)
	val := "0"
	if show {
		val = "1"
	}
	lines := strings.Split(s, "\n")
	var out []string
	done := false
	for _, line := range lines {
		if strings.Contains(line, "AlwaysShowUserChooser") && strings.Contains(line, `"`) && !done {
			out = append(out, fmt.Sprintf(`				"AlwaysShowUserChooser"		"%s"`, val))
			done = true
			continue
		}
		out = append(out, line)
	}
	if !done {
		return nil
	}
	return fsutil.WriteFileAtomic(path, []byte(strings.Join(out, "\n")), 0o644)
}

func hasLoginUser(users []LoginUser, steamID64 string) bool {
	for _, u := range users {
		if strings.TrimSpace(u.SteamID64) == steamID64 {
			return true
		}
	}
	return false
}

func RemoveSteamAccountFromVDF(steamRoot, steamID64 string) error {
	loginPath := LoginUsersPath(steamRoot)
	steamID64 = strings.TrimSpace(steamID64)
	users, err := ParseLoginUsers(loginPath)
	if err != nil {
		// Nothing to remove from a file that is not there. Forgetting the
		// account still has to clear the store and the caches.
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	kept := make([]LoginUser, 0, len(users))
	removed := false
	for _, u := range users {
		if strings.TrimSpace(u.SteamID64) == steamID64 {
			removed = true
			continue
		}
		kept = append(kept, u)
	}
	if !removed {
		// Rewriting would churn the .vdf_last backup and re-serialise every
		// surviving row to no effect.
		return nil
	}
	if data, err := os.ReadFile(loginPath); err == nil && len(data) > 0 {
		_ = fsutil.WriteFileAtomic(strings.TrimSuffix(loginPath, ".vdf")+".vdf_last", data, 0o644)
	}
	kv := LoginUsersToKeyValue(kept)
	out := KeyValueToText(kv)
	return fsutil.WriteFileAtomic(loginPath, out, 0o644)
}
