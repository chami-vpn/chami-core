package hysteria

import (
	"errors"
	"io"
	"testing"
	"time"
)

func TestSessionWriteAndClose(t *testing.T) {
	m := &udpSessionManager{m: make(map[uint32]*InterConn)}
	c := &InterConn{id: 1, ch: make(chan []byte), write: func([]byte) error { return nil }}
	m.m[c.id] = c
	c.close = func() { m.Lock(); defer m.Unlock(); m.close(c) }
	writing := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		packet := make([]byte, 8)
		_, err := c.Write(packet)
		close(writing)
		for err == nil {
			_, err = c.Write(packet)
		}
		finished <- err
	}()
	<-writing
	c.Close()
	if err := <-finished; !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
	if _, err := c.Write(make([]byte, 8)); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("write after close:", err)
	}
}

func TestSessionManagerCleanerStopsAfterClose(t *testing.T) {
	var manager udpSessionManager
	done := make(chan struct{})
	go func() { manager.clean(); close(done) }()
	manager.Lock()
	manager.closed = true
	manager.Unlock()
	select {
	case <-done:
	case <-time.After(5 * idleCleanupInterval):
		t.Fatal("cleaner did not stop after shutdown")
	}
}
