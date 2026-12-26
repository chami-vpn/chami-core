package dns

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/url"
	"sync/atomic"

	dns_feature "github.com/xtls/xray-core/app/dns/types"
	"github.com/xtls/xray-core/app/routing"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/net/cnc"
	"github.com/xtls/xray-core/common/protocol/dns"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/transport/internet"
)

// TCPNameServer implemented DNS over TCP (RFC7766).
type TCPNameServer struct {
	cacheController *CacheController
	destination     *net.Destination
	reqID           uint32
	dial            func(context.Context) (net.Conn, error)
	clientIP        net.IP
}

// Close implements common.Closable.
func (s *TCPNameServer) Close() error {
	return s.cacheController.Close()
}

// NewTCPNameServer creates DNS over TCP server object for remote resolving.
func NewTCPNameServer(
	url *url.URL,
	dispatcher routing.Dispatcher,
	disableCache bool, serveStale bool, serveExpiredTTL uint32,
	clientIP net.IP,
) (*TCPNameServer, error) {
	s, err := baseTCPNameServer(url, "TCP", disableCache, serveStale, serveExpiredTTL, clientIP)
	if err != nil {
		return nil, err
	}

	s.dial = func(ctx context.Context) (net.Conn, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dispatchCtx, dispatchCancel := context.WithCancel(toDnsContext(ctx, s.destination.String()))
		stopCancel := context.AfterFunc(ctx, dispatchCancel)
		link, err := dispatcher.Dispatch(dispatchCtx, *s.destination)
		if err != nil {
			stopCancel()
			dispatchCancel()
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			stopCancel()
			dispatchCancel()
			_ = common.Close(link.Writer)
			common.Interrupt(link.Reader)
			return nil, err
		}
		cc := common.ChainedClosable{cancelCloser(func() {
			stopCancel()
			dispatchCancel()
		})}
		if cw, ok := link.Writer.(common.Closable); ok {
			cc = append(cc, cw)
		}
		if cr, ok := link.Reader.(common.Closable); ok {
			cc = append(cc, cr)
		}
		return cnc.NewConnection(
			cnc.ConnectionInputMulti(link.Writer),
			cnc.ConnectionOutputMulti(link.Reader),
			cnc.ConnectionOnClose(cc),
		), nil
	}

	errors.LogInfo(context.Background(), "DNS: created TCP client initialized for ", url.String())
	return s, nil
}

// NewTCPLocalNameServer creates DNS over TCP client object for local resolving
func NewTCPLocalNameServer(url *url.URL, disableCache bool, serveStale bool, serveExpiredTTL uint32, clientIP net.IP) (*TCPNameServer, error) {
	s, err := baseTCPNameServer(url, "TCPL", disableCache, serveStale, serveExpiredTTL, clientIP)
	if err != nil {
		return nil, err
	}

	s.dial = func(ctx context.Context) (net.Conn, error) {
		return internet.DialSystem(session.ContextWithOutbounds(ctx, nil), *s.destination, nil)
	}

	errors.LogInfo(context.Background(), "DNS: created Local TCP client initialized for ", url.String())
	return s, nil
}

func baseTCPNameServer(url *url.URL, prefix string, disableCache bool, serveStale bool, serveExpiredTTL uint32, clientIP net.IP) (*TCPNameServer, error) {
	port := net.Port(53)
	if url.Port() != "" {
		var err error
		if port, err = net.PortFromString(url.Port()); err != nil {
			return nil, err
		}
	}
	dest := net.TCPDestination(net.ParseAddress(url.Hostname()), port)

	s := &TCPNameServer{
		cacheController: NewCacheController(prefix+"//"+dest.NetAddr(), disableCache, serveStale, serveExpiredTTL),
		destination:     &dest,
		clientIP:        clientIP,
	}

	return s, nil
}

// Name implements Server.
func (s *TCPNameServer) Name() string {
	return s.cacheController.name
}

// IsDisableCache implements Server.
func (s *TCPNameServer) IsDisableCache() bool {
	return s.cacheController.disableCache
}

func (s *TCPNameServer) newReqID() uint16 {
	return uint16(atomic.AddUint32(&s.reqID, 1))
}

// getCacheController implements CachedNameserver.
func (s *TCPNameServer) getCacheController() *CacheController {
	return s.cacheController
}

