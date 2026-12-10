package app

import (
	"runtime/debug"
	"time"
)

// startupHeapReleaseDelay is long enough for the window to have loaded and the
// startup work - the Steam catalogue warm, the first account and platform
// reads, the frontend's asset requests - to have finished and left its garbage
// behind.
const startupHeapReleaseDelay = 15 * time.Second

// scheduleStartupHeapRelease returns the heap startup used and then freed to the
// OS, once.
//
// Startup allocates far more than the app keeps afterwards. Go hands freed heap
// back only gradually, and stops while what it holds is within about a tenth of
// the next collection's goal, so about 10 MB of empty pages stayed committed to
// the process for as long as it sat idle. That is about a third of what Task
// Manager shows for the switcher on its home page.
//
// Only pages with nothing live in them are released. Live data stays where it
// is, so nothing in use has to be faulted back in. A freed page that the heap
// reuses later costs one demand-zero fault, the same as when it was first
// allocated.
func scheduleStartupHeapRelease() {
	time.AfterFunc(startupHeapReleaseDelay, debug.FreeOSMemory)
}
