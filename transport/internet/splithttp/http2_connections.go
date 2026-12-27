package splithttp

import (
	gotls "crypto/tls"
	"io"
	"net"
	"sync"
	"time"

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
	*h2Conn
	tls.Interface
}

func (c trackedTLSConn) Read(b []byte) (int, error)         { return c.h2Conn.Read(b) }
func (c trackedTLSConn) Write(b []byte) (int, error)        { return c.h2Conn.Write(b) }
func (c trackedTLSConn) Close() error                       { return c.h2Conn.Close() }
func (c trackedTLSConn) LocalAddr() net.Addr                { return c.h2Conn.LocalAddr() }
func (c trackedTLSConn) RemoteAddr() net.Addr               { return c.h2Conn.RemoteAddr() }
func (c trackedTLSConn) SetDeadline(t time.Time) error      { return c.h2Conn.SetDeadline(t) }
func (c trackedTLSConn) SetReadDeadline(t time.Time) error  { return c.h2Conn.SetReadDeadline(t) }
func (c trackedTLSConn) SetWriteDeadline(t time.Time) error { return c.h2Conn.SetWriteDeadline(t) }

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
