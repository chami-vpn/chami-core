package dispatcher

import (
	"context"
	"testing"

	"github.com/xtls/xray-core/app/outbound"
	"github.com/xtls/xray-core/app/router"
	routing_session "github.com/xtls/xray-core/app/router/session"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
)

type udpDefaultManager struct {
	outbound.Manager
	handler outbound.Handler
}

func (m udpDefaultManager) Select([]string) []string            { return nil }
func (m udpDefaultManager) GetDefaultHandler() outbound.Handler { return m.handler }

type udpTestOutbound struct {
	outbound.Handler
	dispatched bool
}

func (h *udpTestOutbound) Tag() string                         { return "default" }
func (h *udpTestOutbound) Dispatch(context.Context, *buf.Link) { h.dispatched = true }

func TestTUNDefaultRouteAndFailure(t *testing.T) {
	for _, tc := range []struct {
		name                                   string
		failed                                 bool
		isTUN, nested, wantDispatch, wantShare bool
	}{
		{"default TUN", false, true, false, true, true},
		{"failed TUN", true, true, false, false, false},
		{"nested default", false, true, true, true, false},
		{"nested failure", true, true, true, false, false},
		{"other inbound", true, false, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := new(udpTestOutbound)
			mgr := udpDefaultManager{handler: h}
			cfg := new(router.Config)
			if tc.failed {
				// Match a real balancer with no candidates. Falling back to the default
				// outbound here would forward a TUN datagram under the wrong policy.
				cfg.BalancingRule = []*router.BalancingRule{{Tag: "empty", Strategy: "roundrobin"}}
				cfg.Rule = []*router.RoutingRule{{
					Networks:  []net.Network{net.Network_UDP},
					TargetTag: &router.RoutingRule_BalancingTag{BalancingTag: "empty"},
				}}
			}
			r := new(router.Router)
			if err := r.Init(t.Context(), cfg, nil, mgr, nil); err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			d := DefaultDispatcher{ohm: mgr, router: r}
			in := &session.Inbound{Name: "tun"}
			if tc.isTUN {
				in.TUNScope = new(byte)
			}
			ctx := session.ContextWithInbound(context.Background(), in)
			dest := net.UDPDestination(net.LocalHostIP, 4242)
			ob := &session.Outbound{Target: dest, FixedUDPRoute: new(byte)}
			if tc.nested {
				ob.Tag = "fallback"
				ob.Name = "loopback"
			}
			ctx = session.ContextWithOutbounds(ctx, []*session.Outbound{ob})
			d.routedDispatch(ctx, new(buf.Link), dest)
			if h.dispatched != tc.wantDispatch || (ob.FixedUDPRoute != nil) != tc.wantShare {
				t.Fatalf("dispatch=%v shared=%v", h.dispatched, ob.FixedUDPRoute != nil)
			}
		})
	}
}

func TestTUNFixedRouteTracksMatchedRule(t *testing.T) {
	cfg := new(router.Config)
	for _, tag := range []string{"a", "b"} {
		cfg.Rule = append(cfg.Rule, &router.RoutingRule{
			InboundTag: []string{tag},
			TargetTag:  &router.RoutingRule_Tag{Tag: "direct"},
		})
	}
	r := new(router.Router)
	if err := r.Init(t.Context(), cfg, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	// Matching the same outbound tag does not make two routing rules equivalent.
	fixed := func(tag string) *byte {
		t.Helper()
		in := &session.Inbound{Name: "tun", Tag: tag}
		ctx := session.ContextWithInbound(t.Context(), in)
		ctx = session.ContextWithOutbounds(ctx, []*session.Outbound{{Target: net.UDPDestination(net.LocalHostIP, 4242)}})
		route, err := r.PickRoute(routing_session.AsRoutingContext(ctx))
		matched, ok := route.(*router.Route)
		if err != nil || !ok || matched.GetOutboundTag() != "direct" || matched.FixedUDPRoute() == nil {
			t.Fatalf("inbound %s: route=%v err=%v", tag, route, err)
		}
		return matched.FixedUDPRoute()
	}
	first := fixed("a")
	if first != fixed("a") || first == fixed("b") {
		t.Fatal("fixed UDP mapping identity must be stable per rule")
	}
}
