package tun

import (
	"testing"
	"time"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
)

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

// A closing stack must end its UDP flows: the dispatch reading a flow gets EOF and returns, instead of
// waiting on the queue forever and keeping its outbound alive past the instance; a packet that arrives
// afterwards opens no flow.
func TestUDPHandlerCloseAllEndsFlows(t *testing.T) {
	done := make(chan struct{}, 2)
	handler := newUdpConnectionHandler(func(conn net.Conn, dest net.Destination) {
		b := make([]byte, 2048)
		for {
			if _, err := conn.Read(b); err != nil {
				done <- struct{}{}
				return
			}
		}
	}, func(data []byte, src net.Destination, dst net.Destination) error { return nil })
	dst := net.UDPDestination(net.IPAddress([]byte{10, 6, 0, 2}), 53)
	for _, port := range []net.Port{40000, 40001} {
		src := net.UDPDestination(net.IPAddress([]byte{10, 255, 0, 2}), port)
		handler.HandlePacket(src, dst, buf.FromBytes([]byte("query")))
	}
	handler.close()
	for i := 0; i < 2; i++ {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("flow %d still running after close", i)
		}
	}
	handler.HandlePacket(net.UDPDestination(net.IPAddress([]byte{10, 255, 0, 2}), 40002), dst, buf.FromBytes([]byte("late")))
	handler.RLock()
	n := len(handler.udpConns)
	handler.RUnlock()
	if n != 0 {
		t.Fatalf("%d flows in the table after close", n)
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

func TestTUNSingleFlowCannotStarveAndEvictsLRU(t *testing.T) {
	spawnedCh := make(chan net.Destination, 128)
	u := newUdpConnectionHandler(func(_ net.Conn, dst net.Destination) {
		spawnedCh <- dst
	}, nil)
	u.routeByDestination = true
	defer u.close()

	// A single stalled flow must be capped at maxUDPQueuePerFlow so it cannot
	// exhaust maxQueuedUDPBytes and starve other UDP/DNS flows.
	src1 := net.UDPDestination(net.LocalHostIP, 21000)
	dst1 := net.UDPDestination(net.LocalHostIP, 31000)
	for i := 0; i < 512; i++ {
		u.HandlePacket(src1, dst1, buf.New())
	}
	if got := u.queuedBytes.Load(); got != int64(maxUDPQueuePerFlow)*buf.Size {
		t.Fatalf("single flow queued %d bytes, want %d", got, int64(maxUDPQueuePerFlow)*buf.Size)
	}

	// Exceeding maxUDPFlowsPerSource must evict the LRU flow rather than tail-dropping new peers.
	for j := 1; j <= maxUDPFlowsPerSource; j++ {
		u.HandlePacket(src1, net.UDPDestination(net.LocalHostIP, net.Port(31000+j)), buf.New())
	}
	newest := net.UDPDestination(net.LocalHostIP, net.Port(31000+maxUDPFlowsPerSource))
	if u.udpConns[u.flowKey(src1, newest)] == nil {
		t.Fatal("newest flow dropped instead of evicting LRU")
	}
	if u.udpConns[u.flowKey(src1, dst1)] != nil {
		t.Fatal("oldest flow was not evicted")
	}
	if u.flowsBySource[src1] != maxUDPFlowsPerSource {
		t.Fatalf("flowsBySource=%d, want %d", u.flowsBySource[src1], maxUDPFlowsPerSource)
	}
	for range maxUDPFlowsPerSource + 1 {
		<-spawnedCh
	}

	// When the global byte budget is completely saturated, a packet to a brand-new
	// flow must not spawn a phantom connection.
	u.queuedBytes.Store(maxQueuedUDPBytes)
	beforeFlows := len(u.udpConns)
	dnsDst := net.UDPDestination(net.LocalHostIP, 53)
	u.HandlePacket(net.UDPDestination(net.LocalHostIP, 22000), dnsDst, buf.New())
	if len(u.udpConns) != beforeFlows {
		t.Fatalf("saturated byte budget inserted phantom flow: flows %d->%d", beforeFlows, len(u.udpConns))
	}
	select {
	case got := <-spawnedCh:
		t.Fatalf("saturated byte budget spawned phantom handler for %v", got)
	case <-time.After(20 * time.Millisecond):
	}
	u.queuedBytes.Store(0)
}
