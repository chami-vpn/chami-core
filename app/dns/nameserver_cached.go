package dns

import (
	"context"
	go_errors "errors"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/xtls/xray-core/app/dns/types"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/log"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/signal/pubsub"
)

type CachedNameserver interface {
	getCacheController() *CacheController

	sendQuery(ctx context.Context, failures queryErrors, fqdn string, option dns.IPOption)
}

// queryIP is called from dns.Server->queryIPTimeout
func queryIP(ctx context.Context, s CachedNameserver, domain string, option dns.IPOption) ([]net.IP, uint32, error) {
	fqdn := Fqdn(domain)

	cache := s.getCacheController()
	if !cache.disableCache {
		if rec := cache.findRecords(fqdn); rec != nil {
			ips, ttl, err := merge(option, rec.A, rec.AAAA)
			if !go_errors.Is(err, errRecordNotFound) {
				if ttl > 0 {
					errors.LogDebugInner(ctx, err, cache.name, " cache HIT ", fqdn, " -> ", ips)
					log.Record(&log.DNSLog{Server: cache.name, Domain: fqdn, Result: ips, Status: log.DNSCacheHit, Elapsed: 0, Error: err})
					return ips, uint32(ttl), err
				}
				if option.IPv4Enable && option.IPv6Enable && len(ips) > 0 {
					if remaining, refresh := rec.partialHit(option); remaining > 0 {
						go pull(ctx, s, fqdn, refresh)
						return ips, remaining, nil
					}
				}
				if cache.serveStale && err == nil && (cache.serveExpiredTTL == 0 || cache.serveExpiredTTL < ttl) {
					errors.LogDebugInner(ctx, err, cache.name, " cache OPTIMISTE ", fqdn, " -> ", ips)
					log.Record(&log.DNSLog{Server: cache.name, Domain: fqdn, Result: ips, Status: log.DNSCacheOptimiste, Elapsed: 0, Error: err})
					go pull(ctx, s, fqdn, option)
					return ips, 1, err
				}
			}
		}
	} else {
		errors.LogDebug(ctx, "DNS cache is disabled. Querying IP for ", fqdn, " at ", cache.name)
	}

	return fetch(ctx, s, fqdn, option)
}

// A dual lookup can still use a fresh address when the negative answer
// for the other family expires. Refresh only that family in the background.
func (r *record) partialHit(option dns.IPOption) (uint32, dns.IPOption) {
	positive := r.A
	switch {
	case r.A.isNegative():
		positive = r.AAAA
		option.IPv6Enable = false
	case r.AAAA.isNegative():
		option.IPv4Enable = false
	default:
		return 0, option
	}
	if _, ttl, err := positive.getIPs(); err == nil && ttl > 0 {
		return uint32(ttl), option
	}
	return 0, option
}

func pull(ctx context.Context, s CachedNameserver, fqdn string, option dns.IPOption) {
	// Refresh independently of the expired query, within the DNS server lifetime.
	root := context.WithoutCancel(ctx)
	if _, ok := ctx.Value(dnsKey{}).(*DNS); ok {
		root = toDnsContext(ctx, s.getCacheController().name)
	}
	nctx, cancel := context.WithTimeout(root, 8*time.Second)
	defer cancel()

	fetch(nctx, s, fqdn, option)
}

func fetch(ctx context.Context, s CachedNameserver, fqdn string, option dns.IPOption) ([]net.IP, uint32, error) {
	key := fqdn
	switch {
	case option.IPv4Enable && option.IPv6Enable:
		key = key + "46"
	case option.IPv4Enable:
		key = key + "4"
	case option.IPv6Enable:
		key = key + "6"
	}

	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	// Apply the default per caller. A transport deadline inherited from
	// the first caller could abort another caller's longer wait.
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if server, ok := ctx.Value(dnsKey{}).(*DNS); ok {
			defer context.AfterFunc(server.ctx, cancel)()
		}
	}
	cache := s.getCacheController()
	cache.queryMu.Lock()
	if cache.queriesClosed {
		cache.queryMu.Unlock()
		return nil, 0, context.Canceled
	}
	q := cache.queries[key]
	if q == nil {
		// Keep routing metadata, let the last waiter cancel early, and bound
		// the shared lookup so overlapping callers cannot livelock a domain
		// while still honoring per-nameserver timeoutMs > 8s.
		timeout := 8 * time.Second
		if dl, ok := ctx.Deadline(); ok {
			if rem := time.Until(dl); rem > timeout {
				timeout = min(rem, 60*time.Second)
			}
		}
		shared, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		q = &pendingQuery{done: make(chan struct{}), cancel: cancel}
		cache.queries[key] = q
		go func() {
			defer cancel()
			if server, ok := ctx.Value(dnsKey{}).(*DNS); ok {
				defer context.AfterFunc(server.ctx, cancel)()
			}
			q.result = doFetch(shared, s, fqdn, option)
			cache.queryMu.Lock()
			if cache.queries[key] == q {
				delete(cache.queries, key)
			}
			cancel()
			close(q.done)
			cache.queryMu.Unlock()
		}()
	}
	q.waiters++
	cache.queryMu.Unlock()

	select {
	case <-ctx.Done():
		cache.queryMu.Lock()
		q.waiters--
		if q.waiters == 0 && cache.queries[key] == q {
			delete(cache.queries, key)
			q.cancel()
		}
		cache.queryMu.Unlock()
		return nil, 0, ctx.Err()
	case <-q.done:
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		return q.ips, q.ttl, q.error
	}
}

