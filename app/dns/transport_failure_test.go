package dns

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apernet/quic-go"
	wire "github.com/miekg/dns"
	dns "github.com/xtls/xray-core/app/dns/types"
	"golang.org/x/net/dns/dnsmessage"
)

func tcpTestResolver(t *testing.T) (*TCPNameServer, <-chan *wire.Conn) {
	t.Helper()
	cache := NewCacheController("local", false, false, 0)
	t.Cleanup(func() { cache.cacheCleanup.Close() })
	peers := make(chan *wire.Conn, 2)
	s := &TCPNameServer{cacheController: cache, dial: func(ctx context.Context) (net.Conn, error) {
		c, p := net.Pipe()
		p.SetDeadline(time.Now().Add(2 * time.Second))
		peers <- &wire.Conn{Conn: p}
		return c, nil
	}}
	return s, peers
}

func nextQuestion(t *testing.T, peers <-chan *wire.Conn) (*wire.Conn, *wire.Msg) {
	t.Helper()
	select {
	case c := <-peers:
		t.Cleanup(func() { c.Close() })
		q, err := c.ReadMsg()
		if err != nil {
			t.Fatal(err)
		}
		return c, q
	case <-time.After(2 * time.Second):
		t.Fatal("no DNS query")
	}
	return nil, nil
}

func TestPartialDNSFailure(t *testing.T) {
	for _, valid := range []uint16{wire.TypeA, wire.TypeAAAA} {
		for _, failFirst := range []bool{false, true} {
			s, peers := tcpTestResolver(t)
			ctx, stop := context.WithTimeout(t.Context(), time.Second)
			done := make(chan result, 1)
			go func() {
				ips, ttl, err := s.QueryIP(ctx, "probe.invalid", dns.IPOption{IPv4Enable: true, IPv6Enable: true})
				done <- result{ips, ttl, err}
			}()
			c, q := nextQuestion(t, peers)
			other, q2 := nextQuestion(t, peers)
			if q.Question[0].Qtype != valid {
				c, other = other, c
				q = q2
			}
			h := wire.RR_Header{Name: q.Question[0].Name, Rrtype: valid, Class: wire.ClassINET, Ttl: 60}
			reply := new(wire.Msg).SetReply(q)
			ip := net.ParseIP("192.0.2.7")
			if valid == wire.TypeA {
				reply.Answer = []wire.RR{&wire.A{Hdr: h, A: ip}}
			} else {
				ip = net.ParseIP("2001:db8::7")
				reply.Answer = []wire.RR{&wire.AAAA{Hdr: h, AAAA: ip}}
			}
			if failFirst {
				other.Close()
			}
			if err := c.WriteMsg(reply); err != nil {
				stop()
				t.Fatal(err)
			}
			if !failFirst {
				other.Close()
			}
			got := <-done
			stop()
			if got.error != nil || len(got.ips) != 1 || !got.ips[0].Equal(ip) || got.ttl == 0 || got.ttl > 60 {
				t.Errorf("valid=%v failure first=%v: %+v", valid, failFirst, got)
			}
		}
	}
}

func TestTCPLastWaiterClosesSocket(t *testing.T) {
	s, peers := tcpTestResolver(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, _, e := s.QueryIP(ctx, "cancel.invalid", dns.IPOption{IPv4Enable: true}); done <- e }()
	peer, _ := nextQuestion(t, peers)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	peer.SetReadDeadline(time.Now().Add(time.Second))
	if _, e := peer.Read(make([]byte, 1)); !errors.Is(e, io.EOF) {
		t.Fatalf("DNS socket still open: %v", e)
	}
}

