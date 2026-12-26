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

type alpnDial struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	aborted bool
	err     error
}

type ALPNTransport struct {
	ClientConfig
	BaseContext      context.Context
	OnProtocolChange func()

	ready      atomic.Bool
	mu         sync.Mutex
	init       *alpnDial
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

func (t *ALPNTransport) initTransport(ctx context.Context) (http.RoundTripper, DialFunc, func(), error) {
	if t.Dial == nil {
		return nil, nil, nil, fmt.Errorf("http2: missing ALPN dialer")
	}

	first, protocol, err := t.dialTLS(ctx)
	if err != nil {
		return nil, nil, nil, err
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

	switch protocol {
	case NextProtoTLS:
		return cfg.NewHTTP2Transport(), nil, closeFirst, nil
	case "http/1.1":
		return cfg.NewHTTP1Transport(), cfg.Dial, closeFirst, nil
	default:
		closeFirst()
		return nil, nil, nil, fmt.Errorf("http2: unsupported ALPN %q", protocol)
	}
}

// Cache the transport only after a successful TLS handshake.
func (t *ALPNTransport) negotiate(ctx context.Context) error {
	if t.ready.Load() {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	t.mu.Lock()
	if t.ready.Load() {
		t.mu.Unlock()
		return nil
	}
	if t.BaseContext != nil {
		if err := t.BaseContext.Err(); err != nil {
			t.mu.Unlock()
			return err
		}
	}
	call := t.init
	if call == nil {
		timeout := 16 * time.Second
		if dl, ok := ctx.Deadline(); ok {
			if rem := time.Until(dl); rem > timeout {
				timeout = min(rem, 30*time.Second)
			}
		}
		base, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		var stopBase func() bool
		if t.BaseContext != nil {
			stopBase = context.AfterFunc(t.BaseContext, cancel)
		}
		call = &alpnDial{
			done:   make(chan struct{}),
			cancel: cancel,
		}
		t.init = call
		go func() {
			defer func() {
				if stopBase != nil {
					stopBase()
				}
				cancel()
			}()
			rt, dialH1, closeFirst, err := t.initTransport(base)
			t.mu.Lock()
			if err != nil {
				call.err = err
			} else if call.aborted || call.waiters == 0 || (t.BaseContext != nil && t.BaseContext.Err() != nil) {
				if closeFirst != nil {
					closeFirst()
				}
				call.err = context.Canceled
			} else {
				t.rt = rt
				t.dialH1 = dialH1
				t.closeFirst = closeFirst
				t.ready.Store(true)
			}
			if t.init == call {
				t.init = nil
			}
			close(call.done)
			t.mu.Unlock()
		}()
	}
	call.waiters++
	t.mu.Unlock()

	select {
	case <-ctx.Done():
		t.mu.Lock()
		call.waiters--
		if call.waiters == 0 && t.init == call {
			t.init = nil
			call.aborted = true
			call.cancel()
		}
		t.mu.Unlock()
		return ctx.Err()
	case <-call.done:
		return call.err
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
	t.mu.Lock()
	if t.init != nil {
		t.init.aborted = true
		t.init.cancel()
		t.init = nil
	}
	closeFirst := t.closeFirst
	rt := t.rt
	t.mu.Unlock()

	if closeFirst != nil {
		closeFirst()
	}
	if rt, ok := rt.(interface{ CloseIdleConnections() }); ok {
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
