package encoding

import (
	"context"
	"sync"
	"sync/atomic"
)

// gRPC permits a concurrent receive, but Send and CloseSend must not overlap.
type streamState struct {
	sendMu sync.Mutex
	closed atomic.Bool
	cancel context.CancelFunc
}

func (s *streamState) close(stream any) error {
	if s.closed.Swap(true) {
		return nil
	}
	// Cancel before waiting for a sender blocked by gRPC flow control.
	if s.cancel != nil {
		s.cancel()
	}
	if closer, ok := stream.(StreamCloser); ok {
		s.sendMu.Lock()
		defer s.sendMu.Unlock()
		return closer.CloseSend()
	}
	return nil
}
