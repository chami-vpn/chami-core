package dns

import (
	"context"
	"io"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	dns_feature "github.com/xtls/xray-core/app/dns/types"
	"github.com/xtls/xray-core/app/routing"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol/dns"
	udp_proto "github.com/xtls/xray-core/common/protocol/udp"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/common/task"
	"github.com/xtls/xray-core/transport/internet"
	"golang.org/x/net/dns/dnsmessage"
)

// ClassicNameServer implemented traditional UDP DNS.
type ClassicNameServer struct {
	sync.RWMutex
	closed          bool
	cacheController *CacheController
	address         *net.Destination
	requests        map[uint16]*udpDnsRequest
	udpServer       *routing.UDPDispatcher
	requestsCleanup *task.Periodic
	reqID           uint32
	clientIP        net.IP
}

type udpDnsRequest struct {
	dnsRequest
	ctx      context.Context
	failures queryErrors
}

// NewClassicNameServer creates udp server object for remote resolving.
func NewClassicNameServer(address net.Destination, dispatcher routing.Dispatcher, disableCache bool, serveStale bool, serveExpiredTTL uint32, clientIP net.IP) *ClassicNameServer {
	// default to 53 if unspecific
	if address.Port == 0 {
		address.Port = net.Port(53)
	}

	s := &ClassicNameServer{
		cacheController: NewCacheController(strings.ToUpper(address.String()), disableCache, serveStale, serveExpiredTTL),
		address:         &address,
		requests:        make(map[uint16]*udpDnsRequest),
		clientIP:        clientIP,
	}
	s.requestsCleanup = &task.Periodic{
		Interval: time.Minute,
		Execute:  s.RequestsCleanup,
	}
	s.udpServer = routing.NewUDPDispatcher(dispatcher, s.HandleResponse)

	errors.LogInfo(context.Background(), "DNS: created UDP client initialized for ", address.NetAddr())
	return s
}

// Close implements common.Closable.
func (s *ClassicNameServer) Close() error {
	s.Lock()
	s.closed = true
	s.requests = nil
	cleanupErr := s.requestsCleanup.Close()
	s.Unlock()
	return errors.Combine(s.udpServer.Close(), cleanupErr, s.cacheController.Close())
}

// NewUDPNameServer creates a UDP DNS client from a URL.
func NewUDPNameServer(url *url.URL, dispatcher routing.Dispatcher, local bool, disableCache bool, serveStale bool, serveExpiredTTL uint32, clientIP net.IP) (*ClassicNameServer, error) {
	if url.Hostname() == "" {
		return nil, errors.New("missing UDP nameserver host")
	}
	port := net.Port(53)
	if url.Port() != "" {
		var err error
		if port, err = net.PortFromString(url.Port()); err != nil {
			return nil, err
		}
	}
	if local {
		dispatcher = &localUDPDispatcher{dispatcher}
	}
	s := NewClassicNameServer(net.UDPDestination(net.ParseAddress(url.Hostname()), port), dispatcher, disableCache, serveStale, serveExpiredTTL, clientIP)
	if local {
		s.cacheController.name = "UDPL//" + s.address.NetAddr()
	}
	return s, nil
}

type localUDPDispatcher struct {
	routing.Dispatcher
}

func (*localUDPDispatcher) Dispatch(ctx context.Context, dest net.Destination) (*buf.Link, error) {
	conn, err := internet.DialSystem(session.ContextWithOutbounds(ctx, nil), dest, nil)
	if err != nil {
		return nil, err
	}
	return &buf.Link{
		Reader: &struct {
			buf.Reader
			io.Closer
		}{buf.NewPacketReader(conn), conn},
		Writer: buf.NewWriter(conn),
	}, nil
}

// Name implements Server.
func (s *ClassicNameServer) Name() string {
	return s.cacheController.name
}

// IsDisableCache implements Server.
func (s *ClassicNameServer) IsDisableCache() bool {
	return s.cacheController.disableCache
}

// RequestsCleanup clears expired items from cache
func (s *ClassicNameServer) RequestsCleanup() error {
	now := time.Now()
	s.Lock()
	defer s.Unlock()

	if s.closed || len(s.requests) == 0 {
		return errors.New(s.Name(), " nothing to do. stopping...")
	}

	for id, req := range s.requests {
		if req.expire.Before(now) {
			delete(s.requests, id)
		}
	}

	if len(s.requests) == 0 {
		s.requests = make(map[uint16]*udpDnsRequest)
	}

	return nil
}

