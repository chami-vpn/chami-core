package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/xtls/xray-core/common/net"
)

type stubRoutingContext struct{}

func (stubRoutingContext) GetInboundTag() string            { return "in" }
func (stubRoutingContext) GetInboundName() string           { return "tun" }
func (stubRoutingContext) GetInboundLocalIP() net.IP        { return nil }
func (stubRoutingContext) GetInboundLocalPort() net.Port    { return 0 }
func (stubRoutingContext) GetLocalIPs() []net.IP            { return nil }
func (stubRoutingContext) GetLocalPort() net.Port           { return 0 }
func (stubRoutingContext) GetSourceIPs() []net.IP           { return nil }
func (stubRoutingContext) GetSourcePort() net.Port          { return 0 }
func (stubRoutingContext) GetTargetIPs() []net.IP           { return nil }
func (stubRoutingContext) GetTargetPort() net.Port          { return 443 }
func (stubRoutingContext) GetTargetDomain() string          { return "example.com" }
func (stubRoutingContext) GetNetwork() net.Network          { return net.Network_TCP }
func (stubRoutingContext) GetProtocol() string              { return "tls" }
func (stubRoutingContext) GetUser() string                  { return "u@example.com" }
func (stubRoutingContext) GetUserLevel() uint32             { return 0 }
func (stubRoutingContext) GetVlessRoute() net.Port          { return 0 }
func (stubRoutingContext) GetAttributes() map[string]string { return nil }
func (stubRoutingContext) GetSkipDNSResolve() bool          { return false }
func (stubRoutingContext) GetOriginalTargetIP() net.IP      { return nil }
func (stubRoutingContext) GetOriginalTargetPort() net.Port  { return 0 }
func (stubRoutingContext) GetOriginalTargetDomain() string  { return "" }

func TestWebhookNotifierConcurrentFireAndClose(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	h, err := NewWebhookNotifier(context.Background(), &WebhookConfig{Url: srv.URL})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				h.Fire(stubRoutingContext{}, "direct")
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = h.Close()
	}()
	wg.Wait()
	_ = h.Close()
}
