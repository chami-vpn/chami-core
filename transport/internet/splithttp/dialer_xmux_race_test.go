package splithttp

import (
	"context"
	"io"
	"sync/atomic"
	"testing"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
)

type stubXmuxDialerClient struct {
	closed atomic.Bool
}

func (c *stubXmuxDialerClient) IsClosed() bool { return c.closed.Load() }

func (c *stubXmuxDialerClient) Close() error {
	c.closed.Store(true)
	return nil
}

func (c *stubXmuxDialerClient) OpenStream(context.Context, string, string, io.Reader, bool) (io.ReadCloser, net.Addr, net.Addr, error) {
	return nil, nil, nil, nil
}

func (c *stubXmuxDialerClient) PostPacket(context.Context, string, string, string, buf.MultiBuffer) error {
	return nil
}

func TestDialerGetHTTPClientRetainsRunningBeforeRetire(t *testing.T) {
	cfg := &Config{
		Xmux: &XmuxConfig{
			CMaxReuseTimes: &RangeConfig{From: 1, To: 1},
		},
	}
	settings := &internet.MemoryStreamConfig{
		ProtocolName:     "splithttp",
		ProtocolSettings: cfg,
	}
	d := testDialer(t, settings)
	dest := net.TCPDestination(net.LocalHostIP, 443)
	key := dialerConf{dest, settings}
	d.xmux[key] = NewXmuxManager(cfg.Xmux, func() XmuxConn {
		return &stubXmuxDialerClient{}
	})

	for _, packet := range []bool{false, true} {
		get := func() *XmuxClient {
			t.Helper()
			_, client, err := d.getHTTPClient(t.Context(), dest, settings, packet)
			if err != nil {
				t.Fatal(err)
			}
			return client
		}
		first := get()
		release := (*XmuxClient).DoneRunning
		wantRunning, wantInflight := int32(1), int32(0)
		if packet {
			release = (*XmuxClient).doneInflight
			wantRunning, wantInflight = 0, 1
		}
		if first.Running.Load() != wantRunning || first.inflight.Load() != wantInflight {
			t.Fatalf("wrong reference counts for packet=%t", packet)
		}

		// Exhausting the reuse budget must not close a client still in use.
		next := get()
		if !first.NotUsed.Load() || first.XmuxConn.IsClosed() {
			t.Fatalf("client retired incorrectly for packet=%t", packet)
		}
		release(first)
		if !first.XmuxConn.IsClosed() || next.XmuxConn.IsClosed() {
			t.Fatalf("incorrect cleanup after release for packet=%t", packet)
		}
		release(next)
	}
}
