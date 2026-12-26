package task

import (
	"sync"
	"time"
)

// Periodic is a task that runs periodically.
type Periodic struct {
	// Interval of the task being run
	Interval time.Duration
	// Execute is the task function
	Execute func() error

	access    sync.Mutex
	timer     *time.Timer
	running   bool
	executing bool
	restart   bool
	gen       uint64
}

func (t *Periodic) checkedExecute(gen uint64) error {
	t.access.Lock()
	if !t.running || t.gen != gen {
		t.access.Unlock()
		return nil
	}
	t.executing = true
	t.restart = false
	t.access.Unlock()

	err := t.Execute()

	t.access.Lock()
	defer t.access.Unlock()

	if t.gen != gen {
		return nil
	}
	t.executing = false
	if !t.running {
		return nil
	}
	if err != nil && !t.restart {
		t.running = false
		t.timer = nil
		return err
	}
	t.restart = false
	t.timer = time.AfterFunc(t.Interval, func() {
		t.checkedExecute(gen)
	})

	return nil
}

// Start implements common.Runnable.
func (t *Periodic) Start() error {
	t.access.Lock()
	defer t.access.Unlock()

	if t.running {
		if t.executing {
			t.restart = true
		}
		return nil
	}
	t.running = true
	t.restart = false
	t.gen++
	gen := t.gen
	t.timer = time.AfterFunc(t.Interval, func() {
		t.checkedExecute(gen)
	})

	return nil
}

// Close implements common.Closable.
func (t *Periodic) Close() error {
	t.access.Lock()
	defer t.access.Unlock()

	t.running = false
	t.executing = false
	t.restart = false
	t.gen++
	if t.timer != nil {
		t.timer.Stop()
		t.timer = nil
	}

	return nil
}
