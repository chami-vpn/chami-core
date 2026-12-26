package grpc

import (
	"context"
	"errors"
	"testing"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
	"google.golang.org/grpc/connectivity"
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

	// A context canceled while waiting on d.mu must not populate d.clients.
	ctxWait, cancelWait := context.WithCancel(t.Context())
	d.mu.Lock()
	done := make(chan error, 1)
	go func() {
		_, err := d.getGrpcClient(ctxWait, dest)
		done <- err
	}()
	cancelWait()
	d.mu.Unlock()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled after lock contention, got %v", err)
	}
	if len(d.clients) != 0 {
		t.Fatal("canceled dial under lock contention cached a client")
	}

	// A newly created ClientConn must remain Idle until an RPC stream is opened.
	conn, err := d.getGrpcClient(t.Context(), dest)
	if err != nil || conn == nil {
		t.Fatalf("getGrpcClient failed: %v", err)
	}
	if state := conn.GetState(); state != connectivity.Idle {
		t.Fatalf("new ClientConn started eagerly in state %v, want Idle", state)
	}
}
