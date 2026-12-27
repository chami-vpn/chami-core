package splithttp

import (
	"context"
	gotls "crypto/tls"
	"io"
	"strings"
	"testing"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/http2"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol/tls/cert"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/tls"
	"golang.org/x/net/http2/hpack"
)

// The settings of h2 and the headers have to be of the browser that the fingerprint of TLS is of.
func TestBrowserOfFingerprint(t *testing.T) {
	ct, hash := cert.MustGenerate(nil, cert.CommonName("localhost"))
	pair, err := gotls.X509KeyPair(ct.ToPEM())
	common.Must(err)
	for fingerprint, want := range map[string]struct {
		window uint32
		agent  string
	}{
		"":                 {6 << 20, "Chrome/"},
		"chrome":           {6 << 20, "Chrome/"},
		"firefox":          {128 << 10, "Firefox/"},
		"hellofirefox_148": {128 << 10, "Firefox/"},
		"safari":           {2 << 20, "Macintosh; "},
	} {
		t.Run("fingerprint="+fingerprint, func(t *testing.T) {
			ln, err := gotls.Listen("tcp", "127.0.0.1:0", &gotls.Config{Certificates: []gotls.Certificate{pair}, NextProtos: []string{"h2"}})
			common.Must(err)
			defer ln.Close()
			owner, err := NewDialer(t.Context(), nil)
			common.Must(err)
			d := owner.(*dialer)
			defer d.Close()
			client := d.createHTTPClient(net.DestinationFromAddr(ln.Addr()), &internet.MemoryStreamConfig{
				ProtocolSettings: &Config{}, SecurityType: "tls",
				SecuritySettings: &tls.Config{Fingerprint: fingerprint, PinnedPeerCertSha256: [][]byte{hash[:]}},
			}, nil)
			go client.OpenStream(context.Background(), "https://localhost/", "", nil, false)
			conn, err := ln.Accept()
			common.Must(err)
			defer conn.Close()
			if _, err := io.ReadFull(conn, make([]byte, len(http2.ClientPreface))); err != nil {
				t.Fatal(err)
			}
			fr := http2.NewFramer(nil, conn)
			fr.ReadMetaHeaders = hpack.NewDecoder(4096, nil)
			sawSettings := false
			for {
				f, err := fr.ReadFrame()
				if err != nil {
					t.Fatal(err)
				}
				switch f := f.(type) {
				case *http2.SettingsFrame:
					sawSettings = true
					if v, _ := f.Value(http2.SettingInitialWindowSize); v != want.window {
						t.Errorf("INITIAL_WINDOW_SIZE %d, want %d", v, want.window)
					}
				case *http2.MetaHeadersFrame:
					if !sawSettings {
						t.Error("missing HTTP/2 settings")
					}
					found := false
					for _, h := range f.RegularFields() {
						found = found || h.Name == "user-agent"
						if h.Name == "user-agent" && !strings.Contains(h.Value, want.agent) {
							t.Errorf("user-agent %q, want %s", h.Value, want.agent)
						}
					}
					if !found {
						t.Error("missing User-Agent")
					}
					return
				}
			}
		})
	}
}

func TestBrowserUserAgentIsolation(t *testing.T) {
	shared := &Config{Headers: map[string]string{"X-Test": "keep"}}
	firefox := shared.withUserAgent("firefox")
	safari := shared.withUserAgent("safari")
	for _, tt := range []struct {
		cfg  *Config
		want string
	}{{firefox, "Firefox/"}, {safari, "Macintosh; "}, {shared, "Chrome/"}} {
		h := tt.cfg.GetRequestHeader()
		if h.Get("X-Test") != "keep" || !strings.Contains(h.Get("User-Agent"), tt.want) {
			t.Fatalf("unexpected headers for %s: %v", tt.want, h)
		}
	}
	custom := &Config{Headers: map[string]string{"user-AGENT": "Custom/1.0"}}
	if got := custom.withUserAgent("firefox").GetRequestHeader().Values("User-Agent"); len(got) != 1 || got[0] != "Custom/1.0" {
		t.Fatalf("explicit header replaced or duplicated: %v", got)
	}
}
