package cnc

import (
	"bytes"
	"io"
	"sync"
	"testing"
)

func TestConcurrentReadRemainder(t *testing.T) {
	data := make([]byte, 256)
	for i := range data {
		data[i] = byte(i)
	}
	c := NewConnection(ConnectionOutput(bytes.NewReader(data)))
	defer c.Close()
	if _, err := io.ReadFull(c, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var parts [3][]byte
	for i := range parts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			parts[i] = make([]byte, 85)
			if _, err := io.ReadFull(c, parts[i]); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var seen [256]bool
	seen[0] = true
	for _, part := range parts {
		for _, b := range part {
			if seen[b] {
				t.Fatalf("repeated byte %d", b)
			}
			seen[b] = true
		}
	}
}
