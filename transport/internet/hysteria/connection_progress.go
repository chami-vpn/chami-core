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

// UDP flows are bound to this QUIC connection. End them so the next
// packet can dial again, without cancelling recoverable TCP streams.
// Serialize with udp() and feed() and leave the manager reusable.
func (s *clientSession) markStalled() {
	m := s.udpSM
	m.Lock()
	defer m.Unlock()
	if s.stalled.Swap(true) {
		return
	}
	for _, flow := range m.m {
		m.close(flow)
	}
}

func (s *clientSession) watchConnectionProgress() {
	conn := s.conn
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	progress := connectionProgress{previous: conn.ConnectionStats()}
	for {
		select {
		case <-conn.Context().Done():
			return
		case now := <-ticker.C:
			stats := conn.ConnectionStats()
			received := stats.PacketsReceived != progress.previous.PacketsReceived
			if progress.stalled(now, stats) {
				// Silence may be a temporary outage. Redirect the next dial
				// without aborting streams that QUIC can still recover.
				s.markStalled()
			} else if received {
				s.stalled.Store(false)
			}
		}
	}
}
