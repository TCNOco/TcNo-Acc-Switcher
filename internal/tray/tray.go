package tray

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"TcNo-Acc-Switcher/internal/i18n"
	"TcNo-Acc-Switcher/internal/platform"
	"TcNo-Acc-Switcher/internal/profileimage"
	"TcNo-Acc-Switcher/internal/security"
	"TcNo-Acc-Switcher/internal/winutil"

	"github.com/nfnt/resize"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	_ "golang.org/x/image/webp"
	_ "image/gif"
	_ "image/jpeg"
)

// Deps wires the tray to swap backends without import cycles.
type Deps struct {
	SwapBasic func(platformKey, uniqueID string) error
	SwapSteam func(steamID64 string, personaState int) error
	// QuitAfterClose is called once the main window closes for good rather
	// than to the tray. Set where closing the last window does not end the app
	// by itself.
	QuitAfterClose func()
}

// MainWindow is the main window as the tray sees it. The window itself may be
// closed while the app sits in the tray, so the tray never holds it.
type MainWindow interface {
	// Show brings the main window to the front, rebuilding it if it was closed.
	Show()
}

// Manager owns the Wails system tray and menu rebuilds.
type Manager struct {
	app     *application.App
	win     MainWindow
	systray *application.SystemTray
	deps    Deps

	quitting atomic.Bool
}

// NewManager constructs a tray manager (does not Run the tray yet).
func NewManager(app *application.App, win MainWindow, deps Deps) *Manager {
	return &Manager{app: app, win: win, deps: deps}
}

// SetQuitting marks the next close as a real shutdown (do not minimize to tray).
func (m *Manager) SetQuitting(v bool) {
	m.quitting.Store(v)
}

// IsQuitting reports whether a full application quit was requested.
func (m *Manager) IsQuitting() bool {
	return m.quitting.Load()
}

// RegisterCloseHook intercepts closing win to optionally hide it to the tray
// instead of destroying it. released reports whether this close is the app
// closing the window itself to free memory while it sits in the tray, which
// must go through. Called for every main window, since one closed in the tray is
// replaced by a new one.
func (m *Manager) RegisterCloseHook(win *application.WebviewWindow, released func() bool) {
	if win == nil {
		return
	}
	win.RegisterHook(events.Common.WindowClosing, func(ev *application.WindowEvent) {
		if m.IsQuitting() || (released != nil && released()) {
			return
		}
		exeDir, err := platform.ResolveExeDir()
		if err != nil {
			m.closeWithoutTray()
			return
		}
		s, err := platform.LoadAppSettings(exeDir)
		if err != nil {
			m.closeWithoutTray()
			return
		}
		if !s.ExitToTray {
			m.closeWithoutTray()
			return
		}
		ev.Cancel()
		win.Hide()
	})
}

func (m *Manager) closeWithoutTray() {
	m.SetQuitting(true)
	if m.systray != nil {
		m.systray.Destroy()
		m.systray = nil
	}
	if m.deps.QuitAfterClose != nil {
		// Async, so the close this hook is part of finishes first.
		application.InvokeAsync(m.deps.QuitAfterClose)
	}
}

// MaybeHideMainWindow hides the main window when MinimizeOnSwitch is enabled in app settings.
func MaybeHideMainWindow() {
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return
	}
	s, err := platform.LoadAppSettings(exeDir)
	if err != nil || !s.MinimizeOnSwitch {
		return
	}
	application.InvokeSync(func() {
		app := application.Get()
		if app == nil {
			return
		}
		w := app.Window.Current()
		if w == nil {
			return
		}
		w.Hide()
	})
}

// fitTrayIcon renders iconPNG at the size this OS wants a tray icon to be.
//
// The shipped art is deliberately larger than any tray draws it, so every host
// scales down rather than up. Downscaling to SM_CXSMICON here with Lanczos
// beats letting GDI stretch it at fractional DPIs. Hosts that want the source
// untouched report no size and get the original bytes back.
func fitTrayIcon(iconPNG []byte) []byte {
	size := winutil.TrayIconSize()
	if size <= 0 || len(iconPNG) == 0 {
		return iconPNG
	}
	src, err := png.Decode(bytes.NewReader(iconPNG))
	if err != nil {
		return iconPNG
	}
	b := src.Bounds()
	if b.Dx() == size && b.Dy() == size {
		return iconPNG
	}
	var out bytes.Buffer
	if err := png.Encode(&out, resize.Resize(uint(size), uint(size), src, resize.Lanczos3)); err != nil {
		return iconPNG
	}
	return out.Bytes()
}