type pendingQuery struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	result
}

type result struct {
	ips []net.IP
	ttl uint32
	error
}

// Transport failures must follow the same family as the response subscription.
// A failure before building the requests applies to every requested family.
type queryErrors struct {
	a, aaaa chan error
}

func (f queryErrors) report(req *dnsRequest, err error) {
	if f.a != nil && (req == nil || req.reqType == dnsmessage.TypeA) {
		f.a <- err
	}
	if f.aaaa != nil && (req == nil || req.reqType == dnsmessage.TypeAAAA) {
		f.aaaa <- err
	}
}

func doFetch(ctx context.Context, s CachedNameserver, fqdn string, option dns.IPOption) result {
	sub4, sub6 := s.getCacheController().registerSubscribers(fqdn, option)
	defer closeSubscribers(sub4, sub6)

	var failures queryErrors
	if sub4 != nil {
		failures.a = make(chan error, 1)
	}
	if sub6 != nil {
		failures.aaaa = make(chan error, 1)
	}
	onEvent := func(sub *pubsub.Subscriber, failed <-chan error) (*IPRecord, error) {
		if sub == nil {
			return nil, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case err := <-failed:
			return nil, err
		case msg := <-sub.Wait():
			sub.Close()
			return msg.(*IPRecord), nil // should panic
		}
	}

	start := time.Now()
	s.sendQuery(ctx, failures, fqdn, option)

	rec4, err4 := onEvent(sub4, failures.a)
	rec6, err6 := onEvent(sub6, failures.aaaa)

	var errs []error
	if err4 != nil {
		errs = append(errs, err4)
	}
	if err6 != nil {
		errs = append(errs, err6)
	}

	ips, ttl, err := merge(option, rec4, rec6, errs...)
	var rTTL uint32
	if ttl > 0 {
		rTTL = uint32(ttl)
	} else if ttl == 0 && go_errors.Is(err, errRecordNotFound) {
		rTTL = 0
	} else { // edge case: where a fast rep's ttl expires during the rtt of a slower, parallel query
		rTTL = 1
	}

	log.Record(&log.DNSLog{Server: s.getCacheController().name, Domain: fqdn, Result: ips, Status: log.DNSQueried, Elapsed: time.Since(start), Error: err})
	return result{ips, rTTL, err}
}

func merge(option dns.IPOption, rec4 *IPRecord, rec6 *IPRecord, errs ...error) ([]net.IP, int32, error) {
	var allIPs []net.IP
	var rTTL int32 = dns.DefaultTTL

	mergeReq := option.IPv4Enable && option.IPv6Enable

	// A missing cache entry still requires a lookup. Only a completed fetch
	// with a transport error can use the other family's answer on its own.
	if mergeReq && len(errs) > 0 {
		if rec4 == nil && rec6 == nil {
			return nil, 0, mergeQueryErrors(errs)
		}
		option.IPv4Enable = rec4 != nil
		option.IPv6Enable = rec6 != nil
	}

	if option.IPv4Enable {
		ips, ttl, err := rec4.getIPs() // it's safe
		if !mergeReq || go_errors.Is(err, errRecordNotFound) {
			return ips, ttl, err
		}
		if ttl < rTTL {
			rTTL = ttl
		}
		if len(ips) > 0 {
			allIPs = append(allIPs, ips...)
		} else {
			errs = append(errs, err)
		}
	}

	if option.IPv6Enable {
		ips, ttl, err := rec6.getIPs() // it's safe
		if !mergeReq || go_errors.Is(err, errRecordNotFound) {
			return ips, ttl, err
		}
		if ttl < rTTL {
			rTTL = ttl
		}
		if len(ips) > 0 {
			allIPs = append(allIPs, ips...)
		} else {
			errs = append(errs, err)
		}
	}

	if len(allIPs) > 0 {
		return allIPs, rTTL, nil
	}
	return nil, rTTL, mergeQueryErrors(errs)
}
