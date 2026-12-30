package hysteria

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/apernet/quic-go"
	"github.com/xtls/xray-core/common/buf"
)

type datagramRecorder struct {
	limit   int
	packets [][]byte
}

func (w *datagramRecorder) Write(p []byte) (int, error) {
	if len(p) > w.limit {
		return 0, &quic.DatagramTooLargeError{MaxDatagramPayloadSize: int64(w.limit)}
	}
	w.packets = append(w.packets, bytes.Clone(p))
	return len(p), nil
}

func TestUDPWriterRoundTrip(t *testing.T) {
	for _, n := range []int{64, 8170, 8171, buf.Size} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			data := make([]byte, n)
			for i := range data {
				data[i] = byte(i)
			}
			wire := &datagramRecorder{limit: 1200}
			w := UDPWriter{writer: wire, addr: "127.0.0.1:443"}
			b := buf.New()
			b.Write(data)
			if err := w.WriteMultiBuffer(buf.MultiBuffer{b}); err != nil {
				t.Fatal(err)
			}
			var d Defragger
			var got *UDPMessage
			for _, p := range wire.packets {
				m, err := ParseUDPMessage(p)
				if err != nil {
					t.Fatal(err)
				}
				got = d.Feed(m)
			}
			if got == nil || got.Addr != w.addr || !bytes.Equal(got.Data, data) {
				t.Fatalf("failed to recover %d bytes from %d datagrams", n, len(wire.packets))
			}
		})
	}
}

func TestUDPWriterImpossibleFragmentSize(t *testing.T) {
	for _, limit := range []int{22, 23} {
		wire := &datagramRecorder{limit: limit}
		w := UDPWriter{writer: wire, addr: "127.0.0.1:443"}
		b := buf.New()
		b.Write(make([]byte, buf.Size))
		if err := w.WriteMultiBuffer(buf.MultiBuffer{b}); err == nil || len(wire.packets) != 0 {
			t.Fatalf("limit %d: packets=%d, err=%v", limit, len(wire.packets), err)
		}
	}
}

func TestUDPReaderFirstBufferOwnership(t *testing.T) {
	r := new(UDPReader)
	b := buf.New()
	b.WriteString("discard")
	r.firstBuf.Store(b)
	r.Interrupt()
	r.Interrupt()
	if !b.IsEmpty() {
		t.Fatal("unread first datagram was not released")
	}

	b = buf.New()
	b.WriteString("deliver")
	r.firstBuf.Store(b)
	mb, err := r.ReadMultiBuffer()
	if err != nil {
		t.Fatal(err)
	}
	defer buf.ReleaseMulti(mb)
	r.Interrupt()
	if len(mb) != 1 || string(mb[0].Bytes()) != "deliver" {
		t.Fatal("interrupt released a datagram already handed to the caller")
	}
}
