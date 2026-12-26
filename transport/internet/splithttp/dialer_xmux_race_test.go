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
	d := &dialer{
		ctx:      t.Context(),
		cancel:   func() {},
		settings: settings,
		xmux:     make(map[dialerConf]*XmuxManager),
	}
	dest := net.TCPDestination(net.LocalHostIP, 443)
	key := dialerConf{dest, settings}
	d.xmux[key] = NewXmuxManager(cfg.Xmux, func() XmuxConn {
		return &stubXmuxDialerClient{}
	})

	_, xc1, err := d.getHTTPClientOpt(t.Context(), dest, settings, true, false)
	if err != nil {
		t.Fatalf("first getHTTPClientOpt failed: %v", err)
	}
	if xc1.Running.Load() != 1 {
		t.Fatalf("xc1.Running = %d, want 1", xc1.Running.Load())
	}

	// Second call retires xc1 (leftUsage == 0); xc1 must stay open while Running == 1.
	_, xc2, err := d.getHTTPClientOpt(t.Context(), dest, settings, true, false)
	if err != nil {
		t.Fatalf("second getHTTPClientOpt failed: %v", err)
	}
	if !xc1.NotUsed.Load() {
		t.Fatal("expected xc1 to be marked NotUsed after second getHTTPClientOpt")
	}
	if xc1.XmuxConn.IsClosed() {
		t.Fatal("retired xc1 closed prematurely while caller still held Running")
	}

	xc1.DoneRunning()
	if !xc1.XmuxConn.IsClosed() {
		t.Fatal("expected retired xc1 to close once DoneRunning released last reference")
	}
	xc2.DoneRunning()
}
