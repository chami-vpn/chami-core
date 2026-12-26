package freedom

import (
	"errors"
	"net"
	"os"
	"runtime"
	"testing"
	"time"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/transport/internet"
)

func TestTUNSharedMapping(t *testing.T) {
	listen := func(last byte) *net.UDPConn {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, last)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	var pool udpMappings
	in := session.Inbound{Source: xnet.UDPDestination(xnet.LocalHostIP, 4000), TUNScope: new(byte)}
	// Linux routes the entire 127/8 prefix to loopback. Exercise an
	// unsolicited reply from a different IP as well as a different port.
	peerIP := byte(1)
	if runtime.GOOS == "linux" || runtime.GOOS == "android" {
		peerIP = 2
	}
	x, y, z := listen(1), listen(1), listen(peerIP)
	open := func(in session.Inbound, rule *byte, dest *net.UDPConn) (*xnet.PacketConnWrapper, func()) {
		p := &xnet.PacketConnWrapper{PacketConn: listen(1), Dest: dest.LocalAddr()}
		out := session.Outbound{Target: xnet.DestinationFromAddr(dest.LocalAddr()), FixedUDPRoute: rule}
		release := pool.join(p, &in, &out, internet.DialerInterfaceGeneration())
		if release == nil {
			t.Fatal("could not join UDP mapping")
		}
		return p, func() { p.Close(); release() }
	}
	rule := new(byte)
	a, closeA := open(in, rule, x)
	b, closeB := open(in, rule, y)
	if a.LocalAddr().String() != b.LocalAddr().String() {
		t.Fatal("external port changed")
	}
	for _, tc := range []struct {
		in   session.Inbound
		rule *byte
	}{
		{in, new(byte)},
		{session.Inbound{Source: in.Source, TUNScope: new(byte)}, rule},
		{session.Inbound{Source: xnet.UDPDestination(xnet.LocalHostIP, 4001), TUNScope: in.TUNScope}, rule},
	} {
		other, closeOther := open(tc.in, tc.rule, z)
		if other.LocalAddr().String() == a.LocalAddr().String() {
			t.Fatal("unrelated direct mapping reused")
		}
		closeOther()
	}
	closeA()
	if _, err := b.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	var data [16]byte
	y.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, peer, err := y.ReadFromUDP(data[:])
	if err != nil || string(data[:n]) != "hello" {
		t.Fatalf("receiver: %v", err)
	}
	if _, err = z.WriteToUDP([]byte("peer"), peer); err != nil {
		t.Fatal(err)
	}
	b.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, from, err := b.ReadFrom(data[:])
	if err != nil || string(data[:n]) != "peer" || from.String() != z.LocalAddr().String() {
		t.Fatalf("third-party reply: %v %v", from, err)
	}
	closeB()
	if len(pool.entries) != 0 {
		t.Fatal("orphaned UDP mapping")
	}
}

