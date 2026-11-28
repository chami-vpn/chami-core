package outbound

import (
	"io"
	"testing"

	"github.com/xtls/xray-core/transport/internet"
)

type testDialerResource struct{ closed bool }

func (r *testDialerResource) Close() error {
	r.closed = true
	return nil
}

func TestHandlerReleasesDialerState(t *testing.T) {
	settings := new(internet.MemoryStreamConfig)
	h := Handler{streamSettings: settings}
	resource := new(testDialerResource)
	_, err := settings.DialerState(func() io.Closer { return resource })
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	if !resource.closed {
		t.Fatal("handler did not close its dialer resource")
	}
}
