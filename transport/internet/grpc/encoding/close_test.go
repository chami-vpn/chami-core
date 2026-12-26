package encoding

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/buf"
)

type blockedStream struct {
	entered, resume chan struct{}
	sending         atomic.Bool
	closes          atomic.Int32
	overlap         atomic.Bool
}

func (s *blockedStream) send() error {
	s.sending.Store(true)
	close(s.entered)
	<-s.resume
	s.sending.Store(false)
	return nil
}
func (s *blockedStream) CloseSend() error {
	s.closes.Add(1)
	if s.sending.Load() {
		s.overlap.Store(true)
	}
	return nil
}

type blockedSingle struct {
	HunkConn
	*blockedStream
}

func (s blockedSingle) Send(*Hunk) error { return s.send() }

type blockedMulti struct {
	MultiHunkConn
	*blockedStream
}

func (s blockedMulti) Send(*MultiHunk) error { return s.send() }

func TestCloseDuringSend(t *testing.T) {
	for _, mode := range []string{"single", "multi"} {
		t.Run(mode, func(t *testing.T) {

			s := &blockedStream{entered: make(chan struct{}), resume: make(chan struct{})}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var write func() error
			var closer io.Closer
			if mode == "single" {
				h := NewHunkReadWriter(blockedSingle{nil, s}, cancel)
				closer = h
				write = func() error { _, err := h.Write([]byte("data")); return err }
			} else {
				h := NewMultiHunkReadWriter(blockedMulti{nil, s}, cancel)
				closer = h
				write = func() error { return h.WriteMultiBuffer(buf.MergeBytes(nil, []byte("data"))) }
			}
			finished := make(chan error, 1)
			go func() { finished <- write() }()
			<-s.entered
			closed := make(chan error, 1)
			go func() { closed <- closer.Close() }()
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
				t.Error("close must cancel before waiting for Send")
			}
			close(s.resume)
			if err := <-finished; err != nil {
				t.Fatal(err)
			}
			if err := <-closed; err != nil {
				t.Fatal(err)
			}
			if err := closer.Close(); err != nil {
				t.Fatal(err)
			}
			if s.overlap.Load() || s.closes.Load() != 1 {
				t.Fatalf("CloseSend overlap=%v calls=%d", s.overlap.Load(), s.closes.Load())
			}
			if err := write(); err != io.ErrClosedPipe {
				t.Fatalf("write after close: %v", err)
			}
		})
	}
}

type blockedServerSingle struct {
	HunkConn
	bs *blockedStream
}

func (s blockedServerSingle) Send(*Hunk) error { return s.bs.send() }

func TestDrainSendIsBoundedWhenSendStalls(t *testing.T) {
	s := &blockedStream{entered: make(chan struct{}), resume: make(chan struct{})}
	defer close(s.resume)
	_, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := NewHunkReadWriter(blockedServerSingle{bs: s}, cancel)
	go func() { _, _ = h.Write([]byte("data")) }()
	<-s.entered

	_ = h.Close()
	start := time.Now()
	h.drainSend() // Send stays stalled (flow control): must not deadlock the handler.
	if elapsed := time.Since(start); elapsed < maxSendDrain/2 || elapsed > 3*maxSendDrain {
		t.Fatalf("drainSend took %v, want ~%v", elapsed, maxSendDrain)
	}
}

func TestDrainSendReturnsImmediatelyWhenIdle(t *testing.T) {
	_, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := NewHunkReadWriter(blockedServerSingle{bs: &blockedStream{}}, cancel)
	_ = h.Close()
	start := time.Now()
	h.drainSend()
	if elapsed := time.Since(start); elapsed > 100*time.Millisecond {
		t.Fatalf("idle drainSend took %v", elapsed)
	}
}