func TestTCPTruncatedReplyRejected(t *testing.T) {
	cache := NewCacheController("local", false, false, 0)
	defer cache.cacheCleanup.Close()
	s := &TCPNameServer{cacheController: cache, dial: func(ctx context.Context) (net.Conn, error) {
		c, p := net.Pipe()
		go func() {
			defer p.Close()
			p.SetDeadline(time.Now().Add(2 * time.Second))
			wc := &wire.Conn{Conn: p}
			q, err := wc.ReadMsg()
			if err != nil {
				return
			}
			reply := new(wire.Msg).SetReply(q)
			packed, err := reply.Pack()
			if err != nil {
				return
			}
			// Advertise a longer body than we send, then close mid-payload.
			var hdr [2]byte
			binary.BigEndian.PutUint16(hdr[:], uint16(len(packed)+40))
			_, _ = p.Write(hdr[:])
			_, _ = p.Write(packed)
		}()
		return c, nil
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, _, err := s.QueryIP(ctx, "truncated.invalid", dns.IPOption{IPv4Enable: true}); err == nil || errors.Is(err, dns.ErrEmptyResponse) {
		t.Fatalf("truncated TCP reply was not rejected as transport error: %v", err)
	}
	if rec := cache.findRecords("truncated.invalid."); rec != nil {
		t.Fatalf("truncated TCP reply polluted cache: %+v", rec)
	}
}

func TestSERVFAILNotCached(t *testing.T) {
	for _, code := range []dnsmessage.RCode{dnsmessage.RCodeServerFailure, dnsmessage.RCodeRefused, dnsmessage.RCodeFormatError} {
		m := negativeReply(code, 0, 0, false)
		rec := parseTestReply(t, m)
		if _, ttl, err := rec.getIPs(); ttl > 0 || dns.RCodeFromError(err) != uint16(code) {
			t.Fatalf("%s cached with ttl=%d err=%v", code, ttl, err)
		}
		cache := NewCacheController("test", false, false, 0)
		defer cache.cacheCleanup.Close()
		cache.updateRecord(&dnsRequest{domain: "fail.example.", reqType: dnsmessage.TypeA, start: time.Now()}, rec)
		if stored := cache.findRecords("fail.example."); stored != nil {
			t.Fatalf("%s retained in cache: %+v", code, stored)
		}
	}
}

func TestSharedQueryBoundedTimeout(t *testing.T) {
	cache := NewCacheController("local", false, false, 0)
	defer cache.cacheCleanup.Close()
	r := &waitingResolver{cache: cache, started: make(chan context.Context, 1)}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, _, err := queryIP(ctx, r, "bounded.invalid", dns.IPOption{IPv4Enable: true})
		done <- err
	}()
	upstream := <-r.started
	deadline, ok := upstream.Deadline()
	if !ok || time.Until(deadline) > 10*time.Second {
		t.Fatalf("shared query context missing bounded deadline: ok=%v until=%v", ok, time.Until(deadline))
	}
	cancel()
	<-done
}

func TestSharedQueryRespectsLongerDeadlineAndCaps(t *testing.T) {
	t.Run("honors_20s", func(t *testing.T) {
		cache := NewCacheController("local", false, false, 0)
		defer cache.cacheCleanup.Close()
		r := &waitingResolver{cache: cache, started: make(chan context.Context, 1)}
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		done := make(chan error, 1)
		go func() {
			_, _, err := queryIP(ctx, r, "long.invalid", dns.IPOption{IPv4Enable: true})
			done <- err
		}()
		upstream := <-r.started
		deadline, ok := upstream.Deadline()
		rem := time.Until(deadline)
		if !ok || rem < 15*time.Second || rem > 21*time.Second {
			t.Fatalf("shared query deadline = %v (ok=%v), want ~20s", rem, ok)
		}
		cancel()
		<-done
	})

	t.Run("caps_at_60s", func(t *testing.T) {
		cache := NewCacheController("local", false, false, 0)
		defer cache.cacheCleanup.Close()
		r := &waitingResolver{cache: cache, started: make(chan context.Context, 1)}
		ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
		done := make(chan error, 1)
		go func() {
			_, _, err := queryIP(ctx, r, "capped.invalid", dns.IPOption{IPv4Enable: true})
			done <- err
		}()
		upstream := <-r.started
		deadline, ok := upstream.Deadline()
		rem := time.Until(deadline)
		if !ok || rem < 50*time.Second || rem > 61*time.Second {
			t.Fatalf("shared query capped deadline = %v (ok=%v), want ~60s", rem, ok)
		}
		cancel()
		<-done
	})
}

func TestSERVFAILDoesNotOverwriteServeStaleOrLeakDualStack(t *testing.T) {
	staleIP := net.ParseIP("192.0.2.55")
	cache := NewCacheController("stale-test", false, true, 0)
	defer cache.cacheCleanup.Close()

	seed := &IPRecord{
		ReqID:  1,
		IP:     []net.IP{staleIP},
		Expire: time.Now().Add(-time.Minute),
	}
	cache.updateRecord(&dnsRequest{domain: "stale.example.", reqType: dnsmessage.TypeA, start: time.Now()}, seed)

	servfail := parseTestReply(t, negativeReply(dnsmessage.RCodeServerFailure, 0, 0, false))
	cache.updateRecord(&dnsRequest{domain: "stale.example.", reqType: dnsmessage.TypeA, start: time.Now()}, servfail)
	stored := cache.findRecords("stale.example.")
	if stored == nil || stored.A == nil || len(stored.A.IP) != 1 || !stored.A.IP[0].Equal(staleIP) {
		t.Fatalf("SERVFAIL overwrote serveStale record: %+v", stored)
	}

	cache.updateRecord(&dnsRequest{domain: "dual.example.", reqType: dnsmessage.TypeA, dualStack: true, start: time.Now()}, servfail)
	if leaked := cache.findRecords("dual.example."); leaked != nil {
		t.Fatalf("SERVFAIL retained under dualStack=true: %+v", leaked)
	}
}

func TestQUICCoalescedDialSharesUpstreamError(t *testing.T) {
	sentinel := errors.New("upstream handshake refused")
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var dialCalls atomic.Int32

	s := &QUICNameServer{
		cacheController: NewCacheController("quic-test", false, false, 0),
		closeCh:         make(chan struct{}),
		dialConn: func(ctx context.Context) (*quic.Conn, error) {
			if dialCalls.Add(1) == 1 {
				started <- struct{}{}
				<-release
			}
			return nil, sentinel
		},
	}
	defer s.Close()

	err1 := make(chan error, 1)
	err2 := make(chan error, 1)
	go func() {
		_, err := s.getConnection(t.Context())
		err1 <- err
	}()
	<-started

	go func() {
		_, err := s.getConnection(t.Context())
		err2 <- err
	}()
	time.Sleep(25 * time.Millisecond)
	close(release)

	e1, e2 := <-err1, <-err2
	if !errors.Is(e1, sentinel) || !errors.Is(e2, sentinel) {
		t.Fatalf("got errors (%v, %v), want both %v", e1, e2, sentinel)
	}
	if got := dialCalls.Load(); got != 2 {
		t.Fatalf("dialCalls = %d, want 2 (1 initial + 1 transient retry, shared with waiter)", got)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDoHOversizedResponseRejected(t *testing.T) {
	s := &DoHNameServer{
		cacheController: NewCacheController("doh-limit", false, false, 0),
		dohURL:          "https://dns.invalid/dns-query",
		httpClient: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(make([]byte, 70000))),
					Header:     make(http.Header),
				}, nil
			}),
		},
	}
	defer s.Close()

	_, err := s.dohHTTPSContext(t.Context(), []byte{0x00, 0x01})
	if err == nil || !strings.Contains(err.Error(), "exceeds 65535 bytes") {
		t.Fatalf("oversized DoH response error = %v, want exceeds 65535 bytes", err)
	}
}
