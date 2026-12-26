package dns

import (
	"bytes"
	"context"
	gotls "crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"

	dns_feature "github.com/xtls/xray-core/app/dns/types"
	"github.com/xtls/xray-core/app/routing"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/crypto"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/http2"
	"github.com/xtls/xray-core/common/log"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/net/cnc"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/common/utils"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/tls"
)

// DoHNameServer implemented DNS over HTTPS (RFC8484) Wire Format,
// which is compatible with traditional dns over udp(RFC1035),
// thus most of the DOH implementation is copied from udpns.go
type DoHNameServer struct {
	cacheController *CacheController
	httpClient      *http.Client
	dohURL          string
	clientIP        net.IP

	mu     sync.Mutex
	closed bool
	conns  map[*dohTrackedConn]struct{}
}

type dohTrackedConn struct {
	net.Conn
	server    *DoHNameServer
	closeOnce sync.Once
	closeErr  error
}

func (c *dohTrackedConn) Close() error {
	c.closeOnce.Do(func() {
		c.server.mu.Lock()
		delete(c.server.conns, c)
		c.server.mu.Unlock()
		c.closeErr = c.Conn.Close()
	})
	return c.closeErr
}

func (s *DoHNameServer) trackConn(raw net.Conn) (net.Conn, error) {
	tc := &dohTrackedConn{Conn: raw, server: s}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = raw.Close()
		return nil, context.Canceled
	}
	if s.conns == nil {
		s.conns = make(map[*dohTrackedConn]struct{})
	}
	s.conns[tc] = struct{}{}
	s.mu.Unlock()
	return tc, nil
}

// Close implements common.Closable.
func (s *DoHNameServer) Close() error {
	s.mu.Lock()
	s.closed = true
	conns := s.conns
	s.conns = nil
	s.mu.Unlock()
	for tc := range conns {
		_ = tc.Close()
	}
	s.httpClient.CloseIdleConnections()
	return s.cacheController.Close()
}

// NewDoHNameServer creates DOH/DOHL client object for remote/local resolving.
func NewDoHNameServer(url *url.URL, dispatcher routing.Dispatcher, h2c bool, disableCache bool, serveStale bool, serveExpiredTTL uint32, clientIP net.IP) *DoHNameServer {
	url.Scheme = "https"
	mode := "DOH"
	if dispatcher == nil {
		mode = "DOHL"
	}
	errors.LogInfo(context.Background(), "DNS: created ", mode, " client for ", url.String(), ", with h2c ", h2c)
	s := &DoHNameServer{
		cacheController: NewCacheController(mode+"//"+url.Host, disableCache, serveStale, serveExpiredTTL),
		dohURL:          url.String(),
		clientIP:        clientIP,
	}
	s.httpClient = &http.Client{
		Transport: &http2.Transport{
			Browser:         http2.Chromium,
			IdleConnTimeout: net.ConnIdleTimeout,
			ReadIdleTimeout: net.ChromeH2KeepAlivePeriod,
			DialTLSContext: func(ctx context.Context, network, addr string, cfg *gotls.Config) (net.Conn, error) {
				s.mu.Lock()
				closed := s.closed
				s.mu.Unlock()
				if closed {
					return nil, context.Canceled
				}
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				dest, err := net.ParseDestination(network + ":" + addr)
				if err != nil {
					return nil, err
				}
				var conn net.Conn
				var stopDialCancel func() bool
				if dispatcher != nil {
					dnsCtx := toDnsContext(ctx, s.dohURL)
					if h2c {
						dnsCtx = session.ContextWithMitmAlpn11(dnsCtx, false) // for insurance
						dnsCtx = session.ContextWithMitmServerName(dnsCtx, url.Hostname())
					}
					dispatchCtx, dispatchCancel := context.WithCancel(dnsCtx)
					stopDialCancel = context.AfterFunc(ctx, dispatchCancel)
					link, err := dispatcher.Dispatch(dispatchCtx, dest)
					if err != nil {
						stopDialCancel()
						dispatchCancel()
						return nil, err
					}
					if err := ctx.Err(); err != nil {
						stopDialCancel()
						dispatchCancel()
						_ = common.Close(link.Writer)
						common.Interrupt(link.Reader)
						return nil, err
					}
					cc := common.ChainedClosable{cancelCloser(dispatchCancel)}
					if cw, ok := link.Writer.(common.Closable); ok {
						cc = append(cc, cw)
					}
					if cr, ok := link.Reader.(common.Closable); ok {
						cc = append(cc, cr)
					}
					conn = cnc.NewConnection(
						cnc.ConnectionInputMulti(link.Writer),
						cnc.ConnectionOutputMulti(link.Reader),
						cnc.ConnectionOnClose(cc),
					)
				} else {
					log.Record(&log.AccessMessage{
						From:   "DNS",
						To:     s.dohURL,
						Status: log.AccessAccepted,
						Detour: "local",
					})
					conn, err = internet.DialSystem(session.ContextWithOutbounds(ctx, nil), dest, nil)
					if err != nil {
						return nil, err
					}
				}
				if !h2c {
					stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
					tlsConn, err := tls.ChromeClient(ctx, conn, &gotls.Config{ServerName: url.Hostname()})
					if !stopClose() {
						if stopDialCancel != nil {
							stopDialCancel()
						}
						if tlsConn != nil {
							_ = tlsConn.Close()
						} else {
							_ = conn.Close()
						}
						if ctxErr := ctx.Err(); ctxErr != nil {
							return nil, ctxErr
						}
						return nil, err
					}
					if err != nil {
						if stopDialCancel != nil {
							stopDialCancel()
						}
						_ = conn.Close()
						return nil, err
					}
					conn = tlsConn
				}
				if stopDialCancel != nil && !stopDialCancel() {
					_ = conn.Close()
					if ctxErr := ctx.Err(); ctxErr != nil {
						return nil, ctxErr
					}
					return nil, context.Canceled
				}
				return s.trackConn(conn)
			},
		},
	}
	return s
}

