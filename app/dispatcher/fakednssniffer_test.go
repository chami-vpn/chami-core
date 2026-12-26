package dispatcher

import (
	"context"
	"testing"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
)

type stubFakeDNS struct {
	domain string
}

func (s *stubFakeDNS) GetFakeIPForDomain(domain string) []net.Address { return nil }
func (s *stubFakeDNS) GetDomainFromFakeDNS(ip net.Address) string     { return s.domain }
func (s *stubFakeDNS) IsIPInIPPool(ip net.Address) bool               { return true }
func (s *stubFakeDNS) GetFakeIPForDomain3(domain string, ipv4, ipv6 bool) []net.Address {
	return nil
}

func TestSnifferPreservesProtocolOnFakeDNSHitAndFallbackOverride(t *testing.T) {
	// 1. On a FakeDNS hit, content sniffing must still identify the real protocol ("http1")
	// so protocol-based routing rules (tls/http/bittorrent/quic) keep working.
	fdnsHit := &stubFakeDNS{domain: "fake.example.com"}
	sniffer := NewSniffer(fdnsHit)
	dest := net.TCPDestination(net.ParseAddress("198.18.0.1"), 80)
	ctx := session.ContextWithOutbounds(context.Background(), []*session.Outbound{{Target: dest}})

	meta, err := sniffer.SniffMetadata(ctx)
	if err != nil || meta.Protocol() != "fakedns" || meta.Domain() != "fake.example.com" {
		t.Fatalf("SniffMetadata = (%v, %v), want fakedns/fake.example.com", meta, err)
	}
	req := []byte("GET / HTTP/1.1\r\nHost: real.example.com\r\n\r\n")
	res, err := sniffer.Sniff(ctx, req, net.Network_TCP)
	if err != nil {
		t.Fatalf("Sniff failed: %v", err)
	}
	if res.Protocol() != "http1" || res.Domain() != "real.example.com" {
		t.Fatalf("Sniff = (%q, %q), want (http1, real.example.com)", res.Protocol(), res.Domain())
	}

	// 2. On a FakeDNS miss inside the FakeIP pool, shouldOverride must honor
	// "fakedns", "fakedns+others", and "http".
	d := &DefaultDispatcher{fdns: &stubFakeDNS{domain: ""}}
	for _, overrides := range [][]string{{"fakedns"}, {"fakedns+others"}, {"http"}} {
		if !d.shouldOverride(ctx, res, session.SniffingRequest{OverrideDestinationForProtocol: overrides}, dest) {
			t.Fatalf("shouldOverride returned false for overrides=%v on FakeIP miss", overrides)
		}
	}
}
