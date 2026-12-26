package http2

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

type DialFunc func(context.Context) (net.Conn, error)

type ClientConfig struct {
	Dial                   DialFunc
	HTTP2                  *http.HTTP2Config
	IdleConnTimeout        time.Duration
	ReadIdleTimeout        time.Duration
	DisableHTTP1KeepAlives bool
	Browser                Browser
}

func (c ClientConfig) NewHTTP1Transport() *http.Transport {
	dialHTTP := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return c.Dial(ctx)
	}
	return &http.Transport{
		DialContext:       dialHTTP,
		DialTLSContext:    dialHTTP,
		IdleConnTimeout:   c.IdleConnTimeout,
		DisableKeepAlives: c.DisableHTTP1KeepAlives,
	}
}

func (c ClientConfig) NewHTTP2Transport() *Transport {
	return &Transport{
		HTTP2:   c.HTTP2,
		Browser: c.Browser,
		DialTLSContext: func(ctx context.Context, _, _ string, _ *tls.Config) (net.Conn, error) {
			return c.Dial(ctx)
		},
		IdleConnTimeout: c.IdleConnTimeout,
		ReadIdleTimeout: c.ReadIdleTimeout,
	}
}

// dialWithFirstConn hands the connection used for ALPN to the transport once,
// and returns a cleanup callback that closes it if never consumed.
func dialWithFirstConn(first net.Conn, dial DialFunc) (DialFunc, func()) {
	var mu sync.Mutex
	take := func() net.Conn {
		mu.Lock()
		c := first
		first = nil
		mu.Unlock()
		return c
	}
	return func(ctx context.Context) (net.Conn, error) {
			if conn := take(); conn != nil {
				return conn, nil
			}
			return dial(ctx)
		}, func() {
			if conn := take(); conn != nil {
				_ = conn.Close()
			}
		}
}

type ALPNTransport struct {
	ClientConfig
	BaseContext      context.Context
	OnProtocolChange func()

	initGroup  singleflight.Group
	ready      atomic.Bool
	closed     atomic.Bool
	rt         http.RoundTripper
	dialH1     DialFunc
	closeFirst func()
}

func (t *ALPNTransport) dialTLS(ctx context.Context) (net.Conn, string, error) {
	c, err := t.Dial(ctx)
	if err != nil {
		return nil, "", err
	}

	state, ok := c.(connectionStater)
	if !ok {
		_ = c.Close()
		return nil, "", fmt.Errorf("http2: %T does not expose TLS state", c)
	}

	protocol := state.ConnectionState().NegotiatedProtocol
	if protocol == "" {
		protocol = "http/1.1"
	}

	return c, protocol, nil
}

func (t *ALPNTransport) initTransport(ctx context.Context) error {
	if t.Dial == nil {
		return fmt.Errorf("http2: missing ALPN dialer")
	}

	first, protocol, err := t.dialTLS(ctx)
	if err != nil {
		return err
	}

	cfg := t.ClientConfig
	dialFn, closeFirst := dialWithFirstConn(first, func(ctx context.Context) (net.Conn, error) {
		c, p, err := t.dialTLS(ctx)
		if err != nil {
			return nil, err
		}

		if p != protocol {
			if t.OnProtocolChange != nil {
				t.OnProtocolChange()
			}
			_ = c.Close()
			return nil, fmt.Errorf("http2: ALPN changed from %q to %q", protocol, p)
		}

		return c, nil
	})
	cfg.Dial = dialFn
	t.closeFirst = closeFirst

	switch protocol {
	case NextProtoTLS:
		t.rt = cfg.NewHTTP2Transport()
	case "http/1.1":
		t.rt = cfg.NewHTTP1Transport()
		t.dialH1 = cfg.Dial
	default:
		closeFirst()
		t.closeFirst = nil
		return fmt.Errorf("http2: unsupported ALPN %q", protocol)
	}

	return nil
}

// Cache the transport only after a successful TLS handshake.
func (t *ALPNTransport) negotiate(ctx context.Context) error {
	if t.ready.Load() {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	ch := t.initGroup.DoChan("alpn", func() (any, error) {
		if t.ready.Load() {
			return nil, nil
		}
		if t.closed.Load() {
			return nil, context.Canceled
		}
		// Detach from the first caller's cancel so canceling one stream cannot
		// poison concurrent callers waiting on the same ALPN negotiation.
		base := context.WithoutCancel(ctx)
		if t.BaseContext != nil {
			var cancel context.CancelFunc
			base, cancel = context.WithCancel(base)
			defer cancel()
			stop := context.AfterFunc(t.BaseContext, cancel)
			defer stop()
		}
		if err := t.initTransport(base); err != nil {
			return nil, err
		}
		t.ready.Store(true)
		if t.closed.Load() && t.closeFirst != nil {
			t.closeFirst()
		}
		return nil, nil
	})

	select {
	case <-ctx.Done():
		return ctx.Err()
	case res := <-ch:
		return res.Err
	}
}

func (t *ALPNTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := t.negotiate(req.Context()); err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	return t.rt.RoundTrip(req)
}

func (t *ALPNTransport) CloseIdleConnections() {
	t.closed.Store(true)
	if !t.ready.Load() {
		return
	}
	if t.closeFirst != nil {
		t.closeFirst()
	}
	if rt, ok := t.rt.(interface{ CloseIdleConnections() }); ok {
		rt.CloseIdleConnections()
	}
}

// HTTP1Dialer negotiates if necessary and returns nil for HTTP/2.
func (t *ALPNTransport) HTTP1Dialer(ctx context.Context) (DialFunc, error) {
	if err := t.negotiate(ctx); err != nil {
		return nil, err
	}
	return t.dialH1, nil
}
