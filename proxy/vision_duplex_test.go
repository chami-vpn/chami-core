package proxy

import (
	"bytes"
	"io"
	"testing"

	"github.com/xtls/xray-core/common/buf"
)

func TestVisionDuplexFilter(t *testing.T) {
	for _, uplink := range []bool{true, false} {
		state := NewTrafficState(make([]byte, 16))
		reader := NewVisionReader(buf.NewReader(bytes.NewReader([]byte("response"))), state, !uplink, t.Context(), nil, nil, nil, nil)
		writer := NewVisionWriter(buf.NewWriter(io.Discard), state, uplink, t.Context(), nil, nil, nil)
		b := buf.New()
		b.WriteString("request")
		done := make(chan error, 1)
		go func() { done <- writer.WriteMultiBuffer(buf.MultiBuffer{b}) }()
		mb, err := reader.ReadMultiBuffer()
		got := mb.String()
		buf.ReleaseMulti(mb)
		if writeErr := <-done; writeErr != nil {
			t.Fatal(writeErr)
		}
		if err != nil && err != io.EOF {
			t.Fatal(err)
		}
		if got != "response" || state.NumberOfPacketToFilter != 6 {
			t.Fatalf("response %q, filter budget %d", got, state.NumberOfPacketToFilter)
		}
	}
}
