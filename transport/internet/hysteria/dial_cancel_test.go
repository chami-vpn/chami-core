package hysteria

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/net/cnc"
	"github.com/xtls/xray-core/common/pipe"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/finalmask"
)

func TestCancelDialWithProxyPipe(t *testing.T) {
	c, ctx, _ := newRecoveryClient(t)
	// Model dialerProxy without changing the process-wide system dialer.
	// The pipe ignores read deadlines and stays silent during the handshake.
	up, writer := pipe.New()
	down, peer := pipe.New()
	defer up.Interrupt()
	defer peer.Close()
	c.finalMask = finalmask.NewFinalMask(nil, nil, nil, nil, func(context.Context, net.Destination) (net.PacketConn, net.Addr, error) {
		conn := cnc.NewConnection(cnc.ConnectionInputMulti(writer), cnc.ConnectionOutputMultiUDP(down))
		return &internet.FakePacketConn{Conn: conn}, &net.UDPAddr{IP: net.LocalHostIP.IP(), Port: 443}, nil
	}, nil)
	canceled, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := c.tcp(canceled); done <- err }()
	packet, err := up.ReadMultiBufferTimeout(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	buf.ReleaseMulti(packet)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("dial cancellation waited for the proxy to close")
	}
	c.finalMask = nil
	conn, err := c.tcp(ctx)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}
