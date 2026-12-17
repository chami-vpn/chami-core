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
)

type pipeMask struct {
	internet.UDPMask
	conn net.PacketConn
}

func (m pipeMask) WrapPacketConnClient(_ context.Context, c net.PacketConn, _ *net.Destination, _ *internet.MaskDialer) (net.PacketConn, error) {
	if c != nil {
		c.Close()
	}
	return m.conn, nil
}
func TestCancelDialWithProxyPipe(t *testing.T) {
	c, ctx, _ := newRecoveryClient(t)
	// Model dialerProxy without changing the process-wide system dialer.
	// The pipe ignores read deadlines and stays silent during the handshake.
	up, writer := pipe.New()
	down, peer := pipe.New()
	defer up.Interrupt()
	defer peer.Close()
	connPipe := cnc.NewConnection(cnc.ConnectionInputMulti(writer), cnc.ConnectionOutputMultiUDP(down))
	c.finalMask = internet.NewFinalMask(nil, []internet.UDPMask{pipeMask{conn: &internet.FakePacketConn{Conn: connPipe}}}, nil)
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
	c.finalMask = internet.FinalMask{}
	conn, err := c.tcp(ctx)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}
