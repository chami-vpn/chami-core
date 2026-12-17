package grpc

import (
	"testing"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
	"google.golang.org/grpc/connectivity"
)

func TestClientPoolLifetime(t *testing.T) {
	ctx := t.Context()
	dest := xnet.TCPDestination(xnet.LocalHostIP, 12345)
	a := testDialer(t, &internet.MemoryStreamConfig{ProtocolSettings: &Config{}})
	b := testDialer(t, &internet.MemoryStreamConfig{ProtocolSettings: &Config{}})
	defer a.Close()
	defer b.Close()
	first, err := a.getGrpcClient(ctx, dest)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := a.getGrpcClient(ctx, dest)
	if err != nil || shared != first {
		t.Fatalf("client not reused: %v", err)
	}
	other, err := b.getGrpcClient(ctx, dest)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if first.GetState() != connectivity.Shutdown || other.GetState() == connectivity.Shutdown {
		t.Fatalf("closed outbound %s, independent outbound %s", first.GetState(), other.GetState())
	}
	if _, err := a.getGrpcClient(ctx, dest); err == nil {
		t.Fatalf("dial after shutdown: %v", err)
	}
}

func testDialer(t *testing.T, settings *internet.MemoryStreamConfig) *dialer {
	t.Helper()
	v, err := NewDialer(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	d := v.(*dialer)
	t.Cleanup(func() { d.Close() })
	return d
}