// HandleResponse handles udp response packet from remote DNS server.
func (s *ClassicNameServer) HandleResponse(ctx context.Context, packet *udp_proto.Packet) {
	payload := packet.Payload
	ipRec, err := parseResponse(payload.Bytes())
	payload.Release()
	if err != nil {
		errors.LogErrorInner(ctx, err, s.Name(), " fail to parse responded DNS udp")
		return
	}

	s.Lock()
	id := ipRec.ReqID
	req, ok := s.requests[id]
	if ok {
		// remove the pending request
		delete(s.requests, id)
	}
	s.Unlock()
	if !ok {
		errors.LogErrorInner(ctx, err, s.Name(), " cannot find the pending request")
		return
	}

	// if truncated, retry with EDNS0 option(udp payload size: 1350)
	if ipRec.RawHeader.Truncated {
		if req.ctx.Err() != nil {
			return
		}
		// if already has EDNS0 option, no need to retry
		if len(req.msg.Additionals) == 0 {
			// copy necessary meta data from original request
			// and add EDNS0 option
			opt := new(dnsmessage.Resource)
			common.Must(opt.Header.SetEDNS0(1350, 0xfe00, true))
			opt.Body = &dnsmessage.OPTResource{}
			newMsg := *req.msg
			newReq := *req
			newMsg.Additionals = append(newMsg.Additionals, *opt)
			newMsg.ID = s.newReqID()
			newReq.msg = &newMsg
			b, err := dns.PackMessage(newReq.msg)
			if err != nil {
				errors.LogErrorInner(ctx, err, s.Name(), " failed to pack truncated DNS retry")
				newReq.failures.report(&newReq.dnsRequest, err)
				return
			}
			if !s.addPendingRequest(&newReq) {
				b.Release()
				newReq.failures.report(&newReq.dnsRequest, context.Canceled)
				return
			}
			if err := s.udpServer.Dispatch(toDnsContext(newReq.ctx, s.address.String()), *s.address, b); err != nil {
				s.removePendingRequest(&newReq)
				errors.LogErrorInner(ctx, err, s.Name(), " failed to dispatch truncated DNS retry")
				newReq.failures.report(&newReq.dnsRequest, err)
			}
			return
		}
	}

	cache := s.cacheController
	cache.queryMu.Lock()
	defer cache.queryMu.Unlock()
	if req.ctx.Err() == nil {
		cache.updateRecord(&req.dnsRequest, ipRec)
	}
}

func (s *ClassicNameServer) newReqID() uint16 {
	return uint16(atomic.AddUint32(&s.reqID, 1))
}

func (s *ClassicNameServer) addPendingRequest(req *udpDnsRequest) bool {
	s.Lock()
	if s.closed {
		s.Unlock()
		return false
	}
	id := req.msg.ID
	req.expire = time.Now().Add(time.Second * 8)
	s.requests[id] = req
	common.Must(s.requestsCleanup.Start())
	s.Unlock()
	return true
}

func (s *ClassicNameServer) removePendingRequest(req *udpDnsRequest) {
	s.Lock()
	if s.requests[req.msg.ID] == req {
		delete(s.requests, req.msg.ID)
	}
	s.Unlock()
}

// getCacheController implements CachedNameserver.
func (s *ClassicNameServer) getCacheController() *CacheController {
	return s.cacheController
}

// sendQuery implements CachedNameserver.
func (s *ClassicNameServer) sendQuery(ctx context.Context, failures queryErrors, fqdn string, option dns_feature.IPOption) {
	errors.LogInfo(ctx, s.Name(), " querying DNS for: ", fqdn)

	reqs, err := buildReqMsgs(fqdn, option, s.newReqID, genEDNS0Options(s.clientIP, 0))
	if err != nil {
		errors.LogErrorInner(ctx, err, "failed to build dns query for ", fqdn)
		failures.report(nil, err)
		return
	}

	for _, req := range reqs {
		udpReq := &udpDnsRequest{
			dnsRequest: *req,
			ctx:        ctx,
			failures:   failures,
		}
		b, err := dns.PackMessage(req.msg)
		if err != nil {
			errors.LogErrorInner(ctx, err, "failed to pack dns query")
			failures.report(req, err)
			continue
		}
		if !s.addPendingRequest(udpReq) {
			b.Release()
			failures.report(req, context.Canceled)
			continue
		}
		if err := s.udpServer.Dispatch(toDnsContext(ctx, s.address.String()), *s.address, b); err != nil {
			s.removePendingRequest(udpReq)
			errors.LogErrorInner(ctx, err, "failed to dispatch dns query")
			failures.report(req, err)
		}
	}
}

// QueryIP implements Server.
func (s *ClassicNameServer) QueryIP(ctx context.Context, domain string, option dns_feature.IPOption) ([]net.IP, uint32, error) {
	return queryIP(ctx, s, domain, option)
}