// Name implements Server.
func (s *DoHNameServer) Name() string {
	return s.cacheController.name
}

// IsDisableCache implements Server.
func (s *DoHNameServer) IsDisableCache() bool {
	return s.cacheController.disableCache
}

func (s *DoHNameServer) newReqID() uint16 {
	return 0
}

// getCacheController implements CachedNameserver.
func (s *DoHNameServer) getCacheController() *CacheController {
	return s.cacheController
}

// sendQuery implements CachedNameserver.
func (s *DoHNameServer) sendQuery(ctx context.Context, failures queryErrors, fqdn string, option dns_feature.IPOption) {
	errors.LogInfo(ctx, s.Name(), " querying: ", fqdn)

	if s.Name()+"." == "DOH//"+fqdn {
		errors.LogError(ctx, s.Name(), " tries to resolve itself! Use IP or set \"hosts\" instead")
		err := errors.New("tries to resolve itself!", s.Name())
		failures.report(nil, err)
		return
	}

	// As we don't want our traffic pattern looks like DoH, we use Random-Length Padding instead of Block-Length Padding recommended in RFC 8467
	// Although DoH server like 1.1.1.1 will pad the response to Block-Length 468, at least it is better than no padding for response at all
	reqs, err := buildReqMsgs(fqdn, option, s.newReqID, genEDNS0Options(s.clientIP, int(crypto.RandBetween(100, 300))))
	if err != nil {
		errors.LogErrorInner(ctx, err, "failed to build dns query for ", fqdn)
		failures.report(nil, err)
		return
	}

	for _, req := range reqs {
		go func(r *dnsRequest) {
			// generate new context for each req, using same context
			// may cause reqs all aborted if any one encounter an error
			dnsCtx := ctx

			// reserve internal dns server requested Inbound
			if inbound := session.InboundFromContext(ctx); inbound != nil {
				dnsCtx = session.ContextWithInbound(dnsCtx, inbound)
			}

			dnsCtx = session.ContextWithContent(dnsCtx, &session.Content{
				Protocol:       "https",
				SkipDNSResolve: true,
			})

			// forced to use mux for DOH
			// dnsCtx = session.ContextWithMuxPreferred(dnsCtx, true)

			var cancel context.CancelFunc
			dnsCtx, cancel = context.WithCancel(dnsCtx)
			defer cancel()

			payload, err := r.msg.Pack()
			if err != nil {
				errors.LogErrorInner(ctx, err, "failed to pack dns query for ", fqdn)
				failures.report(r, err)
				return
			}
			resp, err := s.dohHTTPSContext(dnsCtx, payload)
			if err != nil {
				errors.LogErrorInner(ctx, err, "failed to retrieve response for ", fqdn)
				failures.report(r, err)
				return
			}
			rec, err := parseResponse(resp)
			if err != nil {
				errors.LogErrorInner(ctx, err, "failed to handle DOH response for ", fqdn)
				failures.report(r, err)
				return
			}
			cache := s.cacheController
			cache.queryMu.Lock()
			defer cache.queryMu.Unlock()
			if dnsCtx.Err() == nil {
				cache.updateRecord(r, rec)
			}
		}(req)
	}
}

func (s *DoHNameServer) dohHTTPSContext(ctx context.Context, b []byte) ([]byte, error) {
	body := bytes.NewBuffer(b)
	req, err := http.NewRequest("POST", s.dohURL, body)
	if err != nil {
		return nil, err
	}

	req.Header.Add("Accept", "application/dns-message")
	req.Header.Add("Content-Type", "application/dns-message")
	utils.TryDefaultHeadersWith(req.Header, "fetch")
	req.Header.Set("X-Padding", utils.H2Base62Pad(crypto.RandBetween(100, 1000)))

	hc := s.httpClient

	resp, err := hc.Do(req.WithContext(ctx))
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()
	const maxDoHResponseBytes = 65535
	if resp.StatusCode != http.StatusOK {
		_, _ = io.CopyN(io.Discard, resp.Body, maxDoHResponseBytes) // bounded flush so the conn is reusable
		return nil, fmt.Errorf("DOH server returned code %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDoHResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDoHResponseBytes {
		return nil, fmt.Errorf("DOH response exceeds %d bytes", maxDoHResponseBytes)
	}
	return data, nil
}

// QueryIP implements Server.
func (s *DoHNameServer) QueryIP(ctx context.Context, domain string, option dns_feature.IPOption) ([]net.IP, uint32, error) {
	return queryIP(ctx, s, domain, option)
}
