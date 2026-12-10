package signal

import (
	"context"
	"sync"
	"time"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/task"
)

type ActivityUpdater interface {
	Update()
}

type ActivityTimer struct {
	mu        sync.Mutex
	updated   chan struct{}
	checkTask *task.Periodic
	onTimeout func()
	stopped   bool
}

func (t *ActivityTimer) Update() {
	select {
	case t.updated <- struct{}{}:
	default:
	}
}

// A nil source requests immediate cancellation; a periodic check may only
// consume activity or expire the timer while its own schedule is current.
func (t *ActivityTimer) expire(source *task.Periodic) {
	t.mu.Lock()
	if t.stopped || (source != nil && t.checkTask != source) {
		t.mu.Unlock()
		return
	}
	if source != nil {
		select {
		case <-t.updated:
			t.mu.Unlock()
			return
		default:
		}
	}
	t.stopped = true
	common.CloseIfExists(t.checkTask)
	t.mu.Unlock()
	t.onTimeout()
}

func (t *ActivityTimer) SetTimeout(timeout time.Duration) {
	if timeout == 0 {
		t.expire(nil)
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopped {
		return
	}
	newCheckTask := &task.Periodic{Interval: timeout}
	newCheckTask.Execute = func() error {
		t.expire(newCheckTask)
		return nil
	}
	common.CloseIfExists(t.checkTask)
	select {
	case <-t.updated:
	default:
	}
	t.checkTask = newCheckTask
	common.Must(newCheckTask.Start())
}

func CancelAfterInactivity(ctx context.Context, cancel context.CancelFunc, timeout time.Duration) *ActivityTimer {
	timer := &ActivityTimer{
		updated:   make(chan struct{}, 1),
		onTimeout: cancel,
	}
	timer.SetTimeout(timeout)
	return timer
}
