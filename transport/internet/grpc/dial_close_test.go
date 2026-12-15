package grpc

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
	"github.com/xtls/xray-core/transport/internet/grpc/encoding"
	"google.golang.org/grpc"
)

type echoServer struct {
	encoding.UnimplementedGRPCServiceServer
}

// Keep the response side open on half-close, until the RPC itself ends.
func echo[T any](stream grpc.BidiStreamingServer[T, T]) error {
	for {
		m, err := stream.Recv()
		if err == io.EOF {
			<-stream.Context().Done()
			return nil
		}
		if err != nil {
			return err
		}
		if err := stream.Send(m); err != nil {
			return err
		}
	}
}
func (echoServer) Tun(stream encoding.GRPCService_TunServer) error           { return echo(stream) }
func (echoServer) TunMulti(stream encoding.GRPCService_TunMultiServer) error { return echo(stream) }

func TestCloseUnblocksRead(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	encoding.RegisterGRPCServiceServer(srv, echoServer{})
	go srv.Serve(l)
	defer srv.Stop()
	dest := xnet.DestinationFromAddr(l.Addr())
	for _, mode := range []string{"single", "multi"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			settings := &internet.MemoryStreamConfig{ProtocolSettings: &Config{ServiceName: encoding.GRPCService_ServiceDesc.ServiceName, MultiMode: mode == "multi"}}
			defer func() {
				globalDialerAccess.Lock()
				key := dialerConf{dest, settings}
				cc := globalDialerMap[key]
				delete(globalDialerMap, key)
				globalDialerAccess.Unlock()
				if cc != nil {
					cc.Close()
				}
			}()
			open := func() net.Conn {
				t.Helper()
				c, err := dialgRPC(ctx, dest, settings)
				if err != nil {
					t.Fatal(err)
				}
				return c
			}
			ping := func(c net.Conn) {
				t.Helper()
				if _, err := c.Write([]byte("test")); err != nil {
					t.Fatal(err)
				}
				var b [4]byte
				if _, err := io.ReadFull(c, b[:]); err != nil || string(b[:]) != "test" {
					t.Fatalf("reply %q: %v", b, err)
				}
			}
			first := open()
			ping(first)
			other := open()
			defer other.Close()
			ping(other)
			done := make(chan error, 1)
			go func() { _, err := first.Read(make([]byte, 1)); done <- err }()
			select {
			case err := <-done:
				t.Fatalf("unexpected return before close: %v", err)
			case <-time.After(20 * time.Millisecond):
			}
			start := time.Now()
			if err := first.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("read succeeded after close")
				}
				t.Logf("read returned after %s", time.Since(start))
			case <-time.After(500 * time.Millisecond):
				t.Fatal("read still pending after Close")
			}
			ping(other)
			next := open()
			defer next.Close()
			ping(next)
		})
	}
}