// Start creates the systray, wires menu actions, and calls Run().
func (m *Manager) Start(iconPNG []byte) {
	if m.app == nil {
		return
	}
	m.systray = m.app.SystemTray.New()
	if len(iconPNG) > 0 {
		m.systray.SetIcon(fitTrayIcon(iconPNG))
	}
	m.systray.SetLabel("TcNo Account Switcher")
	m.rebuildMenuLocked()

	m.systray.OnDoubleClick(func() {
		m.showHome()
	})

	m.app.OnShutdown(func() {
		if m.systray != nil {
			m.systray.Destroy()
		}
	})

	m.systray.Run()
}

// RefreshMenu rebuilds the tray menu from disk (call after MRU updates).
func (m *Manager) RefreshMenu() {
	if m.systray == nil {
		return
	}
	application.InvokeSync(m.rebuildMenuLocked)
}

func (m *Manager) rebuildMenuLocked() {
	if m.systray == nil {
		return
	}
	menu := application.NewMenu()
	tr := m.trayTranslator()

	if security.AppLocked() {
		menu.Add(trayText(tr, "Tray_Unlock", nil, "Unlock")).OnClick(func(_ *application.Context) {
			m.showHome()
		})
		menu.Add(trayText(tr, "Tray_Exit", nil, "Exit")).OnClick(func(_ *application.Context) {
			m.SetQuitting(true)
			m.app.Quit()
		})
		m.systray.SetMenu(menu)
		return
	}

	menu.Add("TcNo Account Switcher").OnClick(func(_ *application.Context) {
		m.showHome()
	})

	users, err := LoadUsers()
	if err != nil {
		slog.Default().Warn("tray: load users", slog.Any("err", err))
		users = map[string][]TrayUser{}
	}
	keys := make([]string, 0, len(users))
	for k := range users {
		keys = append(keys, k)
	}
	// stable submenu order
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if strings.ToLower(keys[i]) > strings.ToLower(keys[j]) {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}

	for _, plat := range keys {
		list := users[plat]
		if len(list) == 0 {
			continue
		}
		sub := menu.AddSubmenu(plat)
		for _, u := range list {
			u := u
			plat := plat
			vars := map[string]string{"account": u.Name}
			item := sub.Add(trayText(tr, "Tray_Switch", vars, "Switch to: {account}"))
			if b := menuBitmapForAccount(plat, u.Arg); len(b) > 0 {
				item.SetBitmap(b)
			}
			item.OnClick(func(_ *application.Context) {
				if err := m.handleAccountClick(plat, u.Arg); err != nil {
					slog.Default().Warn("tray switch failed", slog.Any("err", err))
					platform.NotifyNative("tcno-tray-switch-failed", "TcNo Account Switcher", err.Error(), map[string]interface{}{
						"type":     "tray-switch-failed",
						"platform": plat,
					})
				}
				m.RefreshMenu()
			})
		}
	}

	menu.AddSeparator()
	menu.Add(trayText(tr, "Tray_Exit", nil, "Exit")).OnClick(func(_ *application.Context) {
		m.SetQuitting(true)
		m.app.Quit()
	})

	m.systray.SetMenu(menu)
}

// trayText keeps native tray menus readable when localization resources are
// unavailable, while preserving translated labels whenever they resolve.
func trayText(tr func(string, map[string]string) string, key string, vars map[string]string, fallback string) string {
	translated := strings.TrimSpace(tr(key, vars))
	if translated != "" && translated != key {
		return translated
	}
	for name, value := range vars {
		fallback = strings.ReplaceAll(fallback, "{"+name+"}", value)
	}
	return fallback
}

func (m *Manager) trayTranslator() func(string, map[string]string) string {
	exeDir, err := platform.ResolveExeDir()
	if err != nil {
		return func(key string, vars map[string]string) string {
			return i18n.T("", "en-US", key, vars)
		}
	}
	settings, err := platform.LoadAppSettings(exeDir)
	language := "en-US"
	if err == nil && strings.TrimSpace(settings.Language) != "" {
		language = settings.Language
	}
	return func(key string, vars map[string]string) string {
		return i18n.T(exeDir, language, key, vars)
	}
}

