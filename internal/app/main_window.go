package app

import (
	"log/slog"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// mainWindowTrayRelease is how long the main window may sit hidden in the tray
// before it is closed. A var so tests can shorten it.
//
// Hidden, the window still keeps WebView2 running: a browser, GPU, renderer
// and utility processes, about 80 MB between them, none of it doing anything
// while nobody can see the page. Closing the window ends them. Reopening from
// the tray then builds a new window and reloads the page, about half a second to
// a second instead of instant, which is why it waits: a window put away for a
// moment comes straight back, and only one left in the tray, typically all day
// after a start with Windows, pays the reload.
var mainWindowTrayRelease = 10 * time.Minute

// mainWindowHost owns the main window, which may be closed while it sits in the
// tray and is rebuilt the next time something shows it. Everything that needs
// the main window goes through here rather than holding the
// *application.WebviewWindow, which goes stale once the window is closed.
type mainWindowHost struct {
	app *application.App
	// options builds the options for a rebuilt window: fresh, so a placement
	// saved since startup is the one used.
	options func() application.WebviewWindowOptions
	// setup wires one window: its event handlers, close hook and per-window
	// state. Runs for the first window and for every rebuild. visible is whether
	// the window starts on screen: asking the window would dispatch to the main
	// thread, which is not pumping yet when the first window is made.
	setup func(win *application.WebviewWindow, visible bool)
	// canRelease reports whether closing the hidden window is allowed now.
	canRelease func() bool

	mu    sync.Mutex
	win   *application.WebviewWindow
	timer *time.Timer
	// released is the window last closed to free WebView2. Window events are
	// delivered asynchronously, so the close-to-tray hook may run well after
	// Close returns; it asks about its own window rather than a flag that could
	// already have been reset.
	released *application.WebviewWindow
}

func newMainWindowHost(app *application.App, options func() application.WebviewWindowOptions, setup func(win *application.WebviewWindow, visible bool)) *mainWindowHost {
	return &mainWindowHost{app: app, options: options, setup: setup}
}

// start creates the first window from opts.
func (h *mainWindowHost) start(opts application.WebviewWindowOptions) *application.WebviewWindow {
	win := h.app.Window.NewWithOptions(opts)
	h.adopt(win, !opts.Hidden)
	if opts.Hidden {
		h.scheduleRelease()
	}
	return win
}

func (h *mainWindowHost) adopt(win *application.WebviewWindow, visible bool) {
	h.mu.Lock()
	h.win = win
	h.mu.Unlock()
	win.OnWindowEvent(events.Common.WindowHide, func(*application.WindowEvent) { h.scheduleRelease() })
	win.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) { h.cancelRelease() })
	if h.setup != nil {
		h.setup(win, visible)
	}
}

// window returns the main window, or nil while it is closed in the tray.
func (h *mainWindowHost) window() *application.WebviewWindow {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.win
}

// Releasing reports whether win is being closed to free WebView2, so the
// close-to-tray hook lets that close through instead of hiding it.
func (h *mainWindowHost) Releasing(win *application.WebviewWindow) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return win != nil && h.released == win
}

// Show brings the main window to the front, rebuilding it first if it was
// closed in the tray.
func (h *mainWindowHost) Show() {
	application.InvokeSync(func() {
		h.ensure().Show().Focus()
	})
}

// Closed reports whether the main window is closed in the tray, so the next
// Show builds a new one whose page loads from scratch.
func (h *mainWindowHost) Closed() bool {
	return h.window() == nil
}

// ensure returns the main window, building a new one if it was released. Main
// thread only.
func (h *mainWindowHost) ensure() *application.WebviewWindow {
	if win := h.window(); win != nil {
		return win
	}
	opts := h.options()
	opts.Hidden = false
	win := h.app.Window.NewWithOptions(opts)
	h.adopt(win, true)
	slog.Info("main window rebuilt after being released from the tray")
	return win
}

// Hide hides the main window if it is open.
func (h *mainWindowHost) Hide() {
	if win := h.window(); win != nil {
		win.Hide()
	}
}

func (h *mainWindowHost) scheduleRelease() {
	if !releasesMainWindowInTray {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.timer != nil {
		h.timer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(mainWindowTrayRelease, func() {
		h.mu.Lock()
		current := h.timer == timer
		if current {
			h.timer = nil
		}
		h.mu.Unlock()
		if current {
			application.InvokeAsync(h.release)
		}
	})
	h.timer = timer
}

func (h *mainWindowHost) cancelRelease() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.timer != nil {
		h.timer.Stop()
		h.timer = nil
	}
}

// release closes the hidden main window. Main thread only.
func (h *mainWindowHost) release() {
	win := h.window()
	if win == nil || win.IsVisible() {
		return
	}
	// Another window - a Steam Guard confirmations window, an embedded browser -
	// shares the same WebView2 processes, so closing this one alone would free
	// nothing; and some of those reach back for the main window. Try again later.
	if len(h.app.Window.GetAll()) > 1 || (h.canRelease != nil && !h.canRelease()) {
		h.scheduleRelease()
		return
	}
	h.mu.Lock()
	h.released = win
	h.win = nil
	h.mu.Unlock()
	win.Close()
	slog.Info("main window released after sitting in the tray", "after", mainWindowTrayRelease)
}
