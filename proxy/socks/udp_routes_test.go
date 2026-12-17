package socks

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/xtls/xray-core/app/routing"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/pipe"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
)

type routeRecorder struct {
	routing.Dispatcher
	routes   []net.Destination
	contexts []context.Context
}

func (r *routeRecorder) Dispatch(ctx context.Context, d net.Destination) (*buf.Link, error) {
	r.routes = append(r.routes, d)
	r.contexts = append(r.contexts, ctx)
	reader, writer := pipe.New()
	return &buf.Link{Reader: reader, Writer: writer}, nil
}

type socksPackets struct {
	net.Conn
	dests []net.Destination
}

func (p *socksPackets) ReadMultiBuffer() (buf.MultiBuffer, error) {
	if len(p.dests) == 0 {
		return nil, io.EOF
	}
	d := p.dests[0]
	p.dests = p.dests[1:]
	b, err := EncodeUDPPacket(&protocol.RequestHeader{Address: d.Address, Port: d.Port}, []byte("echo"))
	return buf.MultiBuffer{b}, err
}
func (p *socksPackets) Write(b []byte) (int, error) { return len(b), nil }

func TestSOCKSUDPRouteByDestination(t *testing.T) {
	a := net.UDPDestination(net.LocalHostIP, 53)
	for _, b := range []net.Destination{net.UDPDestination(net.LocalHostIP, 443), net.UDPDestination(net.ParseAddress("192.0.2.3"), 53), net.UDPDestination(net.DomainAddress("example.test"), 53)} {
		for _, pair := range [][2]net.Destination{{a, b}, {b, a}} {
			rec := new(routeRecorder)
			ctx := session.ContextWithContent(t.Context(), &session.Content{Attributes: map[string]string{"key": "value"}})
			packets := &socksPackets{dests: []net.Destination{pair[0], pair[1], pair[0]}}
			if err := new(Server).handleUDPPayload(ctx, packets, rec); err != io.EOF {
				t.Fatal(err)
			}
			if len(rec.routes) != 2 || rec.routes[0] != pair[0] || rec.routes[1] != pair[1] {
				t.Fatalf("routes %v, want %v", rec.routes, pair)
			}
			for _, c := range rec.contexts {
				select {
				case <-c.Done():
				case <-time.After(time.Second):
					t.Fatal("flow still active after association close")
				}
			}
			first, second := session.ContentFromContext(rec.contexts[0]), session.ContentFromContext(rec.contexts[1])
			first.SetAttribute("key", "changed")
			if second.Attribute("key") != "value" {
				t.Fatal("shared routing metadata")
			}
		}
	}
}

func TestSOCKSUDPRouteLimit(t *testing.T) {
	rec := new(routeRecorder)
	var packets []net.Destination
	for i := 1; i <= maxAssociationRoutes; i++ {
		packets = append(packets, net.UDPDestination(net.LocalHostIP, net.Port(i)))
	}
	// Refresh the first destination. The second must now be evicted.
	packets = append(packets, packets[0], net.UDPDestination(net.LocalHostIP, maxAssociationRoutes+1), packets[0], packets[1])
	if e := new(Server).handleUDPPayload(t.Context(), &socksPackets{dests: packets}, rec); e != io.EOF {
		t.Fatal(e)
	}
	if len(rec.routes) != maxAssociationRoutes+2 || rec.routes[len(rec.routes)-1] != packets[1] {
		t.Fatal(rec.routes)
	}
	for _, ctx := range rec.contexts {
		if ctx.Err() == nil {
			t.Fatal("route left open")
		}
	}
}
