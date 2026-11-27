package tun

import (
	"testing"
	"time"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
)

// BenchmarkUDPNewSession measures what one new UDP flow costs the
// inbound while it stays open: QUIC and DNS open many short flows, and each
// one lives until the connection idle timeout.
func BenchmarkUDPNewSession(b *testing.B) {
	u := newUdpConnectionHandler(func(conn net.Conn, dest net.Destination) {}, nil)
	dst := net.UDPDestination(net.ParseAddress("1.1.1.1"), 443)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		src := net.UDPDestination(net.IPAddress([]byte{10, byte(i >> 16), byte(i >> 8), byte(i)}), net.Port(1024+i%60000))
		u.HandlePacket(src, dst, &buf.Buffer{})
	}
}

func TestPacketQueueOrderAndClose(t *testing.T) {
	q := newPacketQueue(udpQueueLimit)
	for i := 0; i < 3; i++ {
		b := buf.New()
		b.WriteByte(byte(i))
		if !q.push(b) {
			t.Fatalf("push %d rejected", i)
		}
	}
	for i := 0; i < 3; i++ {
		b, ok := q.pop()
		if !ok || b.Byte(0) != byte(i) {
			t.Fatalf("pop %d: got %v, %v", i, b, ok)
		}
		b.Release()
	}
	q.close()
	if _, ok := q.pop(); ok {
		t.Fatal("pop after close returned a packet")
	}
	if q.push(&buf.Buffer{}) {
		t.Fatal("push after close accepted")
	}
}

func TestPacketQueueLimit(t *testing.T) {
	q := newPacketQueue(udpQueueLimit)
	for i := 0; i < udpQueueLimit; i++ {
		if !q.push(&buf.Buffer{}) {
			t.Fatalf("push %d rejected below the limit", i)
		}
	}
	if q.push(&buf.Buffer{}) {
		t.Fatal("push above the limit accepted")
	}
}

func TestPacketQueueCloseUnblocksReader(t *testing.T) {
	q := newPacketQueue(udpQueueLimit)
	done := make(chan bool)
	go func() {
		_, ok := q.pop()
		done <- ok
	}()
	q.close()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("blocked pop returned a packet after close")
		}
	case <-time.After(time.Second):
		t.Fatal("close did not wake the reader")
	}
}

func TestPacketQueueDropsDrainedStorage(t *testing.T) {
	q := newPacketQueue(udpQueueLimit)
	for i := 0; i < 100; i++ {
		q.push(&buf.Buffer{})
	}
	for i := 0; i < 100; i++ {
		q.pop()
	}
	if q.items != nil {
		t.Fatalf("drained queue still holds %d slots", cap(q.items))
	}
}

func TestTUNDestinationFlows(t *testing.T) {
	src := net.UDPDestination(net.LocalHostIP, 17000)
	first := net.UDPDestination(net.LocalHostIP, 8001)
	second := net.UDPDestination(net.LocalHostIP, 8002)
	for _, isolated := range []bool{true, false} {
		u := newUdpConnectionHandler(func(net.Conn, net.Destination) {}, nil)
		u.routeByDestination = isolated
		for _, dst := range []net.Destination{first, second, first} {
			u.HandlePacket(src, dst, buf.New())
		}
		a := u.udpConns[u.flowKey(src, first)]
		b := u.udpConns[u.flowKey(src, second)]
		if a == nil || b == nil || (a != b) != isolated {
			t.Fatalf("unexpected flow ownership, isolated=%v", isolated)
		}
		if isolated {
			if len(a.queue.items) != 2 || len(b.queue.items) != 1 {
				t.Fatal("wrong packet distribution")
			}
			a.Close()
			u.HandlePacket(src, first, buf.New())
			a.Close()
			if u.udpConns[u.flowKey(src, first)] == nil {
				t.Fatal("stale close removed replacement")
			}
		}
		u.close()
		u.HandlePacket(src, first, buf.New())
		if len(u.udpConns) != 0 || u.queuedBytes.Load() != 0 {
			t.Fatal("closed TUN retained packets")
		}
	}
}

func TestTUNFlowBudgets(t *testing.T) {
	u := newUdpConnectionHandler(func(net.Conn, net.Destination) {}, nil)
	u.routeByDestination = true
	defer u.close()
	for i := 0; i < maxUDPFlows/maxUDPFlowsPerSource+1; i++ {
		src := net.UDPDestination(net.LocalHostIP, net.Port(20000+i))
		for j := 0; j <= maxUDPFlowsPerSource; j++ {
			u.HandlePacket(src, net.UDPDestination(net.LocalHostIP, net.Port(30000+j)), buf.New())
		}
		if u.flowsBySource[src] > maxUDPFlowsPerSource {
			t.Fatal("exceeded per-source budget")
		}
	}
	if len(u.udpConns) != maxUDPFlows {
		t.Fatalf("flow count: %d", len(u.udpConns))
	}
	for _, c := range u.udpConns {
		for i := 0; i < 8; i++ {
			u.HandlePacket(c.src, c.dst, buf.New())
		}
	}
	if bytes := u.queuedBytes.Load(); bytes != maxQueuedUDPBytes {
		t.Fatalf("unexpected queue budget %d", bytes)
	}
}
