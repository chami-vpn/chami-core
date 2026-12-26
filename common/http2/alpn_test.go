package http2

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"testing"
	"time"
)

type fakeALPNConn struct {
	net.Conn
	proto  string
	closed chan struct{}
}

func newFakeALPNConn(proto string) (*fakeALPNConn, net.Conn) {
	c, p := net.Pipe()
	return &fakeALPNConn{
		Conn:   c,
		proto:  proto,
		closed: make(chan struct{}),
	}, p
}

func (c *fakeALPNConn) ConnectionState() tls.ConnectionState {
	return tls.ConnectionState{NegotiatedProtocol: c.proto}
}

func (c *fakeALPNConn) Close() error {
	select {
	case <-c.closed:
	default:
		close(c.closed)
	}
	return c.Conn.Close()
}

func TestALPNTransportAllWaitersCancelAbortsDial(t *testing.T) {
	dialStarted := make(chan struct{}, 1)
	dialCanceled := make(chan struct{}, 1)

	tr := &ALPNTransport{
		ClientConfig: ClientConfig{
			Dial: func(ctx context.Context) (net.Conn, error) {
				select {
				case dialStarted <- struct{}{}:
				default:
				}
				<-ctx.Done()
				select {
				case dialCanceled <- struct{}{}:
				default:
				}
				return nil, ctx.Err()
			},
		},
	}

	ctx1, cancel1 := context.WithCancel(t.Context())
	ctx2, cancel2 := context.WithCancel(t.Context())
	defer cancel2()

	err1 := make(chan error, 1)
	err2 := make(chan error, 1)
	go func() {
		_, err := tr.HTTP1Dialer(ctx1)
		err1 <- err
	}()
	<-dialStarted

	go func() {
		_, err := tr.HTTP1Dialer(ctx2)
		err2 <- err
	}()
	// Give caller 2 time to register as a waiter.
	time.Sleep(25 * time.Millisecond)

	cancel1()
	if err := <-err1; !errors.Is(err, context.Canceled) {
		t.Fatalf("caller 1 err = %v, want context.Canceled", err)
	}

	select {
	case <-dialCanceled:
		t.Fatal("underlying ALPN dial canceled while second waiter was still active")
	case <-time.After(40 * time.Millisecond):
	}

	cancel2()
	if err := <-err2; !errors.Is(err, context.Canceled) {
		t.Fatalf("caller 2 err = %v, want context.Canceled", err)
	}
	select {
	case <-dialCanceled:
	case <-time.After(time.Second):
		t.Fatal("underlying ALPN dial was not canceled after last waiter left")
	}
}

func TestALPNTransportLeaderCancelDoesNotFailFollower(t *testing.T) {
	dialStarted := make(chan struct{}, 1)
	dialRelease := make(chan struct{})
	firstConn, peer := newFakeALPNConn("http/1.1")
	t.Cleanup(func() { _ = peer.Close() })

	tr := &ALPNTransport{
		ClientConfig: ClientConfig{
			Dial: func(ctx context.Context) (net.Conn, error) {
				select {
				case dialStarted <- struct{}{}:
				default:
				}
				select {
				case <-dialRelease:
					return firstConn, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
		},
	}

	ctx1, cancel1 := context.WithCancel(t.Context())
	err1 := make(chan error, 1)
	err2 := make(chan error, 1)
	go func() {
		_, err := tr.HTTP1Dialer(ctx1)
		err1 <- err
	}()
	<-dialStarted

	go func() {
		dialH1, err := tr.HTTP1Dialer(t.Context())
		if err == nil && dialH1 == nil {
			err = errors.New("expected non-nil HTTP1 dialer")
		}
		err2 <- err
	}()
	time.Sleep(25 * time.Millisecond)

	cancel1()
	if err := <-err1; !errors.Is(err, context.Canceled) {
		t.Fatalf("leader err = %v, want context.Canceled", err)
	}

	close(dialRelease)
	if err := <-err2; err != nil {
		t.Fatalf("follower failed after leader canceled: %v", err)
	}

	tr.CloseIdleConnections()
	select {
	case <-firstConn.closed:
	case <-time.After(time.Second):
		t.Fatal("CloseIdleConnections did not close unconsumed first ALPN conn")
	}
}

func TestALPNTransportCloseIdleBeforeUseNotPoisoned(t *testing.T) {
	firstConn, peer := newFakeALPNConn("http/1.1")
	t.Cleanup(func() { _ = peer.Close() })

	tr := &ALPNTransport{
		ClientConfig: ClientConfig{
			Dial: func(ctx context.Context) (net.Conn, error) {
				return firstConn, nil
			},
		},
	}

	// Closing idle connections before first use must not brick the transport.
	tr.CloseIdleConnections()

	dialH1, err := tr.HTTP1Dialer(t.Context())
	if err != nil {
		t.Fatalf("HTTP1Dialer after idle close failed: %v", err)
	}
	if dialH1 == nil {
		t.Fatal("expected HTTP1 dialer")
	}
	tr.CloseIdleConnections()
	select {
	case <-firstConn.closed:
	case <-time.After(time.Second):
		t.Fatal("CloseIdleConnections did not close unconsumed conn")
	}
}
