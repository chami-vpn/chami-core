package kcp

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/signal"
)

func TestPendingDeadlines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Use a full send window and an empty receive window without background updaters.
		cfg := NewConfig().(*Config)
		cfg.MaxSendingWindow = 0
		c := &Connection{Config: cfg, mss: cfg.Mtu - DataSegmentOverhead,
			dataInput: signal.NewNotifier(), dataOutput: signal.NewNotifier()}
		c.receivingWorker = NewReceivingWorker(c)
		c.sendingWorker = NewSendingWorker(c)
		c.sendingWorker.Push(buf.New())
		defer c.sendingWorker.Release()
		set := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		set(c.SetDeadline(time.Now().Add(time.Second)))
		read, write := make(chan error, 1), make(chan error, 1)
		go func() { _, err := c.Read(make([]byte, 1)); read <- err }()
		go func() { _, err := c.Write([]byte{1}); write <- err }()
		synctest.Wait()
		set(c.SetReadDeadline(time.Now().Add(2 * time.Second)))
		set(c.SetWriteDeadline(time.Time{}))
		time.Sleep(1500 * time.Millisecond)
		synctest.Wait()
		select {
		case err := <-read:
			t.Fatalf("old read deadline fired: %v", err)
		case err := <-write:
			t.Fatalf("cleared write deadline fired: %v", err)
		default:
		}
		start := time.Now()
		set(c.SetDeadline(start.Add(25 * time.Millisecond)))
		for _, ch := range []chan error{read, write} {
			select {
			case err := <-ch:
				if err != ErrIOTimeout || time.Since(start) != 25*time.Millisecond {
					t.Fatalf("got %v after %s", err, time.Since(start))
				}
			case <-time.After(100 * time.Millisecond):
				t.Fatal("pending I/O ignored the new deadline")
			}
		}
	})
}
