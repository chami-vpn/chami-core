package signal

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReplacedActivityTimerCheck(t *testing.T) {
	for _, activity := range []bool{false, true} {
		name := "idle"
		if activity {
			name = "active"
		}
		t.Run(name, func(t *testing.T) {
			calls := 0
			timer := CancelAfterInactivity(context.Background(), func() { calls++ }, time.Hour)
			t.Cleanup(func() { timer.SetTimeout(0) })

			// A tick has passed Periodic's closed check but has not called Execute yet.
			stale := timer.checkTask.Execute
			timer.Update()
			timer.SetTimeout(time.Hour)
			current := timer.checkTask.Execute
			if activity {
				timer.Update()
			}
			stale()
			if calls != 0 {
				t.Fatal("replaced check expired the new timer")
			}
			if activity {
				current()
				if calls != 0 {
					t.Fatal("replaced check consumed the new timer's activity")
				}
			}
			current()
			timer.SetTimeout(0)
			timer.SetTimeout(time.Hour)
			stale()
			current()
			if calls != 1 {
				t.Fatalf("got %d timeout callbacks, want one", calls)
			}
		})
	}
}

func TestActivityTimerConcurrentStopAndReset(t *testing.T) {
	var calls atomic.Int32
	timer := CancelAfterInactivity(context.Background(), func() { calls.Add(1) }, time.Hour)
	start := make(chan struct{})
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			<-start
			timer.Update()
			timer.SetTimeout(time.Hour)
			timer.SetTimeout(0)
		})
	}
	close(start)
	group.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("got %d timeout callbacks, want one", got)
	}
}
