package splithttp

import (
	gotls "crypto/tls"
	"io"
	"net"
	"sync"

	"github.com/xtls/xray-core/transport/internet/tls"
)

// CloseIdleConnections skips sockets with pending streams. Keep ownership
// until the outbound shuts down, even if XMUX has already retired a client.
// Use a separate lock because XMUX can close idle sockets under dialer.mu.
type h2Connections struct {
	mu     sync.Mutex
	live   map[*h2Conn]struct{}
	closed bool
}

type h2Conn struct {
	net.Conn
	owner *h2Connections
	once  sync.Once
	err   error
}

type tlsState interface {
	ConnectionState() gotls.ConnectionState
}

type trackedTLSConn struct {
	tracked *h2Conn
	tls.Interface
}

// Interface forwards all net.Conn methods except Close, which must also
// unregister the connection and remain safe when the outbound shuts down.
func (c trackedTLSConn) Close() error { return c.tracked.Close() }

type trackedTLSStateConn struct {
	trackedTLSConn
	tlsState
}

func (p *h2Connections) track(conn net.Conn) (net.Conn, error) {
	c := &h2Conn{Conn: conn, owner: p}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		conn.Close()
		return nil, io.ErrClosedPipe
	}
	if p.live == nil {
		p.live = make(map[*h2Conn]struct{})
	}
	p.live[c] = struct{}{}
	p.mu.Unlock()
	// Preserve TLS interface and ConnectionState for common/http2 ALPN negotiation.
	iface, hasIface := conn.(tls.Interface)
	state, hasState := conn.(tlsState)
	switch {
	case hasIface && hasState:
		return trackedTLSStateConn{trackedTLSConn{c, iface}, state}, nil
	case hasIface:
		return trackedTLSConn{c, iface}, nil
	case hasState:
		return struct {
			*h2Conn
			tlsState
		}{c, state}, nil
	default:
		return c, nil
	}
}

func (c *h2Conn) Close() error {
	c.once.Do(func() {
		c.err = c.Conn.Close()
		c.owner.mu.Lock()
		delete(c.owner.live, c)
		c.owner.mu.Unlock()
	})
	return c.err
}

func (p *h2Connections) closeAll() {
	p.mu.Lock()
	p.closed = true
	live := p.live
	p.live = nil
	p.mu.Unlock()
	for c := range live {
		c.Close()
	}
}
