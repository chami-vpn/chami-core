package freedom

import (
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xtls/xray-core/common/buf"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/transport/internet"
)

const sharedUDPInboxSize = 64

// Only an ordinary unconnected UDP socket can receive replies from another
// peer on the same route. One reader goroutine demultiplexes replies to each
// flow without duplicating the OS descriptor or flipping O_NONBLOCK.
type udpMappingKey struct {
	tun, rule *byte
	source    xnet.Destination
	family    xnet.AddressFamily
	local     netip.Addr
	ifaceGen  uint64
}

type udpDatagram struct {
	buf  *buf.Buffer
	from *net.UDPAddr
}

type udpMapping struct {
	pool      *udpMappings
	key       udpMappingKey
	family    xnet.AddressFamily
	socket    *net.UDPConn
	localAddr *net.UDPAddr
	closedCh  chan struct{}
	readErr   error

	mu       sync.Mutex
	flows    []*sharedUDPFlow
	byTarget map[netip.AddrPort]*sharedUDPFlow
	fallback *sharedUDPFlow
	users    int
}

type udpMappings struct {
	mu      sync.Mutex
	entries map[udpMappingKey]*udpMapping
}

type sharedUDPFlow struct {
	pool     *udpMappings
	key      udpMappingKey
	entry    *udpMapping
	target   netip.AddrPort
	inbox    chan udpDatagram
	done     chan struct{}
	wake     chan struct{}
	deadline atomic.Pointer[time.Time]
	closed   atomic.Bool
	once     sync.Once
}

func (m *udpMappings) join(packet *xnet.PacketConnWrapper, in *session.Inbound, out *session.Outbound, preDialIfaceGen uint64) func() {
	// Skip sharing if the outbound interface changed while this socket was being dialed.
	if internet.DialerInterfaceGeneration() != preDialIfaceGen {
		return nil
	}
	socket, ok := packet.PacketConn.(*net.UDPConn)
	if !ok || socket.RemoteAddr() != nil {
		return nil
	}
	localUDP, ok := socket.LocalAddr().(*net.UDPAddr)
	if !ok {
		return nil
	}
	targetUDP, ok := packet.Dest.(*net.UDPAddr)
	if !ok {
		return nil
	}
	local := localUDP.AddrPort().Addr().Unmap()
	targetAP := targetUDP.AddrPort()
	target := netip.AddrPortFrom(targetAP.Addr().Unmap(), targetAP.Port())
	key := udpMappingKey{
		tun:      in.TUNScope,
		rule:     out.FixedUDPRoute,
		source:   in.Source,
		family:   out.Target.Address.Family(),
		local:    local,
		ifaceGen: preDialIfaceGen,
	}

	var closeExtra *net.UDPConn
	m.mu.Lock()
	entry := m.entries[key]
	if entry != nil {
		select {
		case <-entry.closedCh:
			delete(m.entries, key)
			entry = nil
		default:
		}
	}
	if entry == nil {
		entry = &udpMapping{
			pool:      m,
			key:       key,
			family:    key.family,
			socket:    socket,
			localAddr: localUDP,
			closedCh:  make(chan struct{}),
			byTarget:  make(map[netip.AddrPort]*sharedUDPFlow),
		}
		if m.entries == nil {
			m.entries = make(map[udpMappingKey]*udpMapping)
		}
		m.entries[key] = entry
		go entry.readLoop()
	} else {
		closeExtra = socket
	}

	flow := &sharedUDPFlow{
		pool:   m,
		key:    key,
		entry:  entry,
		target: target,
		inbox:  make(chan udpDatagram, sharedUDPInboxSize),
		done:   make(chan struct{}),
		wake:   make(chan struct{}, 1),
	}
	entry.mu.Lock()
	entry.flows = append(entry.flows, flow)
	entry.byTarget[target] = flow
	entry.fallback = flow
	entry.mu.Unlock()
	entry.users++
	packet.PacketConn = flow
	m.mu.Unlock()

	if closeExtra != nil {
		_ = closeExtra.Close()
	}
	return flow.detach
}

