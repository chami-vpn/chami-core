package encoding

import (
	"context"
	"sync"
	"sync/atomic"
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
