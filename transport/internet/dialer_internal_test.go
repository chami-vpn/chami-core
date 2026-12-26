package internet

import (
	"testing"

	"github.com/xtls/xray-core/common/net"
)

func TestCheckAddressPortStrategyMalformedSRV(t *testing.T) {
	badDomains := []string{".a.b", "a..b", "onlyone", "..", "_svc..example.com", "._tcp.example.com", "foo.bar.example.com", "_svc.tcp.example.com"}
	for _, domain := range badDomains {
		dest := net.TCPDestination(net.DomainAddress(domain), 443)
		_, err := checkAddressPortStrategy(t.Context(), dest, &SocketConfig{
			AddressPortStrategy: AddressPortStrategy_SrvPortAndAddress,
		})
		if err == nil {
			t.Fatalf("expected malformed SRV domain %q to return error", domain)
		}
	}
}

func TestDefaultSystemDialerUDPPrefersIPv4ForLocalhost(t *testing.T) {
	d := &DefaultSystemDialer{}
	conn, err := d.Dial(t.Context(), nil, net.UDPDestination(net.DomainAddress("localhost"), 5353), nil)
	if err != nil {
		t.Fatalf("UDP dial to localhost failed: %v", err)
	}
	defer conn.Close()
	raddr, ok := conn.RemoteAddr().(*net.UDPAddr)
	if !ok || raddr.IP.To4() == nil {
		t.Fatalf("expected IPv4 remote addr for localhost, got %v", conn.RemoteAddr())
	}

	conn4, err := d.Dial(t.Context(), net.LocalHostIP, net.UDPDestination(net.DomainAddress("localhost"), 5353), nil)
	if err != nil {
		t.Fatalf("UDP dial with IPv4 src to localhost failed: %v", err)
	}
	defer conn4.Close()
	raddr4, ok := conn4.RemoteAddr().(*net.UDPAddr)
	if !ok || raddr4.IP.To4() == nil {
		t.Fatalf("expected IPv4 remote addr matching IPv4 src, got %v", conn4.RemoteAddr())
	}
}