// sendQuery implements CachedNameserver.
func (s *TCPNameServer) sendQuery(ctx context.Context, failures queryErrors, fqdn string, option dns_feature.IPOption) {
	errors.LogInfo(ctx, s.Name(), " querying DNS for: ", fqdn)

	reqs, err := buildReqMsgs(fqdn, option, s.newReqID, genEDNS0Options(s.clientIP, 0))
	if err != nil {
		errors.LogErrorInner(ctx, err, "failed to build dns query for ", fqdn)
		failures.report(nil, err)
		return
	}

	for _, req := range reqs {
		go func(r *dnsRequest) {
			dnsCtx := ctx

			if inbound := session.InboundFromContext(ctx); inbound != nil {
				dnsCtx = session.ContextWithInbound(dnsCtx, inbound)
			}

			dnsCtx = session.ContextWithContent(dnsCtx, &session.Content{
				Protocol:       "dns",
				SkipDNSResolve: true,
			})

			var cancel context.CancelFunc
			dnsCtx, cancel = context.WithCancel(dnsCtx)
			defer cancel()

			b, err := dns.PackMessage(r.msg)
			if err != nil {
				errors.LogErrorInner(ctx, err, "failed to pack dns query")
				failures.report(r, err)
				return
			}

			defer b.Release()

			conn, err := s.dial(dnsCtx)
			if err != nil {
				errors.LogErrorInner(ctx, err, "failed to dial namesever")
				failures.report(r, err)
				return
			}
			// The shared query stays alive until its last waiter leaves.
			stopClose := context.AfterFunc(dnsCtx, func() { conn.Close() })
			defer func() {
				if stopClose() {
					conn.Close()
				}
			}()
			dnsReqBuf := buf.New()
			defer dnsReqBuf.Release()
			err = binary.Write(dnsReqBuf, binary.BigEndian, uint16(b.Len()))
			if err != nil {
				errors.LogErrorInner(ctx, err, "binary write failed")
				failures.report(r, err)
				return
			}
			_, err = dnsReqBuf.Write(b.Bytes())
			if err != nil {
				errors.LogErrorInner(ctx, err, "buffer write failed")
				failures.report(r, err)
				return
			}

			_, err = conn.Write(dnsReqBuf.Bytes())
			if err != nil {
				errors.LogErrorInner(ctx, err, "failed to send query")
				failures.report(r, err)
				return
			}

			respBuf := buf.New()
			defer respBuf.Release()
			if _, err = respBuf.ReadFullFrom(conn, 2); err != nil {
				errors.LogErrorInner(ctx, err, "failed to read response length")
				failures.report(r, err)
				return
			}
			var length uint16
			err = binary.Read(bytes.NewReader(respBuf.Bytes()), binary.BigEndian, &length)
			if err != nil {
				errors.LogErrorInner(ctx, err, "failed to parse response length")
				failures.report(r, err)
				return
			}
			if length == 0 {
				err = errors.New("empty DNS over TCP response")
				errors.LogErrorInner(ctx, err, "failed to read response body")
				failures.report(r, err)
				return
			}
			bodyBuf := respBuf
			if int32(length) > respBuf.Cap() {
				bodyBuf = buf.NewWithSize(int32(length))
				defer bodyBuf.Release()
			} else {
				bodyBuf.Clear()
			}
			if _, err = bodyBuf.ReadFullFrom(conn, int32(length)); err != nil {
				errors.LogErrorInner(ctx, err, "failed to read response body")
				failures.report(r, err)
				return
			}

			rec, err := parseResponse(bodyBuf.Bytes())
			if err != nil {
				errors.LogErrorInner(ctx, err, "failed to parse DNS over TCP response")
				failures.report(r, err)
				return
			}

			// Serialize publication with removal of the last waiter so that a
			// cancelled query cannot overwrite a newer response.
			cache := s.cacheController
			cache.queryMu.Lock()
			defer cache.queryMu.Unlock()
			if dnsCtx.Err() == nil {
				cache.updateRecord(r, rec)
			}
		}(req)
	}
}

// QueryIP implements Server.
func (s *TCPNameServer) QueryIP(ctx context.Context, domain string, option dns_feature.IPOption) ([]net.IP, uint32, error) {
	return queryIP(ctx, s, domain, option)
}
