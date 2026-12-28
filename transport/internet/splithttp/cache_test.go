package splithttp

import (
	"context"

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
	ln, err := ListenXH(ctx, net.LocalHostIP, tcp.PickPort(), settings(), func(_ context.Context, c stat.Connection) {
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
	live := testDialer(t, settings())
	defer live.Close()
	conn, err := live.Dial(ctx, dest)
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
	retiring := testDialer(t, settings())
	old, err := retiring.Dial(ctx, dest)
	if err != nil {
		t.Fatal(err)
	}
	checkEcho(old)
	old.Close()
	if err := retiring.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := retiring.getHTTPClient(ctx, dest, retiring.settings, false); err == nil {
		t.Fatalf("late pool lookup: %v", err)
	}
	if _, err := retiring.Dial(ctx, dest); err == nil {
		t.Fatalf("dial after close: %v", err)
	}
	checkEcho(conn)
}

func testDialer(t *testing.T, settings *internet.MemoryStreamConfig) *dialer {
	t.Helper()
	v, err := NewDialer(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	d := v.(*dialer)
	t.Cleanup(func() { d.Close() })
	return d
}
