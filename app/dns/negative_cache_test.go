package dns

import (
	"context"
	"errors"
	"testing"
	"time"

	dns "github.com/xtls/xray-core/app/dns/types"
	"golang.org/x/net/dns/dnsmessage"
)

func negativeReply(code dnsmessage.RCode, ttl, minimum uint32, withSOA bool) dnsmessage.Message {
	zone := dnsmessage.MustNewName("example.")
	m := dnsmessage.Message{
		Header: dnsmessage.Header{Response: true, RCode: code},
		Questions: []dnsmessage.Question{{
			Name: dnsmessage.MustNewName("empty.example."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET,
		}},
	}
	if withSOA {
		m.Authorities = []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: zone, Class: dnsmessage.ClassINET, TTL: ttl},
			Body:   &dnsmessage.SOAResource{NS: zone, MBox: zone, MinTTL: minimum},
		}}
	}
	return m
}

func parseTestReply(t *testing.T, m dnsmessage.Message) *IPRecord {
	t.Helper()
	wire, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	r, err := parseResponse(wire)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestNegativeCacheLifetime(t *testing.T) {
	for _, code := range []dnsmessage.RCode{dnsmessage.RCodeSuccess, dnsmessage.RCodeNameError} {
		for _, tc := range []struct {
			name               string
			soa                bool
			ttl, minimum, want uint32
		}{
			{"missing", false, 0, 0, 0},
			{"minimum", true, 120, 30, 30},
			{"ttl", true, 10, 120, 10},
			{"zeroTTL", true, 0, 60, 0},
			{"zeroMinimum", true, 60, 0, 0},
			{"cap", true, 3600, 7200, dns.DefaultTTL},
		} {
			t.Run(code.String()+"/"+tc.name, func(t *testing.T) {
				m := negativeReply(code, tc.ttl, tc.minimum, tc.soa)
				before := time.Now()
				r := parseTestReply(t, m)
				life := time.Duration(tc.want) * time.Second
				if r.RCode != code || r.Expire.Before(before.Add(life)) || r.Expire.After(time.Now().Add(life)) {
					t.Fatalf("code %s, lifetime %v, want %s for %v", r.RCode, r.Expire.Sub(before), code, life)
				}
			})
		}
	}
}

func TestNegativeCacheAlias(t *testing.T) {
	for _, tc := range []struct {
		soa, truncated bool
		aliasTTL       uint32
		want           int32
	}{
		{false, false, 12, 0},
		{true, false, 12, 12},
		{true, false, 0, 0},
		{true, true, 12, 0},
	} {
		m := negativeReply(dnsmessage.RCodeSuccess, 120, 60, tc.soa)
		m.Truncated = tc.truncated
		m.Answers = []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: m.Questions[0].Name, Class: dnsmessage.ClassINET, TTL: tc.aliasTTL},
			Body:   &dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName("alias.example.")},
		}}
		_, ttl, _ := parseTestReply(t, m).getIPs()
		if ttl != tc.want {
			t.Errorf("%+v: got TTL %d", tc, ttl)
		}
	}
}

type negativeResolver struct {
	cache   *CacheController
	replies []*IPRecord
	calls   int
}

func (r *negativeResolver) getCacheController() *CacheController { return r.cache }

func (r *negativeResolver) sendQuery(_ context.Context, _ queryErrors, domain string, option dns.IPOption) {
	q := dnsmessage.TypeA
	if option.IPv6Enable {
		q = dnsmessage.TypeAAAA
	}
	rep := r.replies[min(r.calls, len(r.replies)-1)]
	r.calls++
	r.cache.updateRecord(&dnsRequest{domain: domain, reqType: q, start: time.Now()}, rep)
}

func addressAnswer(q dnsmessage.Question) dnsmessage.Resource {
	rr := dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, TTL: 60}}
	if q.Type == dnsmessage.TypeAAAA {
		rr.Body = &dnsmessage.AAAAResource{AAAA: [16]byte{0x20, 1, 0xd, 0xb8, 15: 1}}
	} else {
		rr.Body = &dnsmessage.AResource{A: [4]byte{192, 0, 2, 3}}
	}
	return rr
}

