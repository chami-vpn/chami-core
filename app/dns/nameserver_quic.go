package dns

import (
	"bytes"
	"context"
	"encoding/binary"
	go_errors "errors"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/apernet/quic-go"
	dns_feature "github.com/xtls/xray-core/app/dns/types"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/log"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol/dns"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/tls"
	"golang.org/x/net/http2"
)

// NextProtoDQ - During connection establishment, DNS/QUIC support is indicated
// by selecting the ALPN token "dq" in the crypto handshake.
const NextProtoDQ = "doq"

const handshakeTimeout = time.Second * 8

type quicDialCall struct {
	done           chan struct{}
	callerCanceled bool
	conn           *quic.Conn
	err            error
}

type quicConnState struct {
	conn                *quic.Conn
	ifaceGen            uint64
	lastReply           atomic.Int64
	consecutiveTimeouts atomic.Int32
}

// QUICNameServer implemented DNS over QUIC
type QUICNameServer struct {
	sync.RWMutex
	cacheController *CacheController
	destination     *net.Destination
	connection      *quicConnState
	dialing         *quicDialCall
	closeCh         chan struct{}
	closed          bool
	clientIP        net.IP
	dialConn        func(context.Context) (*quic.Conn, error)
}

// Close implements common.Closable.
func (s *QUICNameServer) Close() error {
	s.Lock()
	alreadyClosed := s.closed
	s.closed = true
	if !alreadyClosed && s.closeCh != nil {
		close(s.closeCh)
	}
	state := s.connection
	s.connection = nil
	s.Unlock()
	if state != nil && state.conn != nil {
		_ = state.conn.CloseWithError(0, "")
	}
	return s.cacheController.Close()
}

// NewQUICNameServer creates DNS-over-QUIC client object for local resolving
func NewQUICNameServer(url *url.URL, disableCache bool, serveStale bool, serveExpiredTTL uint32, clientIP net.IP) (*QUICNameServer, error) {
	var err error
	port := net.Port(853)
	if url.Port() != "" {
		port, err = net.PortFromString(url.Port())
		if err != nil {
			return nil, err
		}
	}
	dest := net.UDPDestination(net.ParseAddress(url.Hostname()), port)

	s := &QUICNameServer{
		cacheController: NewCacheController(url.String(), disableCache, serveStale, serveExpiredTTL),
		destination:     &dest,
		closeCh:         make(chan struct{}),
		clientIP:        clientIP,
	}

	errors.LogInfo(context.Background(), "DNS: created Local DNS-over-QUIC client for ", url.String())
	return s, nil
}

// Name implements Server.
func (s *QUICNameServer) Name() string {
	return s.cacheController.name
}

// IsDisableCache implements Server.
func (s *QUICNameServer) IsDisableCache() bool {
	return s.cacheController.disableCache
}

func (s *QUICNameServer) newReqID() uint16 {
	return 0
}

// getCacheController implements CachedNameServer.
func (s *QUICNameServer) getCacheController() *CacheController { return s.cacheController }

