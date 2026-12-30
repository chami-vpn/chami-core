package buf_test

import (
	"crypto/tls"
	"errors"
	"io"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/xtls/xray-core/common"
	. "github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/testing/servers/tcp"
)

func TestWriterCreation(t *testing.T) {
	tcpServer := tcp.Server{}
	dest, err := tcpServer.Start()
	if err != nil {
		t.Fatal("failed to start tcp server: ", err)
	}
	defer tcpServer.Close()

	conn, err := net.Dial("tcp", dest.NetAddr())
	if err != nil {
		t.Fatal("failed to dial a TCP connection: ", err)
	}
	defer conn.Close()

	{
		writer := NewWriter(conn)
		if _, ok := writer.(*BufferToBytesWriter); !ok {
			t.Fatal("writer is not a BufferToBytesWriter")
		}

		writer2 := NewWriter(writer.(io.Writer))
		if writer2 != writer {
			t.Fatal("writer is not reused")
		}
	}

	tlsConn := tls.Client(conn, &tls.Config{
		InsecureSkipVerify: true,
	})
	defer tlsConn.Close()

	{
		writer := NewWriter(tlsConn)
		if _, ok := writer.(*SequentialWriter); !ok {
			t.Fatal("writer is not a SequentialWriter")
		}
	}
}

type blockingReader struct {
	unblock chan struct{}
	calls   atomic.Int32
}

func (b *blockingReader) ReadMultiBuffer() (MultiBuffer, error) {
	b.calls.Add(1)
	<-b.unblock
	mb := MultiBuffer{New()}
	mb[0].Write([]byte("late"))
	return mb, nil
}

func (b *blockingReader) Interrupt() {
	select {
	case <-b.unblock:
	default:
		close(b.unblock)
	}
}

func TestTimeoutWrapperReaderInterruptReturnsErrorAndDoesNotReenter(t *testing.T) {
	inner := &blockingReader{unblock: make(chan struct{})}
	r := &TimeoutWrapperReader{Reader: inner}

	if _, err := r.ReadMultiBufferTimeout(20 * time.Millisecond); err != ErrReadTimeout {
		t.Fatalf("expected ErrReadTimeout, got %v", err)
	}
	r.Interrupt()

	mb, err := r.ReadMultiBuffer()
	if !errors.Is(err, io.ErrClosedPipe) || mb != nil {
		t.Fatalf("ReadMultiBuffer after Interrupt = (%v, %v), want (nil, io.ErrClosedPipe)", mb, err)
	}
	// Subsequent calls must immediately return io.ErrClosedPipe without re-entering inner Reader.
	if _, err := r.ReadMultiBuffer(); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("second ReadMultiBuffer = %v, want io.ErrClosedPipe", err)
	}
	if _, err := r.ReadMultiBufferTimeout(20 * time.Millisecond); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("ReadMultiBufferTimeout after Interrupt = %v, want io.ErrClosedPipe", err)
	}
	if got := inner.calls.Load(); got != 1 {
		t.Fatalf("inner ReadMultiBuffer called %d times, want 1", got)
	}
}

type nonInterruptibleBlockingReader struct {
	unblock chan struct{}
}

func (b *nonInterruptibleBlockingReader) ReadMultiBuffer() (MultiBuffer, error) {
	<-b.unblock
	return nil, io.EOF
}

func TestTimeoutWrapperReaderInterruptUnblocksNonInterruptibleInner(t *testing.T) {
	inner := &nonInterruptibleBlockingReader{unblock: make(chan struct{})}
	defer close(inner.unblock)
	r := &TimeoutWrapperReader{Reader: inner}

	if _, err := r.ReadMultiBufferTimeout(20 * time.Millisecond); err != ErrReadTimeout {
		t.Fatalf("expected ErrReadTimeout, got %v", err)
	}
	r.Interrupt()

	// Both ReadMultiBuffer and ReadMultiBufferTimeout must return immediately
	// even while the non-interruptible inner reader is still blocked.
	if _, err := r.ReadMultiBuffer(); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("ReadMultiBuffer = %v, want io.ErrClosedPipe", err)
	}
	if _, err := r.ReadMultiBufferTimeout(2 * time.Second); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("ReadMultiBufferTimeout = %v, want io.ErrClosedPipe", err)
	}
}

func TestWrappedReaderStopsPendingRead(t *testing.T) {
	for name, stop := range map[string]func(any) error{"interrupt": common.Interrupt, "close": common.Close} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				pr, pw := io.Pipe()
				defer pw.Close()
				// The inner reader, like a TUN UDP connection, only supports Close.
				inner := struct {
					Reader
					io.Closer
				}{NewReader(pr), pr}
				r := &EndpointOverrideReader{Reader: &TimeoutWrapperReader{Reader: inner}}
				done := make(chan error, 1)
				go func() {
					mb, err := r.ReadMultiBuffer()
					ReleaseMulti(mb)
					done <- err
				}()
				synctest.Wait()
				if err := stop(r); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				select {
				case err := <-done:
					if !errors.Is(err, io.ErrClosedPipe) {
						t.Fatalf("read returned %v, want io.ErrClosedPipe", err)
					}
				default:
					t.Fatal("inner read is still blocked")
				}
			})
		})
	}
}
