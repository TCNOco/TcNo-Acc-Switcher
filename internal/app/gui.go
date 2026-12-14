package app

import (
	"errors"
	"io"
	"io/fs"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	buildinfo "TcNo-Acc-Switcher/build"
	"TcNo-Acc-Switcher/internal/basic"
	"TcNo-Acc-Switcher/internal/buildmode"
	"TcNo-Acc-Switcher/internal/cli"
	"TcNo-Acc-Switcher/internal/controllerinput"
	"TcNo-Acc-Switcher/internal/crashlog"
	"TcNo-Acc-Switcher/internal/discordrpc"
	"TcNo-Acc-Switcher/internal/ipc"
	"TcNo-Acc-Switcher/internal/logredact"
	"TcNo-Acc-Switcher/internal/paths"
	"TcNo-Acc-Switcher/internal/platform"
	"TcNo-Acc-Switcher/internal/screenprivacy"
	"TcNo-Acc-Switcher/internal/security"
	"TcNo-Acc-Switcher/internal/shortcuts"
	"TcNo-Acc-Switcher/internal/stats"
	"TcNo-Acc-Switcher/internal/steam"
	"TcNo-Acc-Switcher/internal/steamguard"
	"TcNo-Acc-Switcher/internal/streamer"
	"TcNo-Acc-Switcher/internal/tray"
	"TcNo-Acc-Switcher/internal/updatecheck"
	"TcNo-Acc-Switcher/internal/updatertheme"
	"TcNo-Acc-Switcher/internal/winutil"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

type RunGUIParams struct {
	Parsed           cli.Parsed
	GuiSettings      platform.AppSettings
	Services         []application.Service
	Dispatch         *Dispatch
	DiscordRPC       *discordrpc.Manager
	ControllerInput  *controllerinput.Service
	LogWriter        io.Writer
	CrashSubmitted   bool
	StartupToast     string
	EmbeddedAssets   fs.FS
	TrayIconPNG      []byte
	AppIconPNG       []byte
	UpdaterPublicKey []byte
	Done             chan struct{}
}

func ResolvedLogLevel(p cli.Parsed) slog.Level {
	lvl := p.EffectiveSlogLevel()
	if buildmode.IsDebugBuild() && !p.LogLevelSet {
		lvl = slog.LevelDebug
	}
	return lvl
}

const (
	mainWindowMinWidth  = 760
	mainWindowMinHeight = 520
)

func mainWindowOptions(guiSettings platform.AppSettings, parsed cli.Parsed) application.WebviewWindowOptions {
	winOpts := application.WebviewWindowOptions{
		Name:      "main",
		Title:     "TcNo Account Switcher",
		MinWidth:  mainWindowMinWidth,
		MinHeight: mainWindowMinHeight,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 50,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(27, 38, 54),
		URL:              "/",
		Frameless:        true,
		EnableFileDrop:   true,
		KeyBindings: map[string]func(application.Window){
			"F11": func(window application.Window) { window.ToggleFullscreen() },
		},
	}
	applyWindowSecurityPolicy(&winOpts, buildmode.IsDebugBuild())
	// Stamped at creation rather than after: a window that opens capturable and is
	// protected a frame later has already been recorded.
	screenprivacy.Apply(&winOpts)
	if guiSettings.StartProgramCentered {
		winOpts.InitialPosition = application.WindowCentered
	} else {
		winOpts.InitialPosition = application.WindowXY
		winOpts.X = 96
		winOpts.Y = 96
	}
	// After the placement branches so a remembered size survives either of them,
	// and a remembered position only overrides the fixed corner.
	applySavedWindowPlacement(&winOpts, platform.SavedWindowPlacement(guiSettings), guiSettings.StartProgramCentered)
	if parsed.StartInTray {
		winOpts.Hidden = true
	}
	// Game Mode is one app on a screen with no window management, so a saved or
	// centred position means nothing there. Last, so it wins over the branches
	// above.
	if platform.InGamescopeSession() {
		winOpts.StartState = application.WindowStateFullscreen
		winOpts.InitialPosition = application.WindowCentered
	}
	return winOpts
}

// releasesMainWindowInTray is whether the main window is closed after sitting in
// the tray, to end its WebView2 processes; see mainWindowTrayRelease. Windows
// only: it is the platform measured, and the one whose apps quit on their last
// window closing only by option.
const releasesMainWindowInTray = runtime.GOOS == "windows"

// rebuiltMainWindowOptions is mainWindowOptions for a main window rebuilt after
// being closed in the tray: from the settings as they are now, so it opens where
// it was last left, and never hidden, since something is showing it.
func rebuiltMainWindowOptions(startup platform.AppSettings, parsed cli.Parsed) application.WebviewWindowOptions {
	parsed.StartInTray = false
	opts := mainWindowOptions(currentGUISettings(startup), parsed)
	opts.Hidden = false
	return opts
}

// currentGUISettings reads the settings from disk, falling back to those read at
// startup.
func currentGUISettings(startup platform.AppSettings) platform.AppSettings {
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return startup
	}
	s, err := platform.LoadAppSettings(exeDir)
	if err != nil {
		return startup
	}
	return s
}

