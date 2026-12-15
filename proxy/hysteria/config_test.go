package hysteria

import (
	"testing"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
)

func TestHysteriaClientRejectsInvalidEndpoint(t *testing.T) {
	for name, addr := range map[string]*net.IPOrDomain{
		"missing":      nil,
		"unset":        {},
		"empty domain": net.NewIPOrDomain(net.DomainAddress("")),
		"blank domain": net.NewIPOrDomain(net.DomainAddress("   ")),
		"invalid IP":   {Address: &net.IPOrDomain_Ip{Ip: []byte{127}}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := &ClientConfig{Server: &protocol.ServerEndpoint{Address: addr, Port: 443}}
			if client, err := NewClient(t.Context(), cfg); err == nil || client != nil {
				t.Fatalf("expected endpoint error, got %v, %v", client, err)
			}
		})
	}
}
