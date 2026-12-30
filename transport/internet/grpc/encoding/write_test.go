package encoding

import (
	"context"
	"io"
	"testing"

	"github.com/xtls/xray-core/app/stats"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/transport/internet/stat"
)

type limitedStream struct {
	HunkConn
	remaining int
}

func (s *limitedStream) Context() context.Context { return context.Background() }
func (s *limitedStream) Send(*Hunk) error {
	if s.remaining == 0 {
		return io.ErrClosedPipe
	}
	s.remaining--
	return nil
}

type failedMultiStream struct{ MultiHunkConn }

func (failedMultiStream) Context() context.Context { return context.Background() }
func (failedMultiStream) Send(*MultiHunk) error    { return io.ErrClosedPipe }

func TestRejectedWriteCount(t *testing.T) {
	for _, tc := range []struct {
		name string
		conn stat.Connection
		want int
	}{
		{"single", NewHunkConn(&limitedStream{}, nil, nil), 0},
		{"partial", NewHunkConn(&limitedStream{remaining: 1}, nil, nil), buf.Size},
		{"multi", NewMultiHunkConn(failedMultiStream{}, nil, nil), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer tc.conn.Close()
			mgr, err := stats.NewManager(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			counter, err := mgr.RegisterCounter("sent")
			if err != nil {
				t.Fatal(err)
			}
			c := stat.CounterConnection{Connection: tc.conn, WriteCounter: counter}
			n, err := c.Write(make([]byte, buf.Size+1))
			if err == nil || n != tc.want || counter.Value() != int64(tc.want) {
				t.Fatalf("write=%d, counter=%d, err=%v, want %d and error", n, counter.Value(), err, tc.want)
			}
		})
	}
}