func applyWindowSecurityPolicy(options *application.WebviewWindowOptions, development bool) {
	if options == nil {
		return
	}
	options.DevToolsEnabled = development
	options.DefaultContextMenuDisabled = !development
	if options.KeyBindings == nil {
		options.KeyBindings = make(map[string]func(application.Window))
	}
	if development {
		options.KeyBindings["Ctrl+Shift+I"] = func(window application.Window) { window.OpenDevTools() }
	} else {
		delete(options.KeyBindings, "Ctrl+Shift+I")
	}
	options.Permissions = map[application.PermissionType]application.Permission{
		application.PermissionCamera:        application.PermissionDeny,
		application.PermissionMicrophone:    application.PermissionDeny,
		application.PermissionGeolocation:   application.PermissionDeny,
		application.PermissionNotifications: application.PermissionDeny,
		application.PermissionClipboardRead: application.PermissionDeny,
	}
}

func githubUpdaterConfig(guiSettings platform.AppSettings) github.Config {
	return github.Config{
		Repository:    "TCNOco/TcNo-Acc-Switcher",
		Prerelease:    guiSettings.PrereleaseUpdates,
		ChecksumAsset: "SHA256SUMS",
		AssetMatcher:  updatecheck.GitHubAssetMatcher,
	}
}

