package hysteria

import (
	"time"

	"github.com/apernet/quic-go"
)

const unansweredTrafficTimeout = 5 * time.Second

type connectionProgress struct {
	previous        quic.ConnectionStats
	unansweredSince time.Time
	lastSend        time.Time
}

func (p *connectionProgress) stalled(now time.Time, stats quic.ConnectionStats) bool {
	received := stats.PacketsReceived != p.previous.PacketsReceived
	sent := stats.PacketsSent != p.previous.PacketsSent
	p.previous = stats

	if received {
		p.unansweredSince = time.Time{}
	}
	if !sent {
		return false
	}
	if p.unansweredSince.IsZero() || now.Sub(p.lastSend) > unansweredTrafficTimeout {
		p.unansweredSince = now
	}
	p.lastSend = now
	// Require fresh sends rather than expiring an otherwise idle connection
	// which sent a final packet without expecting a reply.
	return now.Sub(p.unansweredSince) >= unansweredTrafficTimeout
}

func watchConnectionProgress(conn *quic.Conn) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	progress := connectionProgress{previous: conn.ConnectionStats()}
	for {
		select {
		case <-conn.Context().Done():
			return
		case now := <-ticker.C:
			if progress.stalled(now, conn.ConnectionStats()) {
				// Closing this connection leaves the manager free to redial on
				// the next request, without replaying traffic from closed streams.
				_ = conn.CloseWithError(closeErrCodeOK, "")
				return
			}
		}
	}
}
