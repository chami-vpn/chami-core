package hysteria

import (
	"bytes"
	"encoding/base64"
	"testing"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet/tls"
)

func TestClientBuildsFreshTLSConfigPerDial(t *testing.T) {
	echV1 := []byte{0xfe, 0x0d, 0x00, 0x01}
	echV2 := []byte{0xfe, 0x0d, 0x00, 0x02}
	tlsSettings := &tls.Config{
		ServerName:    "example.com",
		EchConfigList: base64.StdEncoding.EncodeToString(echV1),
	}
	c := &client{
		dest:        net.UDPDestination(net.DomainAddress("example.com"), 443),
		tlsSettings: tlsSettings,
	}

	first := c.buildTLSConfig()
	if !bytes.Equal(first.EncryptedClientHelloConfigList, echV1) {
		t.Fatalf("first ECH = %x, want %x", first.EncryptedClientHelloConfigList, echV1)
	}

	// Simulate ECH key rotation / recovery between dials.
	tlsSettings.EchConfigList = base64.StdEncoding.EncodeToString(echV2)
	second := c.buildTLSConfig()
	if !bytes.Equal(second.EncryptedClientHelloConfigList, echV2) {
		t.Fatalf("second ECH = %x, want %x", second.EncryptedClientHelloConfigList, echV2)
	}
}