func (e *udpMapping) readLoop() {
	for {
		b := buf.New()
		b.Resize(0, buf.Size)
		n, from, err := e.socket.ReadFromUDPAddrPort(b.Bytes())
		if err != nil {
			b.Release()
			if isTransientUDPReadError(err) {
				continue
			}
			e.readErr = err
			e.pool.mu.Lock()
			if e.pool.entries[e.key] == e {
				delete(e.pool.entries, e.key)
			}
			close(e.closedCh)
			e.pool.mu.Unlock()
			return
		}
		b.Resize(0, int32(n))
		ap := netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
		if (e.family == xnet.AddressFamilyIPv4 && !ap.Addr().Is4()) ||
			(e.family == xnet.AddressFamilyIPv6 && !ap.Addr().Is6()) {
			b.Release()
			continue
		}
		udpFrom := net.UDPAddrFromAddrPort(ap)
		e.mu.Lock()
		targetFlow := e.byTarget[ap]
		if targetFlow == nil {
			targetFlow = e.fallback
		}
		if targetFlow != nil {
			select {
			case targetFlow.inbox <- udpDatagram{buf: b, from: udpFrom}:
			default:
				b.Release()
			}
		} else {
			b.Release()
		}
		e.mu.Unlock()
	}
}

func (f *sharedUDPFlow) detach() {
	f.once.Do(func() {
		f.closed.Store(true)
		close(f.done)

		var closeSocket *net.UDPConn
		f.pool.mu.Lock()
		f.entry.mu.Lock()
		for i, candidate := range f.entry.flows {
			if candidate == f {
				last := len(f.entry.flows) - 1
				f.entry.flows[i] = f.entry.flows[last]
				f.entry.flows[last] = nil
				f.entry.flows = f.entry.flows[:last]
				break
			}
		}
		if f.entry.byTarget[f.target] == f {
			delete(f.entry.byTarget, f.target)
			for i := len(f.entry.flows) - 1; i >= 0; i-- {
				if f.entry.flows[i].target == f.target {
					f.entry.byTarget[f.target] = f.entry.flows[i]
					break
				}
			}
		}
		if f.entry.fallback == f {
			if len(f.entry.flows) > 0 {
				f.entry.fallback = f.entry.flows[len(f.entry.flows)-1]
			} else {
				f.entry.fallback = nil
			}
		}
		f.entry.mu.Unlock()

		f.entry.users--
		if f.entry.users == 0 {
			if f.pool.entries[f.key] == f.entry {
				delete(f.pool.entries, f.key)
			}
			closeSocket = f.entry.socket
		}
		f.pool.mu.Unlock()

		if closeSocket != nil {
			_ = closeSocket.Close()
		}
		for {
			select {
			case pkt := <-f.inbox:
				pkt.buf.Release()
			default:
				return
			}
		}
	})
}

func (f *sharedUDPFlow) ReadFrom(p []byte) (int, net.Addr, error) {
	for {
		select {
		case <-f.done:
			return 0, nil, net.ErrClosed
		default:
		}
		var timer *time.Timer
		var timerCh <-chan time.Time
		if dl := f.deadline.Load(); dl != nil {
			rem := time.Until(*dl)
			if rem <= 0 {
				return 0, nil, os.ErrDeadlineExceeded
			}
			timer = time.NewTimer(rem)
			timerCh = timer.C
		}
		select {
		case <-f.done:
			if timer != nil {
				timer.Stop()
			}
			return 0, nil, net.ErrClosed
		case <-f.entry.closedCh:
			if timer != nil {
				timer.Stop()
			}
			if f.entry.readErr != nil {
				return 0, nil, f.entry.readErr
			}
			return 0, nil, net.ErrClosed
		case pkt := <-f.inbox:
			if timer != nil {
				timer.Stop()
			}
			n := copy(p, pkt.buf.Bytes())
			pkt.buf.Release()
			return n, pkt.from, nil
		case <-timerCh:
			return 0, nil, os.ErrDeadlineExceeded
		case <-f.wake:
			if timer != nil {
				timer.Stop()
			}
		}
	}
}

func (f *sharedUDPFlow) WriteTo(p []byte, addr net.Addr) (int, error) {
	if f.closed.Load() {
		return 0, net.ErrClosed
	}
	f.entry.mu.Lock()
	if !f.closed.Load() {
		f.entry.fallback = f
	}
	f.entry.mu.Unlock()
	return f.entry.socket.WriteTo(p, addr)
}

func (f *sharedUDPFlow) Close() error {
	f.detach()
	return nil
}

func (f *sharedUDPFlow) LocalAddr() net.Addr {
	return f.entry.localAddr
}

func (f *sharedUDPFlow) SetDeadline(t time.Time) error {
	return f.SetReadDeadline(t)
}

func (f *sharedUDPFlow) SetReadDeadline(t time.Time) error {
	if t.IsZero() {
		f.deadline.Store(nil)
	} else {
		dl := t
		f.deadline.Store(&dl)
	}
	select {
	case f.wake <- struct{}{}:
	default:
	}
	return nil
}

func (f *sharedUDPFlow) SetWriteDeadline(time.Time) error {
	return nil
}
