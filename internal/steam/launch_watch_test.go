package steam

import (
	"errors"
	"testing"
	"time"
)

func runLaunchWatch(states []bool, relaunchErr error) (relaunched bool, calls int, err error) {
	i := 0
	running := func() bool {
		if i >= len(states) {
			return true
		}
		s := states[i]
		i++
		return s
	}
	relaunched, err = relaunchIfSteamVanishes(running, func() error {
		calls++
		return relaunchErr
	}, func(time.Duration) {}, 10*time.Second, time.Second)
	return relaunched, calls, err
}

func TestRelaunchIfSteamVanishes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		states []bool
		want   bool
	}{
		{"stays running", []bool{true, true, true}, false},
		{"exits before the first check", []bool{false, false}, true},
		{"starts then exits", []bool{true, true, false, false}, true},
		{"brief gap during its own restart", []bool{true, false, true, true}, false},
		{"exits after the watch", []bool{true, true, true, true, true, true, true, true, true, true, false, false}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			relaunched, calls, err := runLaunchWatch(tc.states, nil)
			if relaunched != tc.want || calls != map[bool]int{true: 1, false: 0}[tc.want] || err != nil {
				t.Fatalf("relaunched=%t calls=%d err=%v; want relaunched=%t", relaunched, calls, err, tc.want)
			}
		})
	}
}

func TestRelaunchIfSteamVanishesReportsLaunchFailure(t *testing.T) {
	launchErr := errors.New("launch failed")
	relaunched, calls, err := runLaunchWatch([]bool{false, false, false, false}, launchErr)
	if !relaunched || calls != 1 || !errors.Is(err, launchErr) {
		t.Fatalf("relaunched=%t calls=%d err=%v", relaunched, calls, err)
	}
}

func TestClosingSteamCancelsPendingRelaunch(t *testing.T) {
	launches := 0
	start := func() error { launches++; return nil }

	gen := beginSteamLaunchWatch()
	stopSteamLaunchWatch()
	if started, _ := startIfCurrent(gen, start); started || launches != 0 {
		t.Fatalf("relaunch ran after Steam was closed on purpose: started=%t launches=%d", started, launches)
	}

	older := beginSteamLaunchWatch()
	newer := beginSteamLaunchWatch()
	if started, _ := startIfCurrent(older, start); started {
		t.Fatal("an older switch's watch relaunched Steam")
	}
	if started, err := startIfCurrent(newer, start); !started || err != nil || launches != 1 {
		t.Fatalf("current watch: started=%t err=%v launches=%d", started, err, launches)
	}
}
