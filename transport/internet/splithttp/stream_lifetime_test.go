package splithttp

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/tls"
)

func TestDownloadLifetime(t *testing.T) {
	arrived := make(chan struct{})
	stopped := make(chan struct{})
	release := make(chan struct{})
	var requests atomic.Int32
	reply := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			close(arrived)
			select {
			case <-r.Context().Done():
				close(stopped)
			case <-release:
			}
			return
		}
		select {
		case <-reply:
			io.WriteString(w, "reconnected")
		case <-release:
		}
	}))
	defer s.Close()
	defer close(release)
	addr := s.Listener.Addr().(*net.TCPAddr)
	dest := net.TCPDestination(net.IPAddress(addr.IP), net.Port(addr.Port))
	settings := &internet.MemoryStreamConfig{ProtocolSettings: &Config{Mode: "packet-up"}}
	defer settings.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c, err := Dial(ctx, dest, settings)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	select {
	case <-arrived:
	case <-time.After(3 * time.Second):
		t.Fatal("request never arrived")
	}
	cancel()
	c.Close()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("server still waiting after Close")
	}
	ctx, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	c2, err := Dial(ctx, dest, settings)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	cancel2()
	close(reply)
	b, err := io.ReadAll(c2)
	if err != nil || string(b) != "reconnected" {
		t.Fatalf("read %q: %v", b, err)
	}
}

func TestCancelBeforeGotConn(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	addr := server.Listener.Addr().(*net.TCPAddr)
	dest := net.TCPDestination(net.IPAddress(addr.IP), net.Port(addr.Port))
	settings := &internet.MemoryStreamConfig{ProtocolSettings: &Config{Mode: "packet-up"}}
	defer settings.Close()
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GetConn: func(string) {
		close(entered)
		<-release
	}})
	result := make(chan error, 1)
	go func() {
		c, err := Dial(ctx, dest, settings)
		if c != nil {
			c.Close()
		}
		result <- err
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("dial did not start")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("dial error:", err)
		}
	case <-time.After(time.Second):
		t.Fatal("dial ignored cancellation")
	}
}

func TestStreamUpCloseBothRequests(t *testing.T) {
	arrived := make(chan string, 2)
	stopped := make(chan string, 2)
	release := make(chan struct{})
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived <- r.Method
		select {
		case <-r.Context().Done():
			stopped <- r.Method
		case <-release:
		}
	}))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	defer close(release)
	addr := s.Listener.Addr().(*net.TCPAddr)
	hash := sha256.Sum256(s.Certificate().Raw)
	settings := &internet.MemoryStreamConfig{
		ProtocolSettings: &Config{Mode: "stream-up"},
		SecurityType:     "tls",
		SecuritySettings: &tls.Config{
			PinnedPeerCertSha256: [][]byte{hash[:]},
			NextProtocol:         []string{"h2"},
		},
	}
	defer settings.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := Dial(ctx, net.TCPDestination(net.IPAddress(addr.IP), net.Port(addr.Port)), settings)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	waitBoth := func(ch <-chan string) {
		t.Helper()
		seen := map[string]bool{}
		for len(seen) < 2 {
			select {
			case method := <-ch:
				seen[method] = true
			case <-time.After(3 * time.Second):
				t.Fatalf("observed requests: %v", seen)
			}
		}
	}
	waitBoth(arrived)
	c.Close()
	waitBoth(stopped)
}
