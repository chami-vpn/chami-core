package splithttp

import (
	"context"
	"crypto/sha256"
	"io"
	stdnet "net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/tls"
)

func TestHTTP2ShutdownWithPendingResponse(t *testing.T) {
	canceled := make(chan struct{}, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		canceled <- struct{}{}
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	addr := server.Listener.Addr().(*net.TCPAddr)
	pin := sha256.Sum256(server.Certificate().Raw)
	settings := &internet.MemoryStreamConfig{ProtocolSettings: &Config{}, SecuritySettings: &tls.Config{NextProtocol: []string{"h2"}, PinnedPeerCertSha256: [][]byte{pin[:]}}}
	cache := testDialer(t, settings)
	defer cache.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, xmux, err := cache.getHTTPClient(ctx, net.TCPDestination(net.IPAddress(addr.IP), net.Port(addr.Port)), settings, false)
	if err != nil {
		t.Fatal(err)
	}
	defer xmux.DoneRunning()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.(*DefaultDialerClient).client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.ProtoMajor != 2 || resp.TLS == nil {
		t.Fatal("expected HTTP/2 with TLS state")
	}
	if err := cache.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("outbound closed but server still has an active stream")
	}
}

func TestHTTP2LateDialAndConcurrentClose(t *testing.T) {
	var pool h2Connections
	a, b := stdnet.Pipe()
	defer b.Close()
	c, err := pool.track(a)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- c.Close() }()
	pool.closeAll()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	late, peer := stdnet.Pipe()
	defer peer.Close()
	if _, err := pool.track(late); err != io.ErrClosedPipe {
		t.Fatalf("late dial: %v", err)
	}
	peer.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := peer.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("late socket remains open: %v", err)
	}
}

func TestHTTP2SocketLifetime(t *testing.T) {
	var pool h2Connections
	a, b := stdnet.Pipe()
	defer b.Close()
	first, err := pool.track(a)
	if err != nil {
		t.Fatal(err)
	}
	x, y := stdnet.Pipe()
	defer y.Close()
	second, err := pool.track(x)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.closeAll()
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if len(pool.live) != 1 {
		t.Fatalf("tracked %d sockets after closing one of two", len(pool.live))
	}
	if err := second.SetDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("other connection unexpectedly closed: %v", err)
	}
}