func RunGUI(params RunGUIParams) {
	parsed := params.Parsed
	if path := parsed.GoroutineLeakProfile; path != "" {
		defer func() {
			if err := writeGoroutineLeakProfile(path); err != nil {
				slog.Warn("goroutine leak report failed", "error", err)
			}
		}()
	}
	guiSettings := params.GuiSettings
	disp := params.Dispatch

	if parsed.Kind == cli.KindOpenPage {
		platform.SetStartupNavigateHint(parsed.RouteJSONForOpenPage())
	}

	syncProtocolRegistration()

	if err := stats.IncrementLaunchCount(); err != nil {
		log.Printf("stats launch count: %v", err)
	}
	go stats.MustTryUploadDaily(guiSettings.StatsEnabled, guiSettings.StatsShare, guiSettings.OfflineMode)
	params.DiscordRPC.Start()
	// Before the window exists, so a broadcaster that is already running has been
	// adopted by the time the first account list paints.
	platform.InitStreamerMode(guiSettings)
	screenprivacy.SetEnabled(guiSettings.HideFromScreenshots)
	defer streamer.Shutdown()

	wailsLvl := ResolvedLogLevel(parsed)
	if !parsed.LogLevelSet && wailsLvl < slog.LevelInfo {
		wailsLvl = slog.LevelInfo
	}
	wailsLogger := slog.New(logredact.NewHandler(slog.NewTextHandler(params.LogWriter, &slog.HandlerOptions{Level: wailsLvl})))
	notifier := notifications.New()
	platform.SetNativeNotifier(notifier)
	services := append([]application.Service{}, params.Services...)
	services = append(services, application.NewService(notifier))

	lifecycle := newSecurityLifecycle(func() error {
		err := security.Lock()
		if errors.Is(err, security.ErrPasswordNotSet) {
			return nil
		}
		return err
	})
	var wailsApp *application.App
	forwardedCLI := newForwardedCLIGate(func(argv []string) {
		handleForwardedCLI(wailsApp, disp, argv)
	})
	appOpts := application.Options{
		Name:        appName,
		Description: "A Superfast open-source account switcher",
		LogLevel:    wailsLvl,
		Logger:      wailsLogger,
		Services:    services,
		Assets: application.AssetOptions{
			Handler: newCompositeAssetHandler(params.EmbeddedAssets),
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "co.tcno.acc-switcher",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				forwardedCLI.Submit(argvWithoutExecutable(data.Args))
			},
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		// GTK4 dropped gtk_window_set_icon, so Icon only reaches the about box and
		// GTK3 builds. What gives the window an icon on a Linux desktop is a
		// .desktop file matched by StartupWMClass; see appName.
		Icon: params.AppIconPNG,
		Linux: application.LinuxOptions{
			ProgramName: linuxProgramName,
		},
	}
	// The main window is closed while it sits in the tray; that must not count
	// as the app's last window closing.
	appOpts.Windows.DisableQuitOnLastWindowClosed = releasesMainWindowInTray
	configurePlatformSecurityLifecycle(&appOpts, lifecycle)
	if runtime.GOOS == "windows" {
		if cacheDir, err := paths.WebViewCacheDir(); err != nil {
			log.Printf("webview cache dir: %v", err)
		} else if err := os.MkdirAll(cacheDir, 0o755); err != nil {
			log.Printf("webview cache dir: %v", err)
		} else {
			configureWindowsWebViewCache(&appOpts, cacheDir)
		}
	}

	wailsApp = application.New(appOpts)
	wailsApp.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		forwardedCLI.Ready()
	})
	registerSecurityLifecycle(wailsApp, lifecycle)
	if err := platform.SyncAutostartPreference(wailsApp, guiSettings.StartTrayWithWindows, guiSettings.AlwaysRunAsAdmin); err != nil {
		wailsApp.Logger.Warn("autostart sync", "error", err)
	}

	currentVersion := buildinfo.Version()

	if currentVersion != "" && !guiSettings.OfflineMode {
		// v4.0.1-v4.0.6 clients cannot use these signatures (embedded key in
		// the wrong format) nor apply updates at all (their swap helper died
		// at the singleton check before main gained the early
		// HandleHelperMode call) — those users update manually once.
		gh, err := updatecheck.NewSignedGitHubProvider(githubUpdaterConfig(guiSettings), ".exe.sig")
		if err != nil {
			wailsApp.Logger.Error("updater: provider", "error", err)
		} else {
			updaterWindow := updatertheme.NewBuiltinWindow()
			updatertheme.SetWindow(updaterWindow)
			if err := wailsApp.Updater.Init(updater.Config{
				CurrentVersion: currentVersion,
				Providers:      []updater.Provider{gh},
				PublicKey:      updatecheck.NormalizePublicKey(params.UpdaterPublicKey),
				Window:         updaterWindow,
			}); err != nil {
				wailsApp.Logger.Error("updater: init", "error", err)
			} else {
				platform.EnableAutoRestartAfterUpdate(wailsApp)
				if parsed.ResumeUpdate && runtime.GOOS == "windows" && winutil.IsProcessElevated() {
					platform.ResumeUpdateOnStartup(wailsApp)
				}
			}
		}

	}

	if params.CrashSubmitted {
		EmitToast("success", "i18n:Toast_CrashReported", "", 0)
	}
	if toast := strings.TrimSpace(params.StartupToast); toast != "" {
		EmitToast("success", toast, "", 6000)
	}
	var ipcStop func()
	wailsApp.OnShutdown(func() {
		params.DiscordRPC.StopForExit()
		if ipcStop != nil {
			ipcStop()
		}
		if params.Done != nil {
			close(params.Done)
		}
	})

	ipcStop, err := ipc.StartGUIServer(forwardedCLI.Submit)
	if err != nil {
		log.Printf("ipc server: %v", err)
	}

	winOpts := mainWindowOptions(guiSettings, parsed)
	// The interface scale can change while the app runs; a window rebuilt after
	// being closed in the tray takes the current one.
	var interfaceScaleMu sync.Mutex
	interfaceScale := guiSettings.InterfaceScale
	var trayMgr *tray.Manager
	var host *mainWindowHost
	host = newMainWindowHost(wailsApp, func() application.WebviewWindowOptions {
		return rebuiltMainWindowOptions(guiSettings, parsed)
	}, func(win *application.WebviewWindow, visible bool) {
		if !platform.InGamescopeSession() {
			registerWindowPlacement(wailsApp, win, disp.PlatformSvc, platform.SavedWindowPlacement(currentGUISettings(guiSettings)))
		}
		interfaceScaleMu.Lock()
		scale := interfaceScale
		interfaceScaleMu.Unlock()
		registerInitialInterfaceScale(win, scale)
		screenprivacy.Follow(win)
		registerControllerInputGating(win, params.ControllerInput, visible)
		win.OnWindowEvent(events.Common.WindowFilesDropped, func(event *application.WindowEvent) {
			files := event.Context().DroppedFiles()
			if len(files) == 0 {
				return
			}
			details := event.Context().DropTargetDetails()
			wailsApp.Event.Emit(shortcuts.FilesDroppedEvent, shortcuts.FilesDroppedPayload{
				Files: files,
				Target: shortcuts.FileDropTargetDetails{
					ElementID: details.ElementID,
					ClassList: append([]string(nil), details.ClassList...),
					X:         details.X,
					Y:         details.Y,
				},
			})
		})
		trayMgr.RegisterCloseHook(win, func() bool { return host.Releasing(win) })
	})
	mainWindows = host

	trayDeps := tray.Deps{
		SwapBasic: func(platformKey, uniqueID string) error {
			return disp.BasicSvc.SwapToAccount(platformKey, uniqueID, nil)
		},
		SwapSteam: func(steamID64 string, personaState int) error {
			return disp.SteamSvc.SwapToSteamAccount(steamID64, personaState, nil)
		},
	}
	if releasesMainWindowInTray {
		// Closing the main window in the tray must not end the app, so closing
		// it for good has to quit explicitly.
		trayDeps.QuitAfterClose = wailsApp.Quit
	}
	trayMgr = tray.NewManager(wailsApp, host, trayDeps)
	host.canRelease = func() bool { return releasesMainWindowInTray && !trayMgr.IsQuitting() }
	host.start(winOpts)

	platform.SetInterfaceScaleHandler(func(scale float64) {
		interfaceScaleMu.Lock()
		interfaceScale = scale
		interfaceScaleMu.Unlock()
		application.InvokeAsync(func() {
			if win := host.window(); win != nil {
				applyInterfaceScale(win, scale)
			}
		})
	})
	defer platform.SetInterfaceScaleHandler(nil)
	registerNotificationResponseHandler(wailsApp, host, notifier)
	tray.SetMenuRefresh(trayMgr.RefreshMenu)
	if !security.AppLocked() {
		basic.SyncAllTrayKnownAccounts()
		steam.SyncTrayKnownAccounts()
	}
	trayMgr.Start(params.TrayIconPNG)

	basic.SetLiveAccountIDResolver(func(platformKey string) (string, error) {
		if strings.EqualFold(strings.TrimSpace(platformKey), "Steam") {
			return steam.CurrentLiveSteamID64()
		}
		return basic.CurrentLiveUniqueID(basic.FlowDeps{PS: params.Dispatch.PlatformSvc}, platformKey)
	})
	// Lets the CS2 stats chain prefer the ranks the Steam Guard sweep already
	// read from Valve, falling through to the public APIs for accounts it has
	// nothing for. Registered here for the same reason as the resolver above:
	// internal/basic cannot import internal/steamguard.
	steamguard.RegisterCS2RankCollector()
	params.Dispatch.BasicSvc.StartGameStatsProcessMonitor()
	steam.StartSteamAppListMonitor()
	go runIdleHeapRelease(wailsApp.Context())
	// Suspends the account list's animated avatar frames while a game is holding
	// the screen. Event-driven, so an idle machine pays nothing for it.
	platform.StartScreenCoverWatch()

	ctx := wailsApp.Context()
	go func() {
		defer crashlog.Capture()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		last := ""
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			current := platform.CurrentWindowsAccentColor()
			if current != "" && current != last {
				last = current
				_ = wailsApp.Event.Emit(platform.WindowsAccentChangedEvent, current)
			}
		}
	}()

	err = wailsApp.Run()
	if err != nil {
		slog.Error("app run", "err", err)
	}
}

