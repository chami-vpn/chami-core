package splithttp

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/tls"
)

func TestXHTTPFailedTLSClosesSocket(t *testing.T) {
	for _, alpn := range []string{"http/1.1", "h2"} {
		t.Run(alpn, func(t *testing.T) {
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			closed := make(chan error, 1)
			go func() {
				c, err := l.Accept()
				if err == nil {
					defer c.Close()
					c.SetDeadline(time.Now().Add(2 * time.Second))
					if _, err = c.Write([]byte("HTTP/")); err == nil {
						_, err = io.Copy(io.Discard, c)
					}
				}
				closed <- err
			}()
			cache := newDialerCache().(*dialerCache)
			defer cache.Close()
			settings := &internet.MemoryStreamConfig{
				ProtocolSettings: &Config{},
				SecuritySettings: &tls.Config{ServerName: "localhost", Fingerprint: "chrome", NextProtocol: []string{alpn}},
			}
			client := cache.createHTTPClient(xnet.DestinationFromAddr(l.Addr()), settings)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if _, _, _, err := client.OpenStream(ctx, "https://localhost/", "", nil, false); err == nil || ctx.Err() != nil {
				t.Fatalf("expected TLS failure, got %v", err)
			}
			if err := <-closed; err != nil {
				t.Fatalf("peer did not observe close after TLS failure: %v", err)
			}
		})
	}
}
