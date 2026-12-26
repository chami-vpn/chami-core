package internet_test

import (
	"context"
	"strings"
	"syscall"
	"testing"

	"github.com/google/go-cmp/cmp"
	dns "github.com/xtls/xray-core/app/dns/types"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/testing/servers/tcp"
	. "github.com/xtls/xray-core/transport/internet"
)

func TestDialWithLocalAddr(t *testing.T) {
	server := &tcp.Server{}
	dest, err := server.Start()
	common.Must(err)
	defer server.Close()

	conn, err := DialSystem(context.Background(), net.TCPDestination(net.LocalHostIP, dest.Port), nil)
	common.Must(err)
	if r := cmp.Diff(conn.RemoteAddr().String(), "127.0.0.1:"+dest.Port.String()); r != "" {
		t.Error(r)
	}
	conn.Close()
}

type stubDNSClient struct {
	ip net.IP
}

func (s *stubDNSClient) LookupIP(_ context.Context, _ string, _ dns.IPOption) ([]net.IP, uint32, error) {
	return []net.IP{s.ip}, 60, nil
}

func TestSystemDialerDepsLIFORestore(t *testing.T) {
	dnsA := &stubDNSClient{ip: net.ParseIP("192.0.2.10")}
	dnsB := &stubDNSClient{ip: net.ParseIP("192.0.2.20")}
	t.Cleanup(func() {
		ResetSystemDialer(dnsB, nil)
		ResetSystemDialer(dnsA, nil)
	})

	InitSystemDialer(dnsA, nil)
	InitSystemDialer(dnsB, nil)

	ips, err := LookupForIP(t.Context(), "example.invalid", DomainStrategy_USE_IP4, nil)
	if err != nil || len(ips) != 1 || !ips[0].Equal(dnsB.ip) {
		t.Fatalf("got (%v, %v), want %v", ips, err, dnsB.ip)
	}

	ResetSystemDialer(dnsB, nil)
	ips, err = LookupForIP(t.Context(), "example.invalid", DomainStrategy_USE_IP4, nil)
	if err != nil || len(ips) != 1 || !ips[0].Equal(dnsA.ip) {
		t.Fatalf("after restoring A got (%v, %v), want %v", ips, err, dnsA.ip)
	}

	ResetSystemDialer(dnsA, nil)
	if _, err := LookupForIP(t.Context(), "example.invalid", DomainStrategy_USE_IP4, nil); err == nil {
		t.Fatal("expected error after resetting last DNS client")
	}
}

func TestDialerControllerCleanupPreservesExportedControllers(t *testing.T) {
	ControllersLock.Lock()
	orig := append([]func(network, address string, c syscall.RawConn) error(nil), Controllers...)
	Controllers = nil
	ControllersLock.Unlock()
	t.Cleanup(func() {
		ControllersLock.Lock()
		Controllers = orig
		ControllersLock.Unlock()
	})

	directCalled := false
	managedCalled := false
	directCtl := func(network, address string, c syscall.RawConn) error {
		directCalled = true
		return nil
	}
	managedCtl := func(network, address string, c syscall.RawConn) error {
		managedCalled = true
		return nil
	}

	ControllersLock.Lock()
	Controllers = append(Controllers, directCtl)
	ControllersLock.Unlock()

	unregister, err := RegisterDialerControllerWithCleanup(managedCtl)
	if err != nil {
		t.Fatalf("RegisterDialerControllerWithCleanup failed: %v", err)
	}
	if !HasControllers() {
		t.Fatal("HasControllers() = false, want true")
	}
	if got := len(SnapshotControllers()); got != 2 {
		t.Fatalf("len(SnapshotControllers()) = %d, want 2", got)
	}

	unregister()

	if !HasControllers() {
		t.Fatal("HasControllers() = false after unregister, want true for exported controller")
	}
	snapped := SnapshotControllers()
	if len(snapped) != 1 {
		t.Fatalf("len(SnapshotControllers()) after unregister = %d, want 1", len(snapped))
	}
	if err := snapped[0]("tcp", "127.0.0.1:443", nil); err != nil {
		t.Fatalf("remaining controller failed: %v", err)
	}
	if !directCalled || managedCalled {
		t.Fatalf("directCalled=%v managedCalled=%v, want true/false", directCalled, managedCalled)
	}
}

func TestDialSystemRejectsDialerProxyCycleAndDepth(t *testing.T) {
	dest := net.TCPDestination(net.LocalHostIP, 443)

	cycleCtx := session.ContextWithOutbounds(t.Context(), []*session.Outbound{{Tag: "proxy-a"}})
	_, err := DialSystem(cycleCtx, dest, &SocketConfig{DialerProxy: "proxy-a"})
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected dialerProxy cycle error, got: %v", err)
	}

	deep := make([]*session.Outbound, 9)
	for i := range deep {
		deep[i] = &session.Outbound{Tag: "hop-" + string(rune('a'+i))}
	}
	depthCtx := session.ContextWithOutbounds(t.Context(), deep)
	_, err = DialSystem(depthCtx, dest, &SocketConfig{DialerProxy: "hop-z"})
	if err == nil || !strings.Contains(err.Error(), "depth") {
		t.Fatalf("expected dialerProxy depth error, got: %v", err)
	}
}
