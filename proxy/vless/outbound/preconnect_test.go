package outbound

import (
	"context"
	"errors"
	"testing"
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

type preconnectDialer struct {
	internet.Dialer
	attempts chan time.Time
}

func (d *preconnectDialer) Dial(ctx context.Context, _ net.Destination) (stat.Connection, error) {
	select {
	case d.attempts <- time.Now():
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return nil, errors.New("offline")
}

func TestPreconnectRetry(t *testing.T) {
	dest := net.TCPDestination(net.LocalHostIP, 443)
	h := &Handler{testpre: 1, server: protocol.NewServerSpec(dest, &protocol.MemoryUser{Account: &vless.MemoryAccount{Encryption: "none"}})}
	h.ctx, h.stop = context.WithCancel(t.Context())
	defer h.stop()
	ctx := session.ContextWithOutbounds(t.Context(), []*session.Outbound{{Target: dest}})
	d := &preconnectDialer{attempts: make(chan time.Time)}
	h.parent = &proxyman.Handler{Transport: d}
	result := make(chan error, 1)
	go func() { result <- h.Process(ctx, &buf.Link{}) }()
	next := func() time.Time {
		t.Helper()
		select {
		case at := <-d.attempts:
			return at
		case <-time.After(3 * time.Second):
			t.Fatal("missing preconnect attempt")
			return time.Time{}
		}
	}
	first := next()
	if delay := next().Sub(first); delay < 200*time.Millisecond {
		t.Errorf("retry interval: %s", delay)
	}
	h.Close()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown did not release waiting request")
	}
}

func TestPreconnectOfflineFailsAndParks(t *testing.T) {
	dest := net.TCPDestination(net.LocalHostIP, 443)

	// Verify nil h.ctx does not panic when testpre > 0 and caller ctx is already canceled.
	nilCtxHandler := &Handler{testpre: 1, server: protocol.NewServerSpec(dest, &protocol.MemoryUser{Account: &vless.MemoryAccount{Encryption: "none"}})}
	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := nilCtxHandler.Process(session.ContextWithOutbounds(canceledCtx, []*session.Outbound{{Target: dest}}), &buf.Link{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("nil h.ctx canceled request err = %v, want context.Canceled", err)
	}

	h := &Handler{testpre: 1, server: protocol.NewServerSpec(dest, &protocol.MemoryUser{Account: &vless.MemoryAccount{Encryption: "none"}})}
	h.ctx, h.stop = context.WithCancel(t.Context())
	defer h.Close()
	ctx := session.ContextWithOutbounds(t.Context(), []*session.Outbound{{Target: dest}})
	d := &preconnectDialer{attempts: make(chan time.Time, 16)}
	h.parent = &proxyman.Handler{Transport: d}

	result := make(chan error, 1)
	go func() { result <- h.Process(ctx, &buf.Link{}) }()

	select {
	case err := <-result:
		if err == nil {
			t.Fatal("expected offline error")
		}
	case <-time.After(8 * time.Second):
		t.Fatal("offline preconnect request hung indefinitely instead of failing after 5 attempts")
	}

	drained := 0
drainLoop:
	for {
		select {
		case <-d.attempts:
			drained++
		default:
			break drainLoop
		}
	}
	if drained != 5 {
		t.Fatalf("expected 5 offline attempts before parking, got %d", drained)
	}

	// Worker must stay parked without spinning after failing the caller.
	select {
	case <-d.attempts:
		t.Fatal("worker resumed dialing while parked offline")
	case <-time.After(400 * time.Millisecond):
	}

	// A subsequent request must wake the parked worker again.
	ctx2, cancel2 := context.WithCancel(ctx)
	defer cancel2()
	done2 := make(chan error, 1)
	go func() { done2 <- h.Process(ctx2, &buf.Link{}) }()
	select {
	case <-d.attempts:
	case <-time.After(2 * time.Second):
		t.Fatal("new request did not wake parked preconnect worker")
	}
	cancel2()
	<-done2
}
