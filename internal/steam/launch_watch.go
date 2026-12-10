package steam

import (
	"log/slog"
	"runtime"
	"sync"
	"time"

	"TcNo-Acc-Switcher/internal/actionlog"
	"TcNo-Acc-Switcher/internal/crashlog"
	"TcNo-Acc-Switcher/internal/winutil"
)

// A Steam started right after the previous one shut down can find leftovers of
// that instance, hand its start to them and exit, leaving no Steam at all. A
// second launch then works, so the switch does it instead of the user.
const (
	steamLaunchWatch = 15 * time.Second
	steamLaunchPoll  = 500 * time.Millisecond
	// Polls in a row with no Steam process before it counts as gone. Steam's
	// own update restart starts the new process before the old one exits.
	steamGonePolls = 2
)

// steamLaunchWatches lets anything that closes Steam on purpose stop a pending
// watch first, so a quick second switch is not undone by the first one's relaunch.
var steamLaunchWatches struct {
	mu  sync.Mutex
	gen uint64
}

// stopSteamLaunchWatch cancels any pending relaunch. Call it before closing Steam.
func stopSteamLaunchWatch() { beginSteamLaunchWatch() }

// beginSteamLaunchWatch starts a new watch, replacing any earlier one.
func beginSteamLaunchWatch() uint64 {
	steamLaunchWatches.mu.Lock()
	defer steamLaunchWatches.mu.Unlock()
	steamLaunchWatches.gen++
	return steamLaunchWatches.gen
}

// startIfCurrent runs start only if no close or newer watch has replaced gen.
// The lock is held through the launch, so a close that begins meanwhile waits
// and then closes the Steam this started.
func startIfCurrent(gen uint64, start func() error) (bool, error) {
	steamLaunchWatches.mu.Lock()
	defer steamLaunchWatches.mu.Unlock()
	if steamLaunchWatches.gen != gen {
		return false, nil
	}
	return true, start()
}

// watchSteamLaunch relaunches Steam once if it disappears shortly after the
// switch started it. Only the Windows client has been seen doing this.
func watchSteamLaunch(exe string, args []string, opts winutil.StartOpts) {
	if runtime.GOOS != "windows" {
		return
	}
	gen := beginSteamLaunchWatch()
	go func() {
		defer crashlog.Capture()
		started := false
		relaunched, err := relaunchIfSteamVanishes(steamIsRunning, func() (err error) {
			started, err = startIfCurrent(gen, func() error { return winutil.Start(exe, args, opts) })
			return err
		}, time.Sleep, steamLaunchWatch, steamLaunchPoll)
		if !relaunched || !started {
			return
		}
		actionlog.Record("steam:relaunch", exe, "steam exited right after the switch launched it", err)
		if err != nil {
			steamLog().Warn("relaunch steam after it exited on start", slog.Any("err", err))
			return
		}
		steamLog().Info("steam exited right after launch; started it again")
	}()
}

func relaunchIfSteamVanishes(running func() bool, relaunch func() error, sleep func(time.Duration), watch, poll time.Duration) (bool, error) {
	gone := 0
	for waited := time.Duration(0); waited < watch; waited += poll {
		sleep(poll)
		if running() {
			gone = 0
			continue
		}
		gone++
		if gone >= steamGonePolls {
			return true, relaunch()
		}
	}
	return false, nil
}
