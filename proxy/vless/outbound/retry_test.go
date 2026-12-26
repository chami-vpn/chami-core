package outbound

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	proxyman "github.com/xtls/xray-core/app/proxyman/outbound"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/proxy/vless"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/stat"
)

type failingDialer struct {
	internet.Dialer
	calls atomic.Int32
}

func (d *failingDialer) Dial(context.Context, net.Destination) (stat.Connection, error) {
	d.calls.Add(1)
	return nil, errors.New("offline")
}

func TestCancelDialRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dest := net.TCPDestination(net.LocalHostIP, 443)
		h := &Handler{server: protocol.NewServerSpec(dest, &protocol.MemoryUser{Account: &vless.MemoryAccount{Encryption: "none"}})}
		ctx, cancel := context.WithCancel(session.ContextWithOutbounds(t.Context(), []*session.Outbound{{Target: dest}}))
		defer cancel()
		d := new(failingDialer)
		h.parent = &proxyman.Handler{Transport: d}
		result := make(chan error, 1)
		go func() { result <- h.Process(ctx, &buf.Link{}) }()
		synctest.Wait()
		if d.calls.Load() != 2 {
			t.Fatalf("expected two attempts before backoff, got %d", d.calls.Load())
		}
		start := time.Now()
		cancel()
		err := <-result
		if !errors.Is(err, context.Canceled) || d.calls.Load() != 2 || time.Since(start) != 0 {
			t.Fatalf("after cancellation: %d attempts, %s elapsed, %v", d.calls.Load(), time.Since(start), err)
		}
		if err := h.Process(ctx, &buf.Link{}); !errors.Is(err, context.Canceled) || d.calls.Load() != 2 {
			t.Fatalf("already canceled: %d attempts, %v", d.calls.Load(), err)
		}
	})
}
