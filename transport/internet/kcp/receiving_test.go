package kcp

import (
	"testing"

	"github.com/xtls/xray-core/common/buf"
)

func TestReceivingWorkerPartialRead(t *testing.T) {
	w := &ReceivingWorker{window: NewReceivingWindow()}
	defer w.Release()
	seg := NewDataSegment()
	seg.Data().WriteString("hello")
	w.window.Set(0, seg)
	var prefix [2]byte
	if w.Read(prefix[:]) != 2 || string(prefix[:]) != "he" {
		t.Fatal("incorrect prefix")
	}
	tail := w.ReadMultiBuffer()
	defer buf.ReleaseMulti(tail)
	if tail.String() != "llo" {
		t.Fatalf("unexpected remainder %q", tail.String())
	}
}

func TestReceivingWorkerReadDuringRelease(t *testing.T) {
	w := &ReceivingWorker{window: NewReceivingWindow()}
	read := make(chan buf.MultiBuffer, 1)
	go func() { read <- w.ReadMultiBuffer() }()
	w.Release()
	if mb := <-read; !mb.IsEmpty() {
		t.Fatal("unexpected data")
	}
}