func argvWithoutExecutable(args []string) []string {
	if len(args) == 0 {
		return nil
	}
	return append([]string(nil), args[1:]...)
}

func handleForwardedCLI(app *application.App, disp *Dispatch, argv []string) {
	if app == nil || disp == nil {
		return
	}
	idx, idxErr := cli.LoadPlatformIndex()
	idxPtr := idx
	if idxErr != nil {
		idxPtr = nil
	}
	p, parseErr := cli.Parse(argv, idxPtr)
	if parseErr != nil {
		application.InvokeAsync(func() {
			EmitToast("error", "CLI", parseErr.Error(), 0)
		})
		return
	}
	application.InvokeAsync(func() {
		dispatchCLIInGUI(app, p, disp)
	})
}

// registerControllerInputGating keeps the gamepad poll off while the window is
// in the tray, minimised, or sitting behind whatever the user is actually
// using - in each case nothing can act on what the poll reads.
//
// The starting state comes from the window options rather than win.IsVisible():
// that call dispatches to the main thread, which is not pumping until Run().
// WindowFocus is in the resume set as a backstop — whichever route brought the
// window back, one the user is interacting with is on screen.
func registerControllerInputGating(win *application.WebviewWindow, svc *controllerinput.Service, initiallyVisible bool) {
	if win == nil || svc == nil {
		return
	}
	svc.SetWindowVisible(initiallyVisible)
	for _, gone := range []events.WindowEventType{
		events.Common.WindowHide,
		events.Common.WindowMinimise,
	} {
		win.OnWindowEvent(gone, func(*application.WindowEvent) { svc.SetWindowVisible(false) })
	}
	for _, back := range []events.WindowEventType{
		events.Common.WindowShow,
		events.Common.WindowUnMinimise,
		events.Common.WindowRestore,
		events.Common.WindowMaximise,
		events.Common.WindowFocus,
	} {
		win.OnWindowEvent(back, func(*application.WindowEvent) { svc.SetWindowVisible(true) })
	}
	win.OnWindowEvent(events.Common.WindowLostFocus, func(*application.WindowEvent) { svc.SetWindowFocused(false) })
	win.OnWindowEvent(events.Common.WindowFocus, func(*application.WindowEvent) { svc.SetWindowFocused(true) })
}

