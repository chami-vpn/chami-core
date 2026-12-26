package internet

import (
	"context"
	go_errors "errors"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/xtls/xray-core/app/dns/types"
	"github.com/xtls/xray-core/app/outbound"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
)

type registeredController struct {
	id uint64
	fn func(network, address string, c syscall.RawConn) error
}

var (
	Controllers           []func(network, address string, c syscall.RawConn) error
	ControllersLock       sync.Mutex
	registeredControllers []registeredController
	nextControllerID      uint64
	dialerInterfaceGen    atomic.Uint64
	effectiveSystemDialer SystemDialer = &DefaultSystemDialer{}
)

// BumpDialerInterfaceGeneration increments the generation counter whenever an
// active outbound interface selector switches to a different network interface.
func BumpDialerInterfaceGeneration() {
	dialerInterfaceGen.Add(1)
}

// DialerInterfaceGeneration reports the current outbound interface generation.
func DialerInterfaceGeneration() uint64 {
	return dialerInterfaceGen.Load()
}

// HasControllers reports whether any dialer controllers are currently registered.
func HasControllers() bool {
	ControllersLock.Lock()
	defer ControllersLock.Unlock()
	return len(Controllers) > 0 || len(registeredControllers) > 0
}

// SnapshotControllers returns a race-free snapshot of both directly-added
// Controllers and cleanup-managed controllers.
func SnapshotControllers() []func(network, address string, c syscall.RawConn) error {
	ControllersLock.Lock()
	defer ControllersLock.Unlock()
	total := len(Controllers) + len(registeredControllers)
	if total == 0 {
		return nil
	}
	cp := make([]func(network, address string, c syscall.RawConn) error, 0, total)
	cp = append(cp, Controllers...)
	for _, rc := range registeredControllers {
		cp = append(cp, rc.fn)
	}
	return cp
}

type SystemDialer interface {
	Dial(ctx context.Context, source net.Address, destination net.Destination, sockopt *SocketConfig) (net.Conn, error)
	DestIpAddress() net.IP
}

type DefaultSystemDialer struct {
	dns dns.Client
	obm outbound.Manager
}

func resolveSrcAddr(network net.Network, src net.Address) net.Addr {
	if src == nil || src == net.AnyIP {
		return nil
	}

	if network == net.Network_TCP {
		return &net.TCPAddr{
			IP:   src.IP(),
			Port: 0,
		}
	}

	return &net.UDPAddr{
		IP:   src.IP(),
		Port: 0,
	}
}

