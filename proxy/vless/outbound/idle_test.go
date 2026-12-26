package outbound

import (
	"context"
	"errors"
	stdnet "net"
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

type idleDialer struct {
	internet.Dialer
	attempts chan struct{}
	replies  chan stat.Connection
}

func (d *idleDialer) Dial(ctx context.Context, _ net.Destination) (stat.Connection, error) {
	d.attempts <- struct{}{}
	select {
	case c := <-d.replies:
		return c, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestPreconnectIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dest := net.TCPDestination(net.LocalHostIP, 443)
		h := &Handler{testpre: 1, server: protocol.NewServerSpec(dest, &protocol.MemoryUser{Account: &vless.MemoryAccount{Encryption: "none"}})}
		h.ctx, h.stop = context.WithCancel(t.Context())
		defer h.Close()
		d := &idleDialer{attempts: make(chan struct{}, 1), replies: make(chan stat.Connection)}
		h.parent = &proxyman.Handler{Transport: d}
		request := func() {
			ctx, cancel := context.WithCancel(session.ContextWithOutbounds(t.Context(), []*session.Outbound{{Target: dest}}))
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- h.Process(ctx, &buf.Link{}) }()
			select {
			case <-d.attempts:
			case <-time.After(time.Second):
				t.Fatal("no dial on demand")
			}
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		}
		request()
		local, peer := stdnet.Pipe()
		defer peer.Close()
		d.replies <- local
		synctest.Wait()
		time.Sleep(119 * time.Second)
		if err := peer.SetReadDeadline(time.Now()); err != nil {
			t.Fatal("closed too early", err)
		}
		time.Sleep(8 * time.Minute)
		synctest.Wait()
		if err := peer.SetReadDeadline(time.Now()); err == nil {
			t.Error("idle connection still open")
		}
		if len(d.attempts) != 0 {
			t.Fatal("redialed while idle")
		}
		request()
	})
}
