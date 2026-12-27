package proxy

import (
	"context"
	"testing"

	"github.com/xtls/xray-core/common/buf"
)

func TestXtlsPaddingSanitizesInvalidTestseed(t *testing.T) {
	cases := [][]uint32{
		nil,
		{900, 0, 900, 256},
		{900, 500, 900, 0},
		{900, 100, 200, 256},
		{0, 0, 0, 0},
		{900, 999999, 999999, 999999},
	}
	for _, seed := range cases {
		for _, longPad := range []bool{false, true} {
			in := buf.New()
			in.Write([]byte("hello vision"))
			out := XtlsPadding(in, 0x00, nil, longPad, context.Background(), seed)
			if out == nil {
				t.Fatalf("XtlsPadding returned nil for seed=%v long=%v", seed, longPad)
			}
			if out.Len() < int32(5+len("hello vision")) {
				out.Release()
				t.Fatalf("unexpected short padded buffer len=%d for seed=%v", out.Len(), seed)
			}
			out.Release()
		}
	}
}
