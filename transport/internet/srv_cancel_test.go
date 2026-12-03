package internet

import (
	"context"
	"errors"
	stdnet "net"
	"sync"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/net"
)

func TestSRVLookupStopsWithDialContext(t *testing.T) {
	original := net.DefaultResolver
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	net.DefaultResolver = &stdnet.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (stdnet.Conn, error) {
		once.Do(func() { close(started) })
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return nil, errors.New("test resolver stopped")
		}
	}}
	defer func() { net.DefaultResolver = original }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		checkAddressPortStrategy(ctx, net.TCPDestination(net.DomainAddress("_svc._tcp.relay.test."), 443),
			&SocketConfig{AddressPortStrategy: AddressPortStrategy_SrvPortOnly})
	}()
	defer func() { close(release); <-finished }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("lookup did not start")
	}
	cancel()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("SRV lookup continued after cancellation")
	}
}
