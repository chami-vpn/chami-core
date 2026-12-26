package encoding

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// gRPC permits a concurrent receive, but Send and CloseSend must not overlap.
type streamState struct {
	sendMu    sync.Mutex
	closed    atomic.Bool
	closeOnce sync.Once
	closeErr  error
	cancel    context.CancelFunc
}

func (s *streamState) close(stream any) error {
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		// Cancel before waiting for a sender blocked by gRPC flow control.
		if s.cancel != nil {
			s.cancel()
		}
		if closer, ok := stream.(StreamCloser); ok {
			s.sendMu.Lock()
			s.closeErr = closer.CloseSend()
			s.sendMu.Unlock()
		}
	})
	return s.closeErr
}

// maxSendDrain bounds how long a server RPC handler waits for an in-flight Send.
// A Send stalled on HTTP/2 flow control only unblocks once the handler returns
// (which cancels the stream context), so an unbounded wait would deadlock.
const maxSendDrain = time.Second

// drainSend waits, for at most maxSendDrain, for any in-flight Send call to
// finish after Close has marked the stream closed. Called only by server RPC
// handlers right before returning.
func (s *streamState) drainSend() {
	if s.sendMu.TryLock() {
		s.sendMu.Unlock()
		return
	}
	drained := make(chan struct{})
	go func() {
		s.sendMu.Lock()
		s.sendMu.Unlock()
		close(drained)
	}()
	timer := time.NewTimer(maxSendDrain)
	defer timer.Stop()
	select {
	case <-drained:
	case <-timer.C:
	}
}
