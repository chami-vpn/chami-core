package splithttp

import (
	"crypto/tls"
	"io"
	"net"
	"sync"
)

// CloseIdleConnections skips sockets with pending streams. Keep ownership
// until the outbound shuts down, even if XMUX has already retired a client.
// Use a separate lock because XMUX can close idle sockets under dialerCache.mu.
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
	ConnectionState() tls.ConnectionState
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
	// Preserve TLS information for the HTTP/2 transport.
	if state, ok := conn.(tlsState); ok {
		return struct {
			*h2Conn
			tlsState
		}{c, state}, nil
	}
	return c, nil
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