func TestTUNSharedMappingDemuxAndInterfaceGen(t *testing.T) {
	listen := func() *net.UDPConn {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	var pool udpMappings
	in := session.Inbound{Source: xnet.UDPDestination(xnet.LocalHostIP, 4100), TUNScope: new(byte)}
	rule := new(byte)
	peerA, peerB := listen(), listen()
	open := func(dest *net.UDPConn) (*xnet.PacketConnWrapper, func()) {
		p := &xnet.PacketConnWrapper{PacketConn: listen(), Dest: dest.LocalAddr()}
		out := session.Outbound{Target: xnet.DestinationFromAddr(dest.LocalAddr()), FixedUDPRoute: rule}
		release := pool.join(p, &in, &out, internet.DialerInterfaceGeneration())
		if release == nil {
			t.Fatal("could not join UDP mapping")
		}
		return p, func() { p.Close(); release() }
	}
	flowA, closeA := open(peerA)
	defer closeA()
	flowB, closeB := open(peerB)
	defer closeB()

	if _, err := flowB.Write([]byte("pingB")); err != nil {
		t.Fatal(err)
	}
	var buf [32]byte
	peerB.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, srcAddr, err := peerB.ReadFromUDP(buf[:])
	if err != nil || string(buf[:n]) != "pingB" {
		t.Fatalf("peerB read: %v", err)
	}
	// Reply from peerB must go exclusively to flowB and never wake idle flowA.
	if _, err := peerB.WriteToUDP([]byte("pongB"), srcAddr); err != nil {
		t.Fatal(err)
	}
	flowB.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _, err = flowB.ReadFrom(buf[:])
	if err != nil || string(buf[:n]) != "pongB" {
		t.Fatalf("flowB missed its reply: %v", err)
	}
	flowA.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	if _, _, err := flowA.ReadFrom(buf[:]); err == nil {
		t.Fatal("idle flowA received reply belonging to peerB")
	}

	// Interface generation bump must prevent pinning new flows onto the old mapping.
	internet.BumpDialerInterfaceGeneration()
	flowC, closeC := open(peerB)
	defer closeC()
	if flowC.LocalAddr().String() == flowB.LocalAddr().String() {
		t.Fatal("interface change reused stale UDP mapping")
	}

	// Pre-dial interface generation mismatch must decline sharing instead of poisoning the new generation.
	staleGen := internet.DialerInterfaceGeneration()
	internet.BumpDialerInterfaceGeneration()
	p := &xnet.PacketConnWrapper{PacketConn: listen(), Dest: peerB.LocalAddr()}
	out := session.Outbound{Target: xnet.DestinationFromAddr(peerB.LocalAddr()), FixedUDPRoute: rule}
	if rel := pool.join(p, &in, &out, staleGen); rel != nil {
		rel()
		t.Fatal("joined mapping despite interface change during dial")
	}
	_ = p.Close()
}

func TestTUNSharedMappingEvictsDeadEntryAndEpochDeadline(t *testing.T) {
	listen := func() *net.UDPConn {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	var pool udpMappings
	in := session.Inbound{Source: xnet.UDPDestination(xnet.LocalHostIP, 4200), TUNScope: new(byte)}
	rule := new(byte)
	peer := listen()
	sock1 := listen()
	p1 := &xnet.PacketConnWrapper{PacketConn: sock1, Dest: peer.LocalAddr()}
	out := session.Outbound{Target: xnet.DestinationFromAddr(peer.LocalAddr()), FixedUDPRoute: rule}
	rel1 := pool.join(p1, &in, &out, internet.DialerInterfaceGeneration())
	if rel1 == nil {
		t.Fatal("could not join mapping")
	}
	defer func() { _ = p1.Close(); rel1() }()

	// time.Unix(0, 0) is an expired deadline, not cleared.
	if err := p1.SetReadDeadline(time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	var b [8]byte
	if _, _, err := p1.ReadFrom(b[:]); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("expected deadline exceeded for time.Unix(0, 0), got %v", err)
	}
	_ = p1.SetReadDeadline(time.Time{})

	// Force fatal read error on the underlying socket while flow 1 is still attached.
	_ = sock1.Close()
	if _, _, err := p1.ReadFrom(b[:]); err == nil {
		t.Fatal("expected read error after underlying socket closed")
	}

	// A new flow for the same key must NOT reuse the dead entry.
	p2 := &xnet.PacketConnWrapper{PacketConn: listen(), Dest: peer.LocalAddr()}
	rel2 := pool.join(p2, &in, &out, internet.DialerInterfaceGeneration())
	if rel2 == nil {
		t.Fatal("could not join fresh mapping")
	}
	defer func() { _ = p2.Close(); rel2() }()
	if p2.LocalAddr().String() == p1.LocalAddr().String() {
		t.Fatal("reused dead poisoned mapping entry")
	}
	if _, err := p2.Write([]byte("ok")); err != nil {
		t.Fatalf("fresh mapping write failed: %v", err)
	}
}
