package grpc

import (
	"errors"
	"io"
	"testing"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
	"google.golang.org/grpc/connectivity"
)

func TestClientPoolLifetime(t *testing.T) {
	ctx := t.Context()
	dest := xnet.TCPDestination(xnet.LocalHostIP, 12345)
	a := &internet.MemoryStreamConfig{ProtocolSettings: &Config{}}
	b := &internet.MemoryStreamConfig{ProtocolSettings: &Config{}}
	defer a.Close()
	defer b.Close()
	first, err := getGrpcClient(ctx, dest, a)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := getGrpcClient(ctx, dest, a)
	if err != nil || shared != first {
		t.Fatalf("client not reused: %v", err)
	}
	other, err := getGrpcClient(ctx, dest, b)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if first.GetState() != connectivity.Shutdown || other.GetState() == connectivity.Shutdown {
		t.Fatalf("closed outbound %s, independent outbound %s", first.GetState(), other.GetState())
	}
	if _, err := getGrpcClient(ctx, dest, a); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("dial after shutdown: %v", err)
	}
}
