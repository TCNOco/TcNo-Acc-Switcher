package app

import (
	"context"
	"testing"
	"time"
)

func TestRunIdleHeapReleaseStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runIdleHeapRelease(ctx)
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("runIdleHeapRelease kept running after its context ended")
	}
}
