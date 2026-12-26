package buf

import (
	"context"
	"io"
	"net"
	"os"
	"sync"
	"syscall"
	"time"

	"github.com/xtls/xray-core/app/stats"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/transport/internet/stat"
)

// Reader extends io.Reader with MultiBuffer.
type Reader interface {
	// ReadMultiBuffer reads content from underlying reader, and put it into a MultiBuffer.
	ReadMultiBuffer() (MultiBuffer, error)
}

// ErrReadTimeout is an error that happens with IO timeout.
var ErrReadTimeout = errors.New("IO timeout")

// TimeoutReader is a reader that returns error if Read() operation takes longer than the given timeout.
type TimeoutReader interface {
	Reader
	ReadMultiBufferTimeout(time.Duration) (MultiBuffer, error)
}

type TimeoutWrapperReader struct {
	Reader
	stats.Counter
	mu          sync.Mutex
	mb          MultiBuffer
	err         error
	done        chan struct{}
	interruptCh chan struct{}
	interrupted bool
}

func (r *TimeoutWrapperReader) interruptChanLocked() <-chan struct{} {
	if r.interruptCh == nil {
		r.interruptCh = make(chan struct{})
		if r.interrupted {
			close(r.interruptCh)
		}
	}
	return r.interruptCh
}

func (r *TimeoutWrapperReader) Interrupt() {
	r.mu.Lock()
	already := r.interrupted
	r.interrupted = true
	if !already && r.interruptCh != nil {
		close(r.interruptCh)
	}
	mb := r.mb
	r.mb = nil
	if r.err == nil {
		r.err = io.ErrClosedPipe
	}
	r.mu.Unlock()
	ReleaseMulti(mb)
	if ir, ok := r.Reader.(interface{ Interrupt() }); ok {
		ir.Interrupt()
	}
}

func (r *TimeoutWrapperReader) takeCompleted() (MultiBuffer, error) {
	r.mu.Lock()
	mb, err := r.mb, r.err
	interrupted := r.interrupted
	r.mb, r.err = nil, nil
	r.done = nil
	r.mu.Unlock()
	if interrupted && err == nil {
		ReleaseMulti(mb)
		return nil, io.ErrClosedPipe
	}
	if r.Counter != nil {
		r.Counter.Add(int64(mb.Len()))
	}
	return mb, err
}

func (r *TimeoutWrapperReader) ReadMultiBuffer() (MultiBuffer, error) {
	r.mu.Lock()
	done := r.done
	if done == nil {
		if r.interrupted {
			r.mu.Unlock()
			return nil, io.ErrClosedPipe
		}
		r.mu.Unlock()
		mb, err := r.Reader.ReadMultiBuffer()
		if r.Counter != nil {
			r.Counter.Add(int64(mb.Len()))
		}
		return mb, err
	}
	intCh := r.interruptChanLocked()
	r.mu.Unlock()
	select {
	case <-done:
		return r.takeCompleted()
	default:
	}
	select {
	case <-done:
		return r.takeCompleted()
	case <-intCh:
		return nil, io.ErrClosedPipe
	}
}

func (r *TimeoutWrapperReader) ReadMultiBufferTimeout(duration time.Duration) (MultiBuffer, error) {
	r.mu.Lock()
	if r.interrupted {
		done := r.done
		r.mu.Unlock()
		if done != nil {
			select {
			case <-done:
				return r.takeCompleted()
			default:
			}
		}
		return nil, io.ErrClosedPipe
	}
	done := r.done
	if done == nil {
		done = make(chan struct{})
		r.done = done
		go func() {
			mb, err := r.Reader.ReadMultiBuffer()
			r.mu.Lock()
			if r.interrupted {
				if err == nil {
					err = io.ErrClosedPipe
				}
				r.err = err
				r.mu.Unlock()
				ReleaseMulti(mb)
				close(done)
				return
			}
			r.mb, r.err = mb, err
			r.mu.Unlock()
			close(done)
		}()
	}
	intCh := r.interruptChanLocked()
	r.mu.Unlock()
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-done:
		return r.takeCompleted()
	case <-intCh:
		return nil, io.ErrClosedPipe
	case <-timer.C:
		return nil, ErrReadTimeout
	}
}

// Writer extends io.Writer with MultiBuffer.
type Writer interface {
	// WriteMultiBuffer writes a MultiBuffer into underlying writer.
	WriteMultiBuffer(MultiBuffer) error
}

// WriteAllBytes ensures all bytes are written into the given writer.
func WriteAllBytes(writer io.Writer, payload []byte, c stats.Counter) error {
	wc := 0
	defer func() {
		if c != nil {
			c.Add(int64(wc))
		}
	}()

	for len(payload) > 0 {
		n, err := writer.Write(payload)
		wc += n
		if err != nil {
			return err
		}
		payload = payload[n:]
	}
	return nil
}

func isPacketReader(reader io.Reader) bool {
	_, ok := reader.(net.PacketConn)
	return ok
}

// NewReader creates a new Reader.
// The Reader instance doesn't take the ownership of reader.
func NewReader(reader io.Reader) Reader {
	if mr, ok := reader.(Reader); ok {
		return mr
	}

	if isPacketReader(reader) {
		return &PacketReader{
			Reader: reader,
		}
	}

	_, isFile := reader.(*os.File)
	if !isFile && useReadV() {
		if sc, ok := reader.(syscall.Conn); ok {
			rawConn, err := sc.SyscallConn()
			if err != nil {
				errors.LogInfoInner(context.Background(), err, "failed to get sysconn")
			} else {
				var counter stats.Counter

				if statConn, ok := reader.(*stat.CounterConnection); ok {
					reader = statConn.Connection
					counter = statConn.ReadCounter
				}
				return NewReadVReader(reader, rawConn, counter)
			}
		}
	}

	return &SingleReader{
		Reader: reader,
	}
}

// NewPacketReader creates a new PacketReader based on the given reader.
func NewPacketReader(reader io.Reader) Reader {
	if mr, ok := reader.(Reader); ok {
		return mr
	}

	return &PacketReader{
		Reader: reader,
	}
}

func isPacketWriter(writer io.Writer) bool {
	if _, ok := writer.(net.PacketConn); ok {
		return true
	}

	// If the writer doesn't implement syscall.Conn, it is probably not a TCP connection.
	if _, ok := writer.(syscall.Conn); !ok {
		return true
	}
	return false
}

// NewWriter creates a new Writer.
func NewWriter(writer io.Writer) Writer {
	if mw, ok := writer.(Writer); ok {
		return mw
	}

	iConn := writer
	if statConn, ok := writer.(*stat.CounterConnection); ok {
		iConn = statConn.Connection
	}

	if isPacketWriter(iConn) {
		return &SequentialWriter{
			Writer: writer,
		}
	}

	var counter stats.Counter

	if statConn, ok := writer.(*stat.CounterConnection); ok {
		counter = statConn.WriteCounter
	}
	return &BufferToBytesWriter{
		Writer:  iConn,
		counter: counter,
	}
}