func (d *DefaultSystemDialer) Dial(ctx context.Context, src net.Address, dest net.Destination, sockopt *SocketConfig) (net.Conn, error) {
	errors.LogDebug(ctx, "dialing to "+dest.String())

	if dest.Network == net.Network_UDP {
		var destAddr *net.UDPAddr
		if dest.Address.Family().IsIP() {
			destAddr = &net.UDPAddr{
				IP:   dest.Address.IP(),
				Port: int(dest.Port),
			}
		} else {
			var resolvedIP net.IP
			var resolvedZone string
			switch {
			case src != nil && src != net.AnyIP && src.Family().IsIPv4():
				ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", dest.Address.Domain())
				if err != nil {
					return nil, err
				}
				if len(ips) > 0 {
					resolvedIP = ips[0]
				}
			case (src != nil && src != net.AnyIP && src.Family().IsIPv6()) || (sockopt != nil && sockopt.V6Only):
				addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip6", dest.Address.Domain())
				if err != nil {
					return nil, err
				}
				if len(addrs) > 0 {
					resolvedIP = net.IP(addrs[0].AsSlice())
					resolvedZone = addrs[0].Zone()
				}
			default:
				addrs, err := net.DefaultResolver.LookupIPAddr(ctx, dest.Address.Domain())
				if err != nil {
					return nil, err
				}
				for _, a := range addrs {
					if a.IP.To4() != nil {
						resolvedIP = a.IP
						resolvedZone = a.Zone
						break
					}
				}
				if resolvedIP == nil && len(addrs) > 0 {
					resolvedIP = addrs[0].IP
					resolvedZone = addrs[0].Zone
				}
			}
			if resolvedIP == nil {
				return nil, errors.New("no IP address resolved for ", dest.Address.Domain())
			}
			destAddr = &net.UDPAddr{
				IP:   resolvedIP,
				Port: int(dest.Port),
				Zone: resolvedZone,
			}
		}
		srcAddr := resolveSrcAddr(net.Network_UDP, src)
		if srcAddr == nil {
			// some OS don't support mapped IPv4 dual stack
			// and need to select 0.0.0.0 or [::] manually based on the destination
			wildcard := net.AnyIP.IP()
			if destAddr.IP.To4() == nil {
				wildcard = net.AnyIPv6.IP()
			}
			srcAddr = &net.UDPAddr{
				IP:   wildcard,
				Port: 0,
			}
		}
		var lc net.ListenConfig
		ctls := SnapshotControllers()
		if sockopt != nil || len(ctls) > 0 {
			lc.Control = func(network, _ string, c syscall.RawConn) error {
				// ListenPacket supplies a local address; dialer controllers need the destination.
				for _, ctl := range ctls {
					if err := ctl(network, destAddr.String(), c); err != nil {
						return errors.New("failed to apply external controller").Base(err)
					}
				}
				if sockopt != nil {
					var sockErr, controlErr error
					controlErr = c.Control(func(fd uintptr) {
						if sockErr = applyOutboundSocketOptions(network, destAddr.String(), fd, sockopt); sockErr != nil {
							errors.LogInfoInner(ctx, sockErr, "failed to apply socket options")
						}
					})
					if _, ok := sockErr.(*BindError); ok {
						return sockErr
					}
					return controlErr
				}
				return nil
			}
		}
		packetConn, err := lc.ListenPacket(ctx, srcAddr.Network(), srcAddr.String())
		var bindErr *BindError
		if err != nil && runtime.GOOS == "windows" && go_errors.As(err, &bindErr) {
			// Keep dual-stack UDP when possible. If the interface cannot bind both
			// families, retry a socket that cannot send on the unbound family.
			network := "udp6"
			if destAddr.IP.To4() != nil {
				network = "udp4"
			}
			packetConn, err = lc.ListenPacket(ctx, network, srcAddr.String())
		}
		if err == nil && runtime.GOOS == "darwin" {
			packetConn, err = avoidDarwinTunUDPPort(ctx, packetConn, func() (net.PacketConn, error) {
				return lc.ListenPacket(ctx, srcAddr.Network(), srcAddr.String())
			})
		}
		if err != nil {
			return nil, err
		}
		return &net.PacketConnWrapper{
			PacketConn: packetConn,
			Dest:       destAddr,
		}, nil
	}
	// Chrome defaults
	keepAliveConfig := net.KeepAliveConfig{
		Enable:   true,
		Idle:     45 * time.Second,
		Interval: 45 * time.Second,
		Count:    -1,
	}
	keepAlive := time.Duration(0)
	if sockopt != nil {
		if sockopt.TcpKeepAliveIdle*sockopt.TcpKeepAliveInterval < 0 {
			return nil, errors.New("invalid TcpKeepAliveIdle or TcpKeepAliveInterval value: ", sockopt.TcpKeepAliveIdle, " ", sockopt.TcpKeepAliveInterval)
		}
		if sockopt.TcpKeepAliveIdle < 0 || sockopt.TcpKeepAliveInterval < 0 {
			keepAlive = -1
			keepAliveConfig.Enable = false
		}
		if sockopt.TcpKeepAliveIdle > 0 {
			keepAliveConfig.Idle = time.Duration(sockopt.TcpKeepAliveIdle) * time.Second
		}
		if sockopt.TcpKeepAliveInterval > 0 {
			keepAliveConfig.Interval = time.Duration(sockopt.TcpKeepAliveInterval) * time.Second
		}
	}
	dialer := &net.Dialer{
		Timeout:         time.Second * 16,
		LocalAddr:       resolveSrcAddr(dest.Network, src),
		KeepAlive:       keepAlive,
		KeepAliveConfig: keepAliveConfig,
	}

	ctls := SnapshotControllers()
	if sockopt != nil || len(ctls) > 0 {
		if sockopt != nil && sockopt.TcpMptcp {
			dialer.SetMultipathTCP(true)
		}
		dialer.Control = func(network, address string, c syscall.RawConn) error {
			for _, ctl := range ctls {
				if err := ctl(network, address, c); err != nil {
					return errors.New("failed to apply external controller").Base(err)
				}
			}
			if sockopt != nil {
				var sockErr, controlErr error
				controlErr = c.Control(func(fd uintptr) {
					if sockErr = applyOutboundSocketOptions(network, address, fd, sockopt); sockErr != nil {
						errors.LogInfoInner(ctx, sockErr, "failed to apply socket options")
					}
				})
				if _, ok := sockErr.(*BindError); ok {
					return sockErr
				}
				return controlErr
			}
			return nil
		}
	}

	return dialer.DialContext(ctx, dest.Network.SystemString(), dest.NetAddr())
}

func (d *DefaultSystemDialer) DestIpAddress() net.IP {
	return nil
}

