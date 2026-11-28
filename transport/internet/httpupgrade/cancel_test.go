package httpupgrade_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/httpupgrade"
	"github.com/xtls/xray-core/transport/internet/tls"
)

func TestCancelUpgradeAndReconnect(t *testing.T) {
	t.Run("plain", func(t *testing.T) { checkCancelAndReconnect(t, false) })
	t.Run("TLS", func(t *testing.T) { checkCancelAndReconnect(t, true) })
}

func checkCancelAndReconnect(t *testing.T, secure bool) {
	requestReceived := make(chan struct{})
	peerRead := make(chan error, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		if r.URL.Path == "/stall" {
			close(requestReceived)
			_, err := rw.ReadByte()
			peerRead <- err
			return
		}
		fmt.Fprint(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		if err := rw.Flush(); err != nil {
			t.Error(err)
			return
		}
		b, err := rw.ReadByte()
		if err == nil {
			_, err = conn.Write([]byte{b})
		}
		if err != nil {
			t.Error(err)
		}
	}))
	var security *tls.Config
	if secure {
		server.StartTLS()
		pin := sha256.Sum256(server.Certificate().Raw)
		security = &tls.Config{PinnedPeerCertSha256: [][]byte{pin[:]}}
	} else {
		server.Start()
	}
	defer server.Close()
	port := server.Listener.Addr().(*net.TCPAddr).Port
	dest := net.TCPDestination(net.LocalHostIP, net.Port(port))
	dial := func(ctx context.Context, path string, earlyData uint32) (net.Conn, error) {
		settings := &internet.MemoryStreamConfig{
			ProtocolSettings: &httpupgrade.Config{Path: path, Ed: earlyData},
		}
		if secure {
			settings.SecurityType, settings.SecuritySettings = "tls", security
		}
		return httpupgrade.Dial(ctx, dest, settings)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		c, err := dial(ctx, "/stall", 0)
		if c != nil {
			c.Close()
		}
		result <- err
	}()
	select {
	case <-requestReceived:
	case <-time.After(3 * time.Second):
		t.Fatal("server did not receive the upgrade request")
	}
	start := time.Now()
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("dial returned %v after cancellation", err)
		}
		t.Logf("dial returned %s after cancellation", time.Since(start))
	case <-time.After(250 * time.Millisecond):
		t.Fatal("dial still waiting for the upgrade response after cancellation")
	}
	select {
	case err := <-peerRead:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("expected connection to close, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled connection remained open")
	}

	for _, earlyData := range []uint32{0, 1024} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		conn, err := dial(ctx, "/echo", earlyData)
		cancel() // A completed dial hands the connection to the caller.
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(time.Second))
		if _, err := conn.Write([]byte("X")); err != nil {
			t.Fatal(err)
		}
		var reply [1]byte
		if _, err := io.ReadFull(conn, reply[:]); err != nil || reply[0] != 'X' {
			t.Fatalf("early data %d: echo %q, error %v", earlyData, reply, err)
		}
	}
}
