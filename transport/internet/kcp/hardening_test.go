package kcp

import (
	"io"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/net"
)

type noopWriter struct{}

func (noopWriter) Write(p []byte) (int, error) { return len(p), nil }
func (noopWriter) Close() error                { return nil }

func TestReceivingWorkerDropsOutOfWindowAndClosed(t *testing.T) {
	cfg := NewConfig().(*Config)
	conn := NewConnection(ConnMetadata{
		LocalAddr:    &net.UDPAddr{IP: net.LocalHostIP.IP(), Port: 1000},
		RemoteAddr:   &net.UDPAddr{IP: net.LocalHostIP.IP(), Port: 2000},
		Conversation: 1,
	}, noopWriter{}, noopWriter{}, cfg)
	defer conn.Terminate()

	w := conn.receivingWorker
	// Out-of-window segment must be released and not stored.
	outOfWindow := NewDataSegment()
	outOfWindow.Number = w.windowSize + 10
	outOfWindow.Data().Write([]byte("drop"))
	w.ProcessSegment(outOfWindow)
	if len(w.window.cache) != 0 {
		t.Fatalf("out-of-window segment was cached: len=%d", len(w.window.cache))
	}

	// Valid in-window segment + duplicate.
	seg1 := NewDataSegment()
	seg1.Number = 1
	seg1.Data().Write([]byte("one"))
	w.ProcessSegment(seg1)
	dup := NewDataSegment()
	dup.Number = 1
	dup.Data().Write([]byte("dup"))
	w.ProcessSegment(dup)
	if len(w.window.cache) != 1 {
		t.Fatalf("expected 1 cached segment, got %d", len(w.window.cache))
	}

	// Release must clear cached segments and reject subsequent segments.
	w.Release()
	if len(w.window.cache) != 0 {
		t.Fatalf("window.cache not cleared on Release: len=%d", len(w.window.cache))
	}
	afterClose := NewDataSegment()
	afterClose.Number = 2
	afterClose.Data().Write([]byte("late"))
	w.ProcessSegment(afterClose)
	if len(w.window.cache) != 0 {
		t.Fatalf("segment accepted after Release: len=%d", len(w.window.cache))
	}
}

func TestConnectionCloseWakesReadImmediately(t *testing.T) {
	cfg := NewConfig().(*Config)
	conn := NewConnection(ConnMetadata{
		LocalAddr:    &net.UDPAddr{IP: net.LocalHostIP.IP(), Port: 1001},
		RemoteAddr:   &net.UDPAddr{IP: net.LocalHostIP.IP(), Port: 2001},
		Conversation: 2,
	}, noopWriter{}, noopWriter{}, cfg)

	readErr := make(chan error, 1)
	go func() {
		b := make([]byte, 32)
		_, err := conn.Read(b)
		readErr <- err
	}()
	time.Sleep(30 * time.Millisecond)

	start := time.Now()
	if err := conn.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	select {
	case err := <-readErr:
		if err != io.EOF {
			t.Fatalf("expected io.EOF after Close, got %v", err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("Read took %v to unblock after Close", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Read stayed blocked after Close")
	}
}