// avoidDarwinTunUDPPort rebinds once if a wildcard outbound UDP socket on
// Darwin landed on the TUN flow's own source port. Keeping the first socket
// open during the retry forces the kernel to pick a different port so late
// utun replies cannot loop back into this socket after the local app closes.
func avoidDarwinTunUDPPort(ctx context.Context, packetConn net.PacketConn, rebind func() (net.PacketConn, error)) (net.PacketConn, error) {
	inbound := session.InboundFromContext(ctx)
	if inbound == nil || inbound.Name != "tun" || inbound.Source.Network != net.Network_UDP || inbound.Source.Port == 0 {
		return packetConn, nil
	}
	addr, ok := packetConn.LocalAddr().(*net.UDPAddr)
	if !ok || !addr.IP.IsUnspecified() || addr.Port != int(inbound.Source.Port) {
		return packetConn, nil
	}
	next, err := rebind()
	packetConn.Close()
	return next, err
}

type SystemDialerAdapter interface {
	Dial(network string, address string) (net.Conn, error)
}

type SimpleSystemDialer struct {
	adapter SystemDialerAdapter
}

func WithAdapter(dialer SystemDialerAdapter) SystemDialer {
	return &SimpleSystemDialer{
		adapter: dialer,
	}
}

func (v *SimpleSystemDialer) Dial(ctx context.Context, src net.Address, dest net.Destination, sockopt *SocketConfig) (net.Conn, error) {
	return v.adapter.Dial(dest.Network.SystemString(), dest.NetAddr())
}

func (d *SimpleSystemDialer) DestIpAddress() net.IP {
	return nil
}

// UseAlternativeSystemDialer replaces the current system dialer with a given one.
// Caller must ensure there is no race condition.
//
// xray:api:stable
func UseAlternativeSystemDialer(dialer SystemDialer) {
	if dialer == nil {
		dialer = &DefaultSystemDialer{}
	}
	effectiveSystemDialer = dialer
}

// RegisterDialerController adds a controller to the effective system dialer.
// The controller can be used to operate on file descriptors before they are put into use.
// It receives the network and resolved remote address, as in net.Dialer.Control.
// It only works when effective dialer is the default dialer.
//
// xray:api:beta
func RegisterDialerController(ctl func(network, address string, c syscall.RawConn) error) error {
	if ctl == nil {
		return errors.New("nil listener controller")
	}

	ControllersLock.Lock()
	Controllers = append(Controllers, ctl)
	ControllersLock.Unlock()

	_, ok := effectiveSystemDialer.(*DefaultSystemDialer)
	if !ok {
		return errors.New("RegisterListenerController not supported in custom dialer")
	}

	return nil
}

// RegisterDialerControllerWithCleanup adds a dialer controller and returns a
// cleanup function that removes that exact registration without disturbing
// controllers added directly to exported Controllers.
func RegisterDialerControllerWithCleanup(ctl func(network, address string, c syscall.RawConn) error) (func(), error) {
	if ctl == nil {
		return nil, errors.New("nil listener controller")
	}

	ControllersLock.Lock()
	nextControllerID++
	id := nextControllerID
	registeredControllers = append(registeredControllers, registeredController{id: id, fn: ctl})
	ControllersLock.Unlock()

	var once sync.Once
	unregister := func() {
		once.Do(func() {
			ControllersLock.Lock()
			defer ControllersLock.Unlock()
			for i, rc := range registeredControllers {
				if rc.id == id {
					registeredControllers = append(registeredControllers[:i], registeredControllers[i+1:]...)
					break
				}
			}
		})
	}

	_, ok := effectiveSystemDialer.(*DefaultSystemDialer)
	if !ok {
		return unregister, errors.New("RegisterListenerController not supported in custom dialer")
	}

	return unregister, nil
}

type FakePacketConn struct {
	net.Conn
}

func (c *FakePacketConn) ReadFrom(p []byte) (n int, addr net.Addr, err error) {
	n, err = c.Read(p)
	switch a := c.Conn.RemoteAddr().(type) {
	case *net.UDPAddr:
		if a != nil {
			return n, a, err
		}
	case *net.TCPAddr:
		if a != nil {
			return n, &net.UDPAddr{IP: a.IP, Port: a.Port}, err
		}
	}
	return n, &net.UDPAddr{IP: []byte{0, 0, 0, 0}}, err
}

func (c *FakePacketConn) WriteTo(p []byte, _ net.Addr) (n int, err error) {
	return c.Write(p)
}

func (c *FakePacketConn) LocalAddr() net.Addr {
	return &net.UDPAddr{IP: []byte{0, 0, 0, 0}}
}
