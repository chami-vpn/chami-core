package dispatcher

import (
	"context"
	"errors"
	"testing"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/transport"
)

type failedUDPRouter struct {
	routing.DefaultRouter
	err error
}

func (r failedUDPRouter) PickRoute(routing.Context) (routing.Route, error) { return nil, r.err }

type udpDefaultManager struct {
	outbound.Manager
	handler outbound.Handler
}

func (m udpDefaultManager) GetDefaultHandler() outbound.Handler { return m.handler }

type udpTestOutbound struct {
	outbound.Handler
	dispatched bool
}

func (h *udpTestOutbound) Tag() string                               { return "default" }
func (h *udpTestOutbound) Dispatch(context.Context, *transport.Link) { h.dispatched = true }

func TestTUNDefaultRouteAndFailure(t *testing.T) {
	failed := errors.New("selection failed")
	for _, tc := range []struct {
		name                                   string
		err                                    error
		isTUN, nested, wantDispatch, wantShare bool
	}{
		{"default TUN", common.ErrNoClue, true, false, true, true},
		{"failed TUN", failed, true, false, false, false},
		{"nested default", common.ErrNoClue, true, true, true, false},
		{"nested failure", failed, true, true, false, false},
		{"other inbound", failed, false, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := new(udpTestOutbound)
			d := DefaultDispatcher{ohm: udpDefaultManager{handler: h}, router: failedUDPRouter{err: tc.err}}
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
			d.routedDispatch(ctx, new(transport.Link), dest)
			if h.dispatched != tc.wantDispatch || (ob.FixedUDPRoute != nil) != tc.wantShare {
				t.Fatalf("dispatch=%v shared=%v", h.dispatched, ob.FixedUDPRoute != nil)
			}
		})
	}
}
