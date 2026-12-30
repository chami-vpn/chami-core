package hysteria

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apernet/quic-go/http3"
	"github.com/xtls/xray-core/common"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol/tls/cert"
	"github.com/xtls/xray-core/transport/internet/stat"
)

// Use real authenticated QUIC sessions but inject the stall signal so this
// test doesn't depend on packet timing or a five-second sleep.
func newRecoveryClient(t *testing.T) (*client, context.Context, *atomic.Bool) {
	t.Helper()
	key, _ := cert.MustGenerate(nil)
	var reject atomic.Bool
	srv := &http3.Server{
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{{
			Certificate: [][]byte{key.Certificate},
			PrivateKey:  common.Must2(x509.ParsePKCS8PrivateKey(key.PrivateKey)),
		}}},
		EnableDatagrams: true,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if reject.Load() {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(StatusAuthOK)
		}),
	}
	pc := common.Must2(net.ListenPacket("udp", "127.0.0.1:0"))
	t.Cleanup(func() { pc.Close() })
	t.Cleanup(func() { srv.Close() })
	go srv.Serve(pc)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	c := &client{
		lock:      make(chan struct{}, 1),
		dest:      xnet.DestinationFromAddr(pc.LocalAddr()),
		config:    &Config{Auth: "fixture"},
		tlsConfig: &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"h3"}},
	}
	t.Cleanup(func() { c.clean(true) })
	return c, ctx, &reject
}

func TestSessionRecovery(t *testing.T) {
	c, ctx, reject := newRecoveryClient(t)
	first := common.Must2(c.tcp(ctx))
	defer first.Close()
	datagram := common.Must2(c.udp(ctx))
	defer datagram.Close()
	old := c.current
	old.stalled.Store(true)
	c.clean(false)
	if c.current != old || old.status() != StatusActive {
		t.Fatal("cleanup aborted an active stream")
	}
	reject.Store(true)
	if _, err := c.tcp(ctx); err == nil {
		t.Fatal("expected authentication failure")
	}
	if c.current != old || old.status() != StatusActive {
		t.Fatal("failed redial lost the original session")
	}
	reject.Store(false)
	old.stalled.Store(true)
	second := common.Must2(c.tcp(ctx))
	defer second.Close()
	next := c.current
	c.clean(false)
	if next == old || c.draining != old || old.status() != StatusActive {
		t.Fatal("original session did not survive redial")
	}
	first.Close()
	first.Close()
	c.clean(false)
	if c.draining != old || old.status() != StatusActive {
		t.Fatal("cleanup aborted the remaining UDP flow")
	}
	datagram.Close()
	c.clean(false)
	if c.draining != nil || old.status() != StatusInactive || next.status() != StatusActive {
		t.Fatal("drain did not release only the old session")
	}
	next.stalled.Store(true)
	third := common.Must2(c.tcp(ctx))
	defer third.Close()
	previous := c.current
	previous.stalled.Store(true)
	fourth := common.Must2(c.tcp(ctx))
	defer fourth.Close()
	last := c.current
	if next.status() != StatusInactive || c.draining != previous || previous.status() != StatusActive || last == previous {
		t.Fatal("repeated redial did not retain exactly the two newest sessions")
	}
	c.clean(true)
	if previous.status() != StatusInactive || last.status() != StatusInactive || c.draining != nil || c.current != nil {
		t.Fatal("shutdown left a session running")
	}
}

func TestSessionRecoveryMixedFlows(t *testing.T) {
	c, ctx, reject := newRecoveryClient(t)
	first := common.Must2(c.tcp(ctx))
	defer first.Close()
	original := c.current
	a := common.Must2(c.udp(ctx))
	b := common.Must2(c.udp(ctx))
	original.markStalled()
	original.markStalled()
	for _, flow := range []*InterConn{a.(*InterConn), b.(*InterConn)} {
		if !flow.closed.Load() {
			t.Fatal("stalled UDP flow still bound")
		}
		if _, err := flow.Read(make([]byte, 16)); err != io.EOF {
			t.Fatalf("read after stall: %v", err)
		}
		if _, err := flow.Write(make([]byte, 16)); err != io.ErrClosedPipe {
			t.Fatalf("write after stall: %v", err)
		}
		flow.Close()
	}
	if _, err := original.udp(); err == nil {
		t.Fatal("stalled session accepted a new datagram flow")
	}
	c.clean(false)
	if original.status() != StatusActive {
		t.Fatal("UDP reset closed TCP")
	}
	second := common.Must2(c.tcp(ctx))
	defer second.Close()
	replacement := c.current
	if replacement == original || c.draining != original {
		t.Fatal("missing replacement")
	}
	// A reply arrived on the original connection before the second outage.
	original.stalled.Store(false)
	replacement.markStalled()
	reject.Store(true)
	resumed := common.Must2(c.udp(ctx))
	defer resumed.Close()
	if c.current != original || c.draining != replacement || original.status() != StatusActive || replacement.status() != StatusActive {
		t.Fatal("failed to reuse recovered session")
	}
	if resumed.(*InterConn).id == a.(*InterConn).id {
		t.Fatal("reused a stale flow ID")
	}
	c.clean(true)
	if original.status() != StatusInactive || replacement.status() != StatusInactive {
		t.Fatal("shutdown left sessions open")
	}
}

func TestCanceledDialOnActiveSession(t *testing.T) {
	c, ctx, _ := newRecoveryClient(t)
	first := common.Must2(c.tcp(ctx))
	defer first.Close()
	active := c.current
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, tc := range []struct {
		name string
		dial func(context.Context) (stat.Connection, error)
	}{{"TCP", c.tcp}, {"UDP", c.udp}} {
		t.Run(tc.name, func(t *testing.T) {
			// Both select cases are ready when the client lock is free.
			for range 40 {
				conn, err := tc.dial(canceled)
				if conn != nil {
					conn.Close()
					t.Fatal("opened a connection after cancellation")
				}
				if err != context.Canceled {
					t.Fatalf("expected cancellation, got %v", err)
				}
			}
			conn, err := tc.dial(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if c.current != active {
				t.Fatal("cancellation displaced the active session")
			}
		})
	}
}
