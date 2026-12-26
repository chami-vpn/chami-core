package dns

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"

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
