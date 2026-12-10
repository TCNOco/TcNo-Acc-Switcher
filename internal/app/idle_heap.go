package app

import (
	"context"
	"runtime/debug"
	"runtime/metrics"
	"time"

	"TcNo-Acc-Switcher/internal/crashlog"
)

const (
	// idleHeapCheckEvery is how often the heap is looked at, and how long it
	// must have gone without a collection to count as quiet.
	idleHeapCheckEvery = 15 * time.Second
	// idleHeapMinFree is the least freed heap worth handing back. Below it the
	// release would cost more page faults later than it saves.
	idleHeapMinFree = 4 << 20
)

// runIdleHeapRelease returns freed Go heap to the OS whenever the app has gone
// quiet with a meaningful amount of it on hand, until ctx ends.
//
// Every screen allocates more than it keeps: a platform's account list, the
// Steam games list and its icon warm-up, the startup reads. Go hands freed heap
// back only gradually, and stops while what it holds is within about a tenth
// of the next collection's goal. So after a busy screen, tens of MB of empty
// pages stayed committed to the process for as long as it sat idle on the
// next one, and showed in Task Manager as the switcher's memory.
//
// "Quiet" means no collection ran during the last check interval: the heap
// grew too little to need one, so nothing is allocating heavily and freed
// pages are not about to be reused. While the app is busy, collections keep
// running and nothing is released, so the heap never fights the runtime for
// pages it is about to need again.
//
// Only pages with nothing live in them are released. Live data stays where it
// is, so nothing in use is faulted back in. A released page that the heap
// reuses later costs one demand-zero fault, the same as when it was first
// allocated.
func runIdleHeapRelease(ctx context.Context) {
	defer crashlog.Capture()
	samples := []metrics.Sample{
		{Name: "/gc/cycles/total:gc-cycles"},
		{Name: "/memory/classes/heap/free:bytes"},
	}
	read := func() (cycles, free uint64) {
		metrics.Read(samples)
		return samples[0].Value.Uint64(), samples[1].Value.Uint64()
	}
	lastCycles, _ := read()
	ticker := time.NewTicker(idleHeapCheckEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		cycles, free := read()
		if cycles == lastCycles && free >= idleHeapMinFree {
			debug.FreeOSMemory()
			// FreeOSMemory runs a collection itself; that one must not make the
			// next interval look busy.
			cycles, _ = read()
		}
		lastCycles = cycles
	}
}