func TestNegativeCacheRecovery(t *testing.T) {
	for _, stale := range []bool{false, true} {
		for _, v6 := range []bool{false, true} {
			for _, expired := range []bool{false, true} {
				m := negativeReply(dnsmessage.RCodeSuccess, 30, 60, expired)
				if v6 {
					m.Questions[0].Type = dnsmessage.TypeAAAA
				}
				empty := parseTestReply(t, m)
				if expired {
					empty.Expire = time.Now().Add(-time.Second)
				}
				m.Authorities = nil
				m.Answers = []dnsmessage.Resource{addressAnswer(m.Questions[0])}
				positive := parseTestReply(t, m)
				cache := NewCacheController("test", false, stale, 0)
				defer cache.cacheCleanup.Close()
				r := &negativeResolver{cache: cache, replies: []*IPRecord{empty, positive}}
				opt := dns.IPOption{IPv4Enable: !v6, IPv6Enable: v6}
				for i := 0; i < 3; i++ {
					ips, _, err := queryIP(t.Context(), r, "empty.example", opt)
					if i == 0 {
						if !expired && cache.findRecords("empty.example.") != nil {
							t.Fatal("uncacheable negative retained")
						}
						if !errors.Is(err, dns.ErrEmptyResponse) {
							t.Fatalf("first lookup: %v", err)
						}
						continue
					}
					if err != nil || len(ips) != 1 || !ips[0].Equal(positive.IP[0]) {
						t.Fatalf("lookup %d, stale=%v v6=%v expired=%v: %v %v", i+1, stale, v6, expired, ips, err)
					}
				}
				if r.calls != 2 {
					t.Fatalf("got %d upstream queries, want 2", r.calls)
				}
			}
		}
	}
}

func TestNegativeCacheWithSOA(t *testing.T) {
	for _, code := range []dnsmessage.RCode{dnsmessage.RCodeSuccess, dnsmessage.RCodeNameError} {
		m := negativeReply(code, 90, 60, true)
		zone := dnsmessage.MustNewName("example.")
		ns := dnsmessage.Resource{
			Header: dnsmessage.ResourceHeader{Name: zone, Class: dnsmessage.ClassINET, TTL: 10},
			Body:   &dnsmessage.NSResource{NS: zone},
		}
		m.Authorities = append([]dnsmessage.Resource{ns}, m.Authorities...)
		cache := NewCacheController("test", false, false, 0)
		defer cache.cacheCleanup.Close()
		r := &negativeResolver{cache: cache, replies: []*IPRecord{parseTestReply(t, m)}}
		for i := 0; i < 2; i++ {
			_, ttl, err := queryIP(t.Context(), r, "empty.example", dns.IPOption{IPv4Enable: true})
			if ttl != 60 || err == nil || dns.RCodeFromError(err) != uint16(code) {
				t.Fatalf("lookup %d: TTL %d, error %v, want %s", i+1, ttl, err, code)
			}
		}
		if r.calls != 1 {
			t.Fatalf("got %d upstream queries, want 1", r.calls)
		}
	}
}

type refreshResolver struct {
	cache     *CacheController
	requested chan dns.IPOption
}

func (r *refreshResolver) getCacheController() *CacheController { return r.cache }

func (r *refreshResolver) sendQuery(_ context.Context, errs queryErrors, _ string, option dns.IPOption) {
	r.requested <- option
	errs.report(nil, context.Canceled)
}

func TestNegativeCachePartialHit(t *testing.T) {
	for _, missing4 := range []bool{false, true} {
		for _, emptyFirst := range []bool{false, true} {
			cache := NewCacheController("test", false, false, 0)
			defer cache.cacheCleanup.Close()
			r := &refreshResolver{cache, make(chan dns.IPOption, 1)}
			both := dns.IPOption{IPv4Enable: true, IPv6Enable: true}
			reqs, err := buildReqMsgs("empty.example.", both, func() uint16 { return 1 }, nil)
			if err != nil {
				t.Fatal(err)
			}
			if emptyFirst != missing4 {
				reqs[0], reqs[1] = reqs[1], reqs[0]
			}
			for _, req := range reqs {
				m := negativeReply(dnsmessage.RCodeSuccess, 0, 0, false)
				m.Questions[0].Type = req.reqType
				if (req.reqType == dnsmessage.TypeA) != missing4 {
					m.Answers = []dnsmessage.Resource{addressAnswer(m.Questions[0])}
				}
				cache.updateRecord(req, parseTestReply(t, m))
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			ips, ttl, err := queryIP(ctx, r, "empty.example", both)
			if err != nil || len(ips) != 1 || ttl == 0 {
				t.Fatalf("missing4=%v emptyFirst=%v: %v %d %v", missing4, emptyFirst, ips, ttl, err)
			}
			select {
			case opt := <-r.requested:
				if opt.IPv4Enable != missing4 || opt.IPv6Enable == missing4 {
					t.Fatalf("refresh of wrong family: %+v", opt)
				}
			case <-ctx.Done():
				t.Fatal("no refresh")
			}
		}
	}
}
