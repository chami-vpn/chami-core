package freedom

import (
	"net"
	"net/netip"
	"os"
	"sync"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
)

// Only an ordinary unconnected UDP socket can receive replies from another
// peer on the same route. Each dispatch keeps its own closeable descriptor.
type udpMappingKey struct {
	tun, rule *byte
	source    xnet.Destination
	family    xnet.AddressFamily
	local     netip.Addr
}
type udpMapping struct {
	file  *os.File
	users int
}
type udpMappings struct {
	mu      sync.Mutex
	entries map[udpMappingKey]*udpMapping
}

func (m *udpMappings) join(packet *xnet.PacketConnWrapper, in *session.Inbound, out *session.Outbound) func() {
	socket, ok := packet.PacketConn.(*net.UDPConn)
	if !ok || socket.RemoteAddr() != nil {
		return nil
	}
	local := socket.LocalAddr().(*net.UDPAddr).AddrPort().Addr()
	key := udpMappingKey{in.TUNScope, out.FixedUDPRoute, in.Source, out.Target.Address.Family(), local}
	m.mu.Lock()
	defer m.mu.Unlock()
	entry := m.entries[key]
	if entry == nil {
		file, err := socket.File()
		if err != nil {
			return nil
		}
		entry = &udpMapping{file: file}
		if m.entries == nil {
			m.entries = make(map[udpMappingKey]*udpMapping)
		}
		m.entries[key] = entry
	} else {
		peer, err := net.FilePacketConn(entry.file)
		if err != nil {
			return nil
		}
		packet.PacketConn = peer
		socket.Close()
	}
	entry.users++
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		entry.users--
		if entry.users == 0 {
			delete(m.entries, key)
			entry.file.Close()
		}
	}
}
