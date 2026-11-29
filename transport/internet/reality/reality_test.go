package reality

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	xnet "github.com/xtls/xray-core/common/net"
)

func TestUClientClosesFailedConnection(t *testing.T) {
	publicKey := [32]byte{9}
	for _, tc := range []struct {
		name   string
		config *Config
	}{
		{"setup", &Config{Fingerprint: "unknown-test-fingerprint"}},
		{"handshake deadline", &Config{PublicKey: publicKey[:]}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, peer := net.Pipe()
			defer client.Close()
			defer peer.Close()
			if err := client.SetDeadline(time.Now()); err != nil {
				t.Fatal(err)
			}
			dest := xnet.TCPDestination(xnet.DomainAddress("example.invalid"), 443)
			conn, err := UClient(client, tc.config, context.Background(), dest)
			if err == nil || conn != nil {
				t.Fatal("expected a failed client connection")
			}
			peer.SetReadDeadline(time.Now().Add(time.Second))
			if _, err := peer.Read(make([]byte, 1)); err != io.EOF {
				t.Fatalf("peer read after failed dial: got %v, want EOF", err)
			}
		})
	}
}
