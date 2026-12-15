package tcp

import (
	"context"
	"crypto/sha256"
	"io"
	stdnet "net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/tls"
)

func TestFailedTLSHandshakeClosesConnection(t *testing.T) {
	for _, fingerprint := range []string{"", "chrome"} {
		t.Run("fingerprint-"+fingerprint, func(t *testing.T) {
			listener, err := stdnet.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			closed := make(chan error, 1)
			go func() {
				conn, err := listener.Accept()
				if err == nil {
					defer conn.Close()
					conn.SetDeadline(time.Now().Add(2 * time.Second))
					_, err = conn.Write([]byte("invalid TLS record"))
					if err == nil {
						_, err = io.Copy(io.Discard, conn)
					}
				}
				closed <- err
			}()
			peer := listener.Addr().(*stdnet.TCPAddr)
			dest := net.TCPDestination(net.IPAddress(peer.IP), net.Port(peer.Port))
			_, err = Dial(context.Background(), dest, &internet.MemoryStreamConfig{
				ProtocolSettings: &Config{}, SecuritySettings: &tls.Config{ServerName: "localhost", Fingerprint: fingerprint},
			})
			if err == nil {
				t.Fatal("expected handshake failure")
			}
			if err := <-closed; err != nil {
				t.Fatalf("peer did not observe close: %v", err)
			}
		})
	}
}

func TestTLSDialTransfersDataAfterReconnect(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "relay-ok")
	}))
	defer server.Close()
	addr := server.Listener.Addr().(*stdnet.TCPAddr)
	dest := net.TCPDestination(net.IPAddress(addr.IP), net.Port(addr.Port))
	pin := sha256.Sum256(server.Certificate().Raw)
	settings := &internet.MemoryStreamConfig{ProtocolSettings: &Config{}, SecuritySettings: &tls.Config{
		ServerName: "example.com", PinnedPeerCertSha256: [][]byte{pin[:]},
	}}
	for range 2 {
		conn, err := Dial(context.Background(), dest, settings)
		if err != nil {
			t.Fatal(err)
		}
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		_, err = io.WriteString(conn, "GET / HTTP/1.0\r\nHost: example.com\r\n\r\n")
		if err != nil {
			conn.Close()
			t.Fatal(err)
		}
		data, err := io.ReadAll(conn)
		conn.Close()
		if err != nil || !strings.HasSuffix(string(data), "relay-ok") {
			t.Fatalf("unexpected TLS reply: %q, %v", data, err)
		}
	}
}