func (m *Manager) showHome() {
	if m.win != nil {
		m.win.Show()
	}
	if m.app != nil {
		_ = m.app.Event.Emit("navigate", `{"page":"home"}`)
	}
}

func (m *Manager) handleAccountClick(platformKey, arg string) error {
	if err := security.RequireUnlocked(); err != nil {
		return err
	}
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return fmt.Errorf("empty tray arg")
	}
	if strings.HasPrefix(strings.ToLower(arg), "+s:") {
		id := strings.TrimSpace(arg[3:])
		if m.deps.SwapSteam == nil {
			return fmt.Errorf("steam swap not wired")
		}
		return m.deps.SwapSteam(id, -1)
	}
	if strings.HasPrefix(arg, "+") {
		rest := strings.TrimPrefix(arg, "+")
		i := strings.Index(rest, ":")
		if i <= 0 || i >= len(rest)-1 {
			return fmt.Errorf("bad tray arg")
		}
		uid := strings.TrimSpace(rest[i+1:])
		if m.deps.SwapBasic == nil {
			return fmt.Errorf("basic swap not wired")
		}
		return m.deps.SwapBasic(platformKey, uid)
	}
	return fmt.Errorf("unrecognized tray arg")
}

var (
	menuBitmapCacheMu sync.RWMutex
	menuBitmapCache   = map[string][]byte{}
)

func cacheKey(platformKey, arg string) string {
	return platformKey + "|" + arg
}

func menuBitmapForAccount(platformKey, arg string) []byte {
	if runtime.GOOS != "windows" {
		return nil
	}
	key := cacheKey(platformKey, arg)
	menuBitmapCacheMu.RLock()
	if cached, ok := menuBitmapCache[key]; ok {
		menuBitmapCacheMu.RUnlock()
		return append([]byte(nil), cached...)
	}
	menuBitmapCacheMu.RUnlock()

	uid := trayUniqueFromArg(arg)
	if uid == "" {
		return nil
	}
	for _, imageID := range trayImageCandidateIDs(platformKey, uid) {
		if imageID != uid && profileimage.HasManualProfileMarker(platformKey, uid) {
			continue
		}
		p, ok := profileimage.CachedFilePath(platformKey, imageID)
		if !ok {
			continue
		}
		st, err := os.Stat(p)
		if err != nil || st.Size() > 512*1024 {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil || len(b) == 0 {
			continue
		}
		out := cachedImageBytesAsMenuPNG(b)
		if len(out) == 0 {
			continue
		}
		menuBitmapCacheMu.Lock()
		menuBitmapCache[key] = append([]byte(nil), out...)
		menuBitmapCacheMu.Unlock()
		return out
	}
	return nil
}

func trayImageCandidateIDs(platformKey, uid string) []string {
	ids := []string{uid}
	if strings.EqualFold(strings.TrimSpace(platformKey), "steam") {
		ids = append(ids, uid+"_static")
	}
	return ids
}

func cachedImageBytesAsMenuPNG(b []byte) []byte {
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	img = scaleDownForTrayMenu(img, 32)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	out := buf.Bytes()
	if len(out) > 512*1024 {
		return nil
	}
	return out
}

func scaleDownForTrayMenu(img image.Image, maxSide int) image.Image {
	if maxSide <= 0 || img == nil {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxSide && h <= maxSide {
		return img
	}
	var nw, nh uint
	if w >= h {
		nw = uint(maxSide)
		nh = uint(int64(h) * int64(maxSide) / int64(w))
		if nh < 1 {
			nh = 1
		}
	} else {
		nh = uint(maxSide)
		nw = uint(int64(w) * int64(maxSide) / int64(h))
		if nw < 1 {
			nw = 1
		}
	}
	return resize.Resize(nw, nh, img, resize.Lanczos2)
}

func trayUniqueFromArg(arg string) string {
	arg = strings.TrimSpace(arg)
	if strings.HasPrefix(strings.ToLower(arg), "+s:") {
		return strings.TrimSpace(arg[3:])
	}
	if strings.HasPrefix(arg, "+") {
		rest := strings.TrimPrefix(arg, "+")
		i := strings.Index(rest, ":")
		if i >= 0 && i < len(rest)-1 {
			return strings.TrimSpace(rest[i+1:])
		}
	}
	return ""
}