func registerNotificationResponseHandler(app *application.App, win tray.MainWindow, notifier *notifications.NotificationService) {
	if notifier == nil {
		return
	}
	notifier.OnNotificationResponse(func(result notifications.NotificationResult) {
		if result.Error != nil {
			if app != nil {
				app.Logger.Warn("notification response", "error", result.Error)
			}
			return
		}
		if win != nil {
			win.Show()
		}
	})
}

func dispatchCLIInGUI(app *application.App, p cli.Parsed, disp *Dispatch) {
	if p.StartInTray {
		application.InvokeSync(func() {
			if mainWindows != nil {
				mainWindows.Hide()
				return
			}
			w := app.Window.Current()
			if w != nil {
				_ = w.Hide()
			}
		})
	}
	switch p.Kind {
	case cli.KindSwapSteam:
		if err := disp.SteamSvc.SwapToSteamAccount(p.SteamID64, p.PersonaState, p.PassthroughLaunchArgs); err != nil {
			EmitToast("error", "Steam", err.Error(), 0)
			return
		}
		if err := disp.LaunchAfterSwap(p); err != nil {
			EmitToast("error", "i18n:Button_Launch", err.Error(), 0)
		}
	case cli.KindSwapBasic:
		if err := basic.SwapTo(basic.FlowDeps{PS: disp.PlatformSvc}, p.PlatformKey, p.UniqueID, p.PassthroughLaunchArgs); err != nil {
			EmitToast("error", "i18n:CLI_Swap", err.Error(), 0)
			return
		}
		if err := disp.LaunchAfterSwap(p); err != nil {
			EmitToast("error", "i18n:Button_Launch", err.Error(), 0)
		}
	case cli.KindLogout:
		if err := disp.RunLogout(p); err != nil {
			EmitToast("error", "i18n:CLI_Logout", err.Error(), 0)
		}
	case cli.KindOpenPage:
		j := p.RouteJSONForOpenPage()
		if mainWindows != nil && mainWindows.Closed() {
			// A rebuilt window's page has not loaded yet, so an event now would
			// go nowhere; it reads the route as it starts, like a cold launch.
			platform.SetStartupNavigateHint(j)
			mainWindows.Show()
			return
		}
		showMainWindow(app)
		if j != "" {
			app.Event.Emit("navigate", j)
		}
	default:
		showMainWindow(app)
		_ = app.Event.Emit("navigate", `{"page":"home"}`)
	}
}

// mainWindows is the main window's host once RunGUI has made one.
var mainWindows *mainWindowHost

// showMainWindow brings the main window to the front, rebuilding it if it was
// closed in the tray.
func showMainWindow(app *application.App) {
	if mainWindows != nil {
		mainWindows.Show()
		return
	}
	application.InvokeSync(func() {
		w := app.Window.Current()
		if w != nil {
			w.Show().Focus()
		}
	})
}

func syncProtocolRegistration() {
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return
	}
	s, err := platform.LoadAppSettings(exeDir)
	if err != nil || !s.ProtocolEnabled {
		return
	}
	self, err := os.Executable()
	if err != nil {
		return
	}
	_ = winutil.RegisterProtocol(filepath.Clean(self))
}

// linuxProgramName is what g_set_prgname reports. It names the process to the
// session, but it is NOT what a Wayland compositor matches on: Wails builds a
// GtkApplication whose id wins as the app_id. See appName.
const linuxProgramName = "tcno-acc-switcher"

// appName is the name Wails shows and, lowercased with non-alphanumerics turned
// to underscores, the tail of the "org.wails.<name>" GtkApplication id it
// derives. That id is the Wayland app_id, so renaming the app renames the thing
// build/linux/desktop has to declare as StartupWMClass to keep its icon.
const appName = "TcNo Account Switcher"
