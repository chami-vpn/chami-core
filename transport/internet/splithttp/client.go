package splithttp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptrace"
	"sync"
	"sync/atomic"

	"github.com/apernet/quic-go/http3"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	xctx "github.com/xtls/xray-core/common/ctx"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/http2"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/signal/done"
)

// interface to abstract between use of browser dialer, vs net/http
type DialerClient interface {
	IsClosed() bool

	// ctx, url, sessionId, body, uploadOnly
	OpenStream(context.Context, string, string, io.Reader, bool) (io.ReadCloser, net.Addr, net.Addr, error)

	// ctx, url, sessionId, seqStr, body, contentLength
	PostPacket(context.Context, string, string, string, buf.MultiBuffer) error
}

// implements splithttp.DialerClient in terms of direct network connections
type DefaultDialerClient struct {
	ctx             context.Context
	cancel          context.CancelFunc
	transportConfig *Config
	client          *http.Client
	closed          atomic.Bool

	packetMu        sync.Mutex
	packetTransport *http.Transport
}

func (c *DefaultDialerClient) IsClosed() bool {
	return c.closed.Load()
}

func (c *DefaultDialerClient) requestContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.ctx != nil {
		return xctx.ContextWithParents(ctx, c.ctx)
	}
	return context.WithCancel(ctx)
}

func (c *DefaultDialerClient) OpenStream(ctx context.Context, url string, sessionId string, body io.Reader, uploadOnly bool) (io.ReadCloser, net.Addr, net.Addr, error) {
	type dialResult struct {
		remote, local net.Addr
		err           error
	}
	ready := make(chan dialResult, 1)
	signal := func(r dialResult) {
		select {
		case ready <- r:
		default:
		}
	}
	reqCtx, cancelReq := c.requestContext(ctx)
	reqCtx = httptrace.WithClientTrace(reqCtx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			signal(dialResult{remote: info.Conn.RemoteAddr(), local: info.Conn.LocalAddr()})
		},
	})

	method := "GET" // stream-down
	if body != nil {
		method = c.transportConfig.GetNormalizedUplinkHTTPMethod() // stream-up/one
	}
	req, err := http.NewRequestWithContext(reqCtx, method, url, body)
	if err != nil {
		cancelReq()
		errors.LogInfoInner(ctx, err, "failed to create HTTP request for "+url)
		return nil, nil, nil, err
	}
	c.transportConfig.FillStreamRequest(req, sessionId, "")

	wrc := &WaitReadCloser{wait: done.New(), cancel: cancelReq}
	go func() {
		resp, err := c.client.Do(req)
		if err != nil {
			if !uploadOnly && ctx.Err() == nil {
				c.closed.Store(true)
				errors.LogInfoInner(ctx, err, "failed to "+method+" "+url)
			}
			signal(dialResult{err: err})
			common.Close(body)
			wrc.Close()
			return
		}
		if resp.StatusCode != 200 && !uploadOnly {
			errors.LogInfo(ctx, "unexpected status ", resp.StatusCode)
		}
		// Unblock OpenStream even if a custom RoundTripper omits httptrace GotConn.
		signal(dialResult{})
		if resp.StatusCode != 200 || uploadOnly { // stream-up
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close() // if it is called immediately, the upload will be interrupted also
			common.Close(body)
			wrc.Close()
			return
		}
		wrc.Set(resp.Body)
	}()

	var clientDone <-chan struct{}
	if c.ctx != nil {
		clientDone = c.ctx.Done()
	}
	select {
	case <-ctx.Done():
		wrc.Close()
		return nil, nil, nil, ctx.Err()
	case <-clientDone:
		wrc.Close()
		return nil, nil, nil, c.ctx.Err()
	case r := <-ready:
		if r.err != nil {
			return nil, nil, nil, r.err
		}
		return wrc, r.remote, r.local, nil
	}
}

func (c *DefaultDialerClient) getPacketTransport(dialH1 http2.DialFunc) *http.Transport {
	c.packetMu.Lock()
	defer c.packetMu.Unlock()
	if c.packetTransport == nil && dialH1 != nil {
		httpDialContext := func(ctxInner context.Context, network, addr string) (net.Conn, error) {
			return dialH1(ctxInner)
		}
		c.packetTransport = &http.Transport{
			DialTLSContext:    httpDialContext,
			DialContext:       httpDialContext,
			IdleConnTimeout:   net.ConnIdleTimeout,
			DisableKeepAlives: false,
			MaxConnsPerHost:   6,
		}
	}
	return c.packetTransport
}

func (c *DefaultDialerClient) PostPacket(ctx context.Context, url string, sessionId string, seqStr string, payload buf.MultiBuffer) error {
	method := c.transportConfig.GetNormalizedUplinkHTTPMethod()
	reqCtx, cancelReq := c.requestContext(ctx)
	defer cancelReq()
	req, err := http.NewRequestWithContext(reqCtx, method, url, nil)
	if err != nil {
		buf.ReleaseMulti(payload)
		return err
	}
	if err := c.transportConfig.FillPacketRequest(req, sessionId, seqStr, payload); err != nil {
		return err
	}

	c.packetMu.Lock()
	pt := c.packetTransport
	c.packetMu.Unlock()

	if pt == nil {
		if t, ok := c.client.Transport.(*http2.ALPNTransport); ok {
			dialH1, err := t.HTTP1Dialer(req.Context())
			if err != nil {
				if ctx.Err() == nil {
					c.closed.Store(true)
				}
				return err
			}
			if dialH1 != nil {
				pt = c.getPacketTransport(dialH1)
			}
		}
	}

	var resp *http.Response
	if pt != nil {
		// A packet belongs to this endpoint. Inspect its response directly,
		// including redirects, before considering this upload successful.
		resp, err = pt.RoundTrip(req)
	} else {
		resp, err = c.client.Do(req)
	}
	if err != nil {
		if ctx.Err() == nil {
			c.closed.Store(true)
		}
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("bad status code:", resp.Status)
	}
	_, err = io.Copy(io.Discard, resp.Body)
	return err
}

func (c *DefaultDialerClient) Close() error {
	if c.cancel != nil {
		c.cancel()
	}
	c.packetMu.Lock()
	pt := c.packetTransport
	c.packetMu.Unlock()
	if pt != nil {
		pt.CloseIdleConnections()
	}
	c.client.CloseIdleConnections()
	transport := c.client.Transport
	if h3Transport, ok := transport.(*http3.Transport); ok {
		h3Transport.Close()
	}
	return nil
}

type WaitReadCloser struct {
	wait   *done.Instance
	cancel context.CancelFunc
	reader atomic.Pointer[io.ReadCloser]
}

func (w *WaitReadCloser) Set(rc io.ReadCloser) {
	w.reader.Store(&rc)
	if w.wait.Done() {
		if p := w.reader.Swap(nil); p != nil {
			(*p).Close()
		}
	}
	w.wait.Close()
}

func (w *WaitReadCloser) Read(b []byte) (int, error) {
	rc := w.reader.Load()
	if rc == nil {
		<-w.wait.Wait()
		if rc = w.reader.Load(); rc == nil {
			return 0, io.ErrClosedPipe
		}
	}
	return (*rc).Read(b)
}

func (w *WaitReadCloser) Close() error {
	w.wait.Close()
	if w.cancel != nil {
		w.cancel()
	}
	if p := w.reader.Swap(nil); p != nil {
		return (*p).Close()
	}
	return nil
}
