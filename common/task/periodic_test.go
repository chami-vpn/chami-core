package task_test

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xtls/xray-core/common"
	. "github.com/xtls/xray-core/common/task"
)

func TestPeriodicTaskStop(t *testing.T) {
	var value atomic.Int32
	task := &Periodic{
		Interval: time.Second * 2,
		Execute: func() error {
			value.Add(1)
			return nil
		},
	}
	common.Must(task.Start())
	time.Sleep(time.Second * 5)
	common.Must(task.Close())
	if got := value.Load(); got != 2 {
		t.Fatal("expected 2, but got ", got)
	}
	time.Sleep(time.Second * 4)
	if got := value.Load(); got != 2 {
		t.Fatal("expected 2, but got ", got)
	}
	common.Must(task.Start())
	time.Sleep(time.Second * 3)
	if got := value.Load(); got != 3 {
		t.Fatal("Expected 3, but ", got)
	}
	common.Must(task.Close())
}

func TestPeriodicCloseAndRestartDuringExecuteNoDuplicateTimers(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var count atomic.Int32

	p := &Periodic{
		Interval: 40 * time.Millisecond,
		Execute: func() error {
			if count.Add(1) == 1 {
				entered <- struct{}{}
				<-release
			}
			return nil
		},
	}
	defer p.Close()

	common.Must(p.Start())
	<-entered

	// Close and restart while generation 1 Execute is still blocked.
	common.Must(p.Close())
	common.Must(p.Start())
	close(release)

	// Wait long enough for ~4 intervals of a single timer; duplicate chains would double this.
	time.Sleep(180 * time.Millisecond)
	common.Must(p.Close())

	got := count.Load()
	if got < 2 || got > 7 {
		t.Fatalf("unexpected execution count %d (suspected duplicate or stopped timer chain)", got)
	}
}

func TestPeriodicStartDuringErrorExecuteNoLostWakeup(t *testing.T) {
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	secondRun := make(chan struct{}, 1)
	var runs atomic.Int32

	p := &Periodic{
		Interval: 20 * time.Millisecond,
		Execute: func() error {
			n := runs.Add(1)
			if n == 1 {
				entered <- struct{}{}
				<-release
				return errors.New("nothing to do")
			}
			select {
			case secondRun <- struct{}{}:
			default:
			}
			return nil
		},
	}
	defer p.Close()

	common.Must(p.Start())
	<-entered
	// Caller enqueues work and calls Start while Execute is about to return a stop error.
	common.Must(p.Start())
	close(release)

	select {
	case <-secondRun:
	case <-time.After(time.Second):
		t.Fatal("periodic task stopped despite concurrent Start() during error-returning Execute()")
	}
}
