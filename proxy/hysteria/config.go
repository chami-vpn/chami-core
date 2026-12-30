package hysteria

import (
	"strings"

	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/net"
)

// ValidateServerAddress checks the endpoint before it reaches the transport.
// Go callers may supply a protobuf directly, bypassing the JSON builder.
func (c *ClientConfig) ValidateServerAddress() error {
	if c.GetServer() == nil {
		return errors.New("no target server found")
	}
	addr := c.Server.Address
	if strings.TrimSpace(addr.GetDomain()) != "" {
		return nil
	}
	switch len(addr.GetIp()) {
	case net.IPv4len, net.IPv6len:
		return nil
	default:
		return errors.New("Hysteria server address is missing or invalid")
	}
}
