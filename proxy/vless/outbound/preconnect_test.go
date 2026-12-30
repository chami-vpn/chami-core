package outbound

import (
	"context"
	"errors"
	stdnet "net"
	"sync"
	"testing"
	"time"

	"github.com/xtls/xray-core/app/policy"
	proxyman "github.com/xtls/xray-core/app/proxyman/outbound"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/common/uuid"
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
	h := &Handler{
		testpre:       1,
		policyManager: &policy.Instance{},
		server:        protocol.NewServerSpec(dest, &protocol.MemoryUser{Account: &vless.MemoryAccount{Encryption: "none"}}),
	}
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

	h := &Handler{
		testpre:       1,
		policyManager: &policy.Instance{},
		server:        protocol.NewServerSpec(dest, &protocol.MemoryUser{Account: &vless.MemoryAccount{Encryption: "none"}}),
	}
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

func TestPreconnectOfflineStressNoLostWakeup(t *testing.T) {
	dest := net.TCPDestination(net.LocalHostIP, 443)
	h := &Handler{
		testpre:       1,
		policyManager: &policy.Instance{},
		server:        protocol.NewServerSpec(dest, &protocol.MemoryUser{Account: &vless.MemoryAccount{Encryption: "none"}}),
	}
	h.ctx, h.stop = context.WithCancel(t.Context())
	defer h.Close()

	d := &preconnectDialer{attempts: make(chan time.Time, 64)}
	h.parent = &proxyman.Handler{Transport: d}

	const callers = 8
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i > 0 {
				time.Sleep(time.Duration(i*40) * time.Millisecond)
			}
			ctx := session.ContextWithOutbounds(t.Context(), []*session.Outbound{{Target: dest}})
			errs <- h.Process(ctx, &buf.Link{})
		}(i)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("concurrent offline preconnect callers hung (lost wakeup)")
	}
	close(errs)
	for err := range errs {
		if err == nil {
			t.Fatal("expected offline error for all callers")
		}
	}
}

type pipeDialer struct {
	internet.Dialer
}

func (pipeDialer) Dial(_ context.Context, _ net.Destination) (stat.Connection, error) {
	c1, c2 := stdnet.Pipe()
	go func() {
		buf := make([]byte, 256)
		for {
			if _, err := c2.Read(buf); err != nil {
				_ = c2.Close()
				return
			}
		}
	}()
	return c1, nil
}

func TestPreconnectWaitersReleasedAfterAcquire(t *testing.T) {
	dest := net.TCPDestination(net.LocalHostIP, 443)
	id := uuid.New()
	h := &Handler{
		testpre:       1,
		policyManager: &policy.Instance{},
		server:        protocol.NewServerSpec(dest, &protocol.MemoryUser{Account: &vless.MemoryAccount{ID: protocol.NewID(id), Encryption: "none"}}),
	}
	h.ctx, h.stop = context.WithCancel(t.Context())
	defer h.Close()
	h.parent = &proxyman.Handler{Transport: pipeDialer{}}

	ctx, cancel := context.WithCancel(session.ContextWithOutbounds(t.Context(), []*session.Outbound{{Target: dest}}))
	defer cancel()

	// Run Process with a link whose reader blocks while the proxied connection stays open.
	blockCh := make(chan struct{})
	reader := &blockingLinkReader{unblock: blockCh}
	done := make(chan error, 1)
	go func() {
		done <- h.Process(ctx, &buf.Link{Reader: reader, Writer: buf.Discard})
	}()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		h.preMu.Lock()
		waiters := h.preWaiters
		gen := h.preDemandGen
		h.preMu.Unlock()
		if gen > 0 && waiters == 0 {
			close(blockCh)
			cancel()
			<-done
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	close(blockCh)
	cancel()
	<-done
	t.Fatal("preWaiters stayed > 0 while acquired proxied connection remained open")
}

type blockingLinkReader struct {
	unblock chan struct{}
}

func (b *blockingLinkReader) ReadMultiBuffer() (buf.MultiBuffer, error) {
	<-b.unblock
	return nil, context.Canceled
}
