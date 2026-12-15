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
	defer settings.Close()
	dest := xnet.TCPDestination(xnet.LocalHostIP, 12345)
	if conn, err := getGrpcClient(ctx, dest, settings); !errors.Is(err, context.Canceled) || conn != nil {
		t.Fatalf("canceled dial created a client: %v", err)
	}
}
