package dns

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	dns "github.com/xtls/xray-core/app/dns/types"
)

type waitingResolver struct {
	cache   *CacheController
	started chan context.Context
}

func (r *waitingResolver) getCacheController() *CacheController { return r.cache }
func (r *waitingResolver) sendQuery(ctx context.Context, _ chan<- error, _ string, _ dns.IPOption) {
	r.started <- ctx
}

func TestQueryWaiters(t *testing.T) {
	for _, mode := range []string{"cancelFirst", "cancelSecond", "cancelBoth", "bothReceive"} {
		t.Run(mode, func(t *testing.T) {
			cache := NewCacheController("local", false, false, 0)
			r := &waitingResolver{cache, make(chan context.Context, 3)}
			ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
			defer stop()
			start := func() (context.CancelFunc, <-chan error) {
				caller, cancel := context.WithCancel(ctx)
				done := make(chan error, 1)
				go func() {
					ips, _, err := queryIP(caller, r, "test.invalid", dns.IPOption{IPv4Enable: true})
					if err == nil && (len(ips) != 1 || !ips[0].Equal(net.IPv4(192, 0, 2, 1))) {
						err = errors.New("wrong DNS result")
					}
					done <- err
				}()
				return cancel, done
			}
			cancel1, first := start()
			defer cancel1()
			var upstream context.Context
			select {
			case upstream = <-r.started:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			cancel2, second := start()
			defer cancel2()
			for {
				cache.queryMu.Lock()
				q := cache.queries["test.invalid.4"]
				joined := q != nil && q.waiters == 2
				cache.queryMu.Unlock()
				if joined {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("queries did not coalesce")
				case <-time.After(time.Millisecond):
				}
			}
			check := func(done <-chan error, want error) {
				t.Helper()
				select {
				case got := <-done:
					if !errors.Is(got, want) {
						t.Fatalf("got %v, want %v", got, want)
					}
				case <-ctx.Done():
					t.Fatal("caller blocked")
				}
			}
			if mode == "cancelFirst" || mode == "cancelBoth" {
				cancel1()
				check(first, context.Canceled)
			}
			if mode == "cancelSecond" || mode == "cancelBoth" {
				cancel2()
				check(second, context.Canceled)
			}
			if mode != "cancelBoth" {
				if upstream.Err() != nil {
					t.Fatal("active waiter lost its query")
				}
				cache.pub.Publish("test.invalid.4", &IPRecord{IP: []net.IP{net.IPv4(192, 0, 2, 1)}, Expire: time.Now().Add(time.Minute)})
				if mode != "cancelFirst" {
					check(first, nil)
				}
				if mode != "cancelSecond" {
					check(second, nil)
				}
			}
			select {
			case <-upstream.Done():
			case <-ctx.Done():
				t.Fatal("query still running")
			}
			if len(r.started) != 0 {
				t.Fatal("duplicate upstream query")
			}
		})
	}
}