// sendQuery implements CachedNameServer.
func (s *QUICNameServer) sendQuery(ctx context.Context, failures queryErrors, fqdn string, option dns_feature.IPOption) {
	errors.LogInfo(ctx, s.Name(), " querying: ", fqdn)

	reqs, err := buildReqMsgs(fqdn, option, s.newReqID, genEDNS0Options(s.clientIP, 0))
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
				Protocol:       "quic",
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

			qstate, conn, err := s.openStream(dnsCtx, r.start)
			if err != nil {
				errors.LogErrorInner(ctx, err, "failed to open quic connection")
				failures.report(r, err)
				return
			}
			streamStart := time.Now()
			stopClose := context.AfterFunc(dnsCtx, func() {
				conn.CancelRead(0)
				conn.CancelWrite(0)
			})
			defer func() {
				if stopClose() {
					conn.CancelRead(0)
					_ = conn.Close()
				}
			}()

			_, err = conn.Write(dnsReqBuf.Bytes())
			if err != nil {
				s.maybeEvictOnTimeout(qstate, dnsCtx, streamStart, true)
				errors.LogErrorInner(ctx, err, "failed to send query")
				failures.report(r, err)
				return
			}

			_ = conn.Close()

			respBuf := buf.New()
			defer respBuf.Release()
			if _, err = respBuf.ReadFullFrom(conn, 2); err != nil {
				s.maybeEvictOnTimeout(qstate, dnsCtx, streamStart, false)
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
				err = errors.New("empty DNS over QUIC response")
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
				s.maybeEvictOnTimeout(qstate, dnsCtx, streamStart, false)
				errors.LogErrorInner(ctx, err, "failed to read response body")
				failures.report(r, err)
				return
			}

			rec, err := parseResponse(bodyBuf.Bytes())
			if err != nil {
				errors.LogErrorInner(ctx, err, "failed to handle response")
				failures.report(r, err)
				return
			}
			if qstate != nil {
				qstate.lastReply.Store(time.Now().UnixNano())
				qstate.consecutiveTimeouts.Store(0)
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

// QueryIP implements Server.
func (s *QUICNameServer) QueryIP(ctx context.Context, domain string, option dns_feature.IPOption) ([]net.IP, uint32, error) {
	return queryIP(ctx, s, domain, option)
}

func isActive(s *quic.Conn) bool {
	select {
	case <-s.Context().Done():
		return false
	default:
		return true
	}
}

func (s *QUICNameServer) getConnection(ctx context.Context) (*quicConnState, error) {
	for {
		s.Lock()
		if s.closed {
			s.Unlock()
			return nil, context.Canceled
		}
		currentGen := internet.DialerInterfaceGeneration()
		if s.connection != nil && s.connection.conn != nil && isActive(s.connection.conn) && s.connection.ifaceGen == currentGen {
			state := s.connection
			s.Unlock()
			return state, nil
		}
		stale := s.connection
		s.connection = nil
		if s.dialing != nil {
			call := s.dialing
			s.Unlock()
			if stale != nil && stale.conn != nil {
				_ = stale.conn.CloseWithError(0, "")
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-call.done:
				if call.err != nil {
					// Only retry if the elected dialer aborted due to its own caller's context
					// (while this caller is still live); share upstream errors so
					// concurrent queries do not trigger a 2*N serial handshake storm.
					if call.callerCanceled && ctx.Err() == nil {
						continue
					}
					return nil, call.err
				}
				continue
			}
		}
		dialCtx, cancel := context.WithCancel(ctx)
		call := &quicDialCall{
			done: make(chan struct{}),
		}
		s.dialing = call
		closeCh := s.closeCh
		dialFn := s.dialConn
		if dialFn == nil {
			dialFn = s.openConnection
		}
		s.Unlock()
		if stale != nil && stale.conn != nil {
			_ = stale.conn.CloseWithError(0, "")
		}

		if closeCh != nil {
			go func() {
				select {
				case <-closeCh:
					cancel()
				case <-dialCtx.Done():
				}
			}()
		}

		dialGen := internet.DialerInterfaceGeneration()
		conn, err := dialFn(dialCtx)
		if err != nil && dialCtx.Err() == nil {
			dialGen = internet.DialerInterfaceGeneration()
			// Retry once for transient QUIC handshake drops while still active.
			conn, err = dialFn(dialCtx)
		}
		callerCanceled := ctx.Err() != nil
		cancel()

		s.Lock()
		if err != nil {
			if s.closed {
				call.err = context.Canceled
			} else {
				call.err = err
				call.callerCanceled = callerCanceled
			}
			s.dialing = nil
			close(call.done)
			retErr := call.err
			s.Unlock()
			return nil, retErr
		}
		if s.closed {
			call.err = context.Canceled
			s.dialing = nil
			close(call.done)
			s.Unlock()
			_ = conn.CloseWithError(0, "")
			return nil, context.Canceled
		}
		if dialGen != internet.DialerInterfaceGeneration() && ctx.Err() == nil {
			// Interface switched mid-handshake: close stale connection and retry cleanly.
			s.dialing = nil
			close(call.done)
			s.Unlock()
			_ = conn.CloseWithError(0, "")
			continue
		}
		state := &quicConnState{
			conn:     conn,
			ifaceGen: dialGen,
		}
		prev := s.connection
		s.connection = state
		call.conn = conn
		s.dialing = nil
		close(call.done)
		s.Unlock()
		if prev != nil && prev.conn != nil {
			_ = prev.conn.CloseWithError(0, "")
		}
		return state, nil
	}
}

func (s *QUICNameServer) evictConnection(state *quicConnState) {
	if state == nil || state.conn == nil {
		return
	}
	s.Lock()
	if s.connection == state {
		s.connection = nil
	}
	s.Unlock()
	_ = state.conn.CloseWithError(0, "")
}

func (s *QUICNameServer) maybeEvictOnTimeout(state *quicConnState, dnsCtx context.Context, start time.Time, streamOpFailed bool) {
	if state == nil || state.conn == nil {
		return
	}
	if streamOpFailed && !isActive(state.conn) {
		s.evictConnection(state)
		return
	}
	if dnsCtx.Err() == nil {
		return
	}
	// If another query received a valid response on this connection after we started,
	// the session is alive (e.g. cancelled by parallelQuery or a single slow domain).
	if lastOK := state.lastReply.Load(); lastOK > 0 && lastOK > start.UnixNano() {
		return
	}
	isTimeout := go_errors.Is(dnsCtx.Err(), context.DeadlineExceeded)
	elapsed := time.Since(start)
	if !isTimeout && elapsed < time.Second {
		return
	}
	timeouts := state.consecutiveTimeouts.Add(1)
	if isTimeout || elapsed >= 3*time.Second || timeouts >= 2 {
		s.evictConnection(state)
	}
}

func (s *QUICNameServer) openConnection(ctx context.Context) (*quic.Conn, error) {
	// Strip caller outbound metadata so another outbound's sendThrough gateway
	// is never pinned onto the shared local DoQ UDP socket.
	dialCtx := session.ContextWithOutbounds(ctx, nil)
	rawConn, err := internet.DialSystem(dialCtx, *s.destination, nil)
	if err != nil {
		return nil, err
	}
	pktConn, udpAddr := internet.PacketConnFromConn(rawConn)
	tr := &quic.Transport{Conn: pktConn}

	tlsConfig := tls.Config{
		ServerName: s.destination.Address.String(),
	}
	quicConfig := &quic.Config{
		HandshakeIdleTimeout: handshakeTimeout,
	}
	conn, err := tr.Dial(ctx, udpAddr, tlsConfig.GetTLSConfig(tls.WithNextProto("http/1.1", http2.NextProtoTLS, NextProtoDQ)), quicConfig)
	log.Record(&log.AccessMessage{
		From:   "DNS",
		To:     s.destination,
		Status: log.AccessAccepted,
		Detour: "local",
	})
	if err != nil {
		_ = pktConn.Close()
		_ = tr.Close()
		return nil, err
	}
	context.AfterFunc(conn.Context(), func() {
		_ = pktConn.Close()
		_ = tr.Close()
	})

	return conn, nil
}

func (s *QUICNameServer) openStream(ctx context.Context, start time.Time) (*quicConnState, *quic.Stream, error) {
	state, err := s.getConnection(ctx)
	if err != nil {
		return nil, nil, err
	}

	// open a new stream
	stream, err := state.conn.OpenStreamSync(ctx)
	if err != nil {
		s.maybeEvictOnTimeout(state, ctx, start, true)
		return nil, nil, err
	}
	return state, stream, nil
}
