package grpc

import (
	"context"
	"errors"
	"testing"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
)

func TestCanceledClientLookup(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	settings := &internet.MemoryStreamConfig{ProtocolSettings: &Config{}}
	d := testDialer(t, settings)
	dest := xnet.TCPDestination(xnet.LocalHostIP, 12345)
	if conn, err := d.getGrpcClient(ctx, dest); !errors.Is(err, context.Canceled) || conn != nil {
		t.Fatalf("canceled dial created a client: %v", err)
	}
}
