package hysteria

import (
	"testing"
	"time"

	"github.com/apernet/quic-go"
)

func TestConnectionProgress(t *testing.T) {
	start := time.Unix(1, 0)
	for _, tt := range []struct {
		name      string
		samples   []quic.ConnectionStats
		wantStall bool
	}{
		{
			name:      "retries with no response",
			samples:   []quic.ConnectionStats{{PacketsSent: 1}, {PacketsSent: 2}, {PacketsSent: 3}},
			wantStall: true,
		},
		{
			name:    "peer replies",
			samples: []quic.ConnectionStats{{PacketsSent: 1}, {PacketsSent: 2, PacketsReceived: 1}, {PacketsSent: 3, PacketsReceived: 1}},
		},
		{
			name:    "idle after final send",
			samples: []quic.ConnectionStats{{PacketsSent: 1}, {PacketsSent: 1}, {PacketsSent: 1}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var progress connectionProgress
			times := []time.Duration{0, 3 * time.Second, unansweredTrafficTimeout}
			for i, sample := range tt.samples {
				want := i == len(tt.samples)-1 && tt.wantStall
				if got := progress.stalled(start.Add(times[i]), sample); got != want {
					t.Fatalf("sample %d: stall = %v, want %v", i, got, want)
				}
			}
		})
	}
}

func TestConnectionProgressStartsAgainAfterIdle(t *testing.T) {
	start := time.Unix(1, 0)
	var progress connectionProgress
	progress.stalled(start, quic.ConnectionStats{PacketsSent: 1})
	if progress.stalled(start.Add(2*unansweredTrafficTimeout), quic.ConnectionStats{PacketsSent: 2}) {
		t.Fatal("the first send after idling declared the connection stalled")
	}
}
