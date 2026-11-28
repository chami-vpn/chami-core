package splithttp

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/testing/servers/tcp"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/stat"
)

// Closing one outbound must not disturb another outbound using the same endpoint.
func TestDialerCacheLifetime(t *testing.T) {
	ctx := context.Background()
	settings := func() *internet.MemoryStreamConfig {
		return &internet.MemoryStreamConfig{ProtocolSettings: &Config{Mode: "packet-up"}}
	}
	ln, err := ListenXH(ctx, net.LocalHostIP, tcp.PickPort(), settings(), func(c stat.Connection) {
		go func() {
			defer c.Close()
			_, _ = io.Copy(c, c)
		}()
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	dest := net.TCPDestination(net.LocalHostIP, net.Port(ln.Addr().(*net.TCPAddr).Port))
	live := settings()
	defer live.Close()
	conn, err := Dial(ctx, dest, live)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	checkEcho := func(c stat.Connection) {
		t.Helper()
		if _, err := c.Write([]byte("test")); err != nil {
			t.Fatal(err)
		}
		var p [4]byte
		if _, err := io.ReadFull(c, p[:]); err != nil || string(p[:]) != "test" {
			t.Fatalf("echo %q, err %v", p, err)
		}
	}
	checkEcho(conn)
	retiring := settings()
	old, err := Dial(ctx, dest, retiring)
	if err != nil {
		t.Fatal(err)
	}
	checkEcho(old)
	old.Close()
	state, err := retiring.DialerState(newDialerCache)
	if err != nil {
		t.Fatal(err)
	}
	cache := state.(*dialerCache)
	if err := retiring.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cache.getHTTPClient(ctx, dest, retiring); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("late pool lookup: %v", err)
	}
	if _, err := Dial(ctx, dest, retiring); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("dial after close: %v", err)
	}
	checkEcho(conn)
}
