package splithttp

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
)

func packetClient(t *testing.T, server *httptest.Server) *DefaultDialerClient {
	t.Helper()
	addr := server.Listener.Addr().(*net.TCPAddr)
	c := (&dialer{ctx: context.Background()}).createHTTPClient(net.TCPDestination(net.IPAddress(addr.IP), net.Port(addr.Port)), &internet.MemoryStreamConfig{ProtocolSettings: &Config{}}, nil).(*DefaultDialerClient)
	t.Cleanup(func() { c.Close() })
	return c
}

func sendTestPacket(ctx context.Context, c *DefaultDialerClient, url string, i int) error {
	p := buf.New()
	p.Write([]byte("test"))
	return c.PostPacket(ctx, url, "session", fmt.Sprint(i), buf.MultiBuffer{p})
}

func TestHTTP1PacketResponse(t *testing.T) {
	peers := make(chan string, 4)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peers <- r.RemoteAddr
		b, err := io.ReadAll(r.Body)
		if err != nil || string(b) != "test" {
			t.Errorf("body %q, error %v", b, err)
		}
		if r.URL.Path == "/session/0" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		io.WriteString(w, "response")
	}))
	defer s.Close()
	c := packetClient(t, s)
	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := sendTestPacket(ctx, c, s.URL+"/", i)
		cancel()
		if i == 0 && (err == nil || !strings.Contains(err.Error(), "503")) {
			t.Fatalf("expected HTTP 503, got %v", err)
		}
		if i > 0 && err != nil {
			t.Fatalf("packet %d: %v", i, err)
		}
	}
	if len(peers) != 3 {
		t.Fatalf("received %d requests", len(peers))
	}
	<-peers
	if a, b := <-peers, <-peers; a != b {
		t.Errorf("successful uploads used different connections %s, %s", a, b)
	}
}

func TestHTTP1PacketCancelAndReconnect(t *testing.T) {
	arrived := make(chan struct{})
	release := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if r.URL.Path == "/session/0" {
			close(arrived)
			select {
			case <-r.Context().Done():
			case <-release:
			}
		}
	}))
	defer s.Close()
	defer close(release)
	c := packetClient(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- sendTestPacket(ctx, c, s.URL+"/", 0) }()
	select {
	case <-arrived:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not arrive")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Error("canceled upload reported success")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("upload did not stop")
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	if err := sendTestPacket(ctx2, c, s.URL+"/", 1); err != nil {
		t.Fatal(err)
	}
}

func TestHTTP1CloseDuringUpload(t *testing.T) {
	arrived, stopped, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			io.Copy(io.Discard, r.Body)
			close(arrived)
			select {
			case <-r.Context().Done():
				close(stopped)
			case <-release:
			}
			return
		}
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer s.Close()
	defer close(release)
	addr := s.Listener.Addr().(*net.TCPAddr)
	c, err := testDialer(t, &internet.MemoryStreamConfig{ProtocolSettings: &Config{Mode: "packet-up"}}).Dial(t.Context(), net.TCPDestination(net.IPAddress(addr.IP), net.Port(addr.Port)))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write([]byte("pending")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-arrived:
	case <-time.After(3 * time.Second):
		t.Fatal("upload never reached server")
	}
	c.Close()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("closing connection left upload open")
	}
}
