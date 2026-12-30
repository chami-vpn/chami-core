package splithttp

import (
	"context"
	"io"
	"testing"
	"testing/synctest"
	"time"
)

func TestPostIntervalCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		if !waitForPost(ctx, time.Second) || time.Since(start) != time.Second {
			t.Fatal("live upload did not respect the POST interval")
		}
		ready := make(chan bool, 1)
		go func() { ready <- waitForPost(ctx, time.Hour) }()
		synctest.Wait()
		select {
		case <-ready:
			t.Fatal("wait ended before cancellation")
		default:
		}
		cancel()
		synctest.Wait()
		select {
		case send := <-ready:
			if send {
				t.Fatal("canceled upload allowed a POST")
			}
		default:
			t.Fatal("canceled upload still waiting for the timer")
		}
		if waitForPost(ctx, 0) {
			t.Fatal("canceled upload allowed an immediate POST")
		}
	})
}

type closeResult struct {
	io.Reader
	io.Writer
	err    error
	closed bool
}

func (c *closeResult) Close() error { c.closed = true; return c.err }

func TestSplitConnCloseErrors(t *testing.T) {
	for _, tc := range []struct {
		name              string
		read, write, want error
	}{
		{"success", nil, nil, nil},
		{"reader", io.ErrUnexpectedEOF, nil, io.ErrUnexpectedEOF},
		{"writer", nil, io.ErrClosedPipe, io.ErrClosedPipe},
		{"both", io.ErrUnexpectedEOF, io.ErrClosedPipe, io.ErrClosedPipe},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, w := &closeResult{err: tc.read}, &closeResult{err: tc.write}
			c := &splitConn{reader: r, writer: w}
			if got := c.Close(); got != tc.want {
				t.Errorf("Close() = %v, want %v", got, tc.want)
			}
			if !r.closed || !w.closed {
				t.Fatal("both sides must be closed")
			}
		})
	}
}

func TestIdleUploadCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		reader, writer := newUploadPipe(ctx, 4096)
		defer writer.Close()
		done := make(chan error, 1)
		go func() {
			_, err := reader.ReadMultiBuffer()
			done <- err
		}()
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("idle upload ended before cancellation")
		default:
		}
		cancel()
		synctest.Wait()
		select {
		case err := <-done:
			if err != io.ErrClosedPipe {
				t.Fatalf("idle upload returned %v", err)
			}
		default:
			t.Fatal("idle upload survived cancellation")
		}
	})
}
