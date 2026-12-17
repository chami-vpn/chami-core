package socks

import (
	"context"
	"maps"

	"github.com/xtls/xray-core/app/routing"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/transport/internet/udp"
)

// Each UDP association has one packet reader. Only that reader touches the
// table. Replies run independently and keep their original request header.
const maxAssociationRoutes = 64

type udpRoute struct {
	dispatcher *udp.Dispatcher
	lastUse    uint64
}

type udpRoutes struct {
	dispatcher routing.Dispatcher
	reply      udp.ResponseCallback
	flows      map[net.Destination]*udpRoute
	sequence   uint64
}

func (r *udpRoutes) forDestination(dst net.Destination) *udp.Dispatcher {
	r.sequence++
	if flow := r.flows[dst]; flow != nil {
		flow.lastUse = r.sequence
		return flow.dispatcher
	}
	// Bound resources per client. A new destination must never inherit an
	// existing route, even when the table is full.
	if len(r.flows) >= maxAssociationRoutes {
		var oldest net.Destination
		var victim *udpRoute
		for dest, flow := range r.flows {
			if victim == nil || flow.lastUse < victim.lastUse {
				oldest, victim = dest, flow
			}
		}
		delete(r.flows, oldest)
		victim.dispatcher.RemoveRay()
	}
	d := udp.NewDispatcher(r.dispatcher, r.reply)
	r.flows[dst] = &udpRoute{dispatcher: d, lastUse: r.sequence}
	return d
}

func (r *udpRoutes) close() {
	for _, flow := range r.flows {
		flow.dispatcher.RemoveRay()
	}
}

// Dispatch and sniffing mutate session metadata. Give every new route
// its own copy, including when a previously idle route is reopened.
type isolatedDispatcher struct{ routing.Dispatcher }

func (d isolatedDispatcher) Dispatch(ctx context.Context, dst net.Destination) (*buf.Link, error) {
	if in := session.InboundFromContext(ctx); in != nil {
		clone := *in
		ctx = session.ContextWithInbound(ctx, &clone)
	}
	if c := session.ContentFromContext(ctx); c != nil {
		clone := *c
		clone.Attributes = maps.Clone(c.Attributes)
		ctx = session.ContextWithContent(ctx, &clone)
	}
	if out := session.OutboundsFromContext(ctx); len(out) > 0 {
		cloned := make([]*session.Outbound, len(out))
		for i, item := range out {
			if item != nil {
				v := *item
				cloned[i] = &v
			}
		}
		ctx = session.ContextWithOutbounds(ctx, cloned)
	}
	return d.Dispatcher.Dispatch(ctx, dst)
}
