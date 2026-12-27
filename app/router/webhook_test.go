package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/xtls/xray-core/common/net"
)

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
				h.Fire(&Context{InboundTag: "in", TargetPort: 443, TargetDomain: "example.com", Network: net.Network_TCP, Protocol: "tls", User: "u@example.com"}, "direct")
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
