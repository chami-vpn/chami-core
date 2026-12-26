package log_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/xtls/xray-core/common/log"
	"github.com/xtls/xray-core/common/net"
)

type testLogger struct {
	value string
}

func (l *testLogger) Handle(msg log.Message) {
	l.value = msg.String()
}

func TestLogRecord(t *testing.T) {
	var logger testLogger
	log.RegisterHandler(&logger)

	ip := "8.8.8.8"
	log.Record(&log.GeneralMessage{
		Severity: log.Severity_Error,
		Content:  net.ParseAddress(ip),
	})

	if diff := cmp.Diff("[Error] "+ip, logger.value); diff != "" {
		t.Error(diff)
	}
}

type nonComparableHandler struct {
	sink []string
}

func (h nonComparableHandler) Handle(msg log.Message) {
	_ = append(h.sink, msg.String())
}

type wrappedAnyHandler struct {
	meta any
}

func (wrappedAnyHandler) Handle(msg log.Message) {}

type funcHandler func(log.Message)

func (f funcHandler) Handle(msg log.Message) { f(msg) }

func TestNonComparableHandlerDoesNotPanic(t *testing.T) {
	var fallback testLogger
	log.RegisterHandler(&fallback)
	t.Cleanup(func() { log.UnregisterHandler(&fallback) })

	// Two distinct non-comparable handlers with different backing slices must not clobber each other.
	h1 := nonComparableHandler{sink: make([]string, 0, 1)}
	h2 := nonComparableHandler{sink: make([]string, 0, 1)}
	log.RegisterHandler(h1)
	log.RegisterHandler(h2)
	log.UnregisterHandler(h2)
	log.UnregisterHandler(h1)

	w := wrappedAnyHandler{meta: []int{1, 2}}
	log.RegisterHandler(w)
	log.UnregisterHandler(w)

	var fnCalled bool
	fh := funcHandler(func(log.Message) { fnCalled = true })
	log.RegisterHandler(fh)
	log.Record(&log.GeneralMessage{Severity: log.Severity_Info, Content: "to-fn"})
	if !fnCalled {
		t.Fatal("funcHandler did not receive log")
	}
	log.UnregisterHandler(fh)

	log.Record(&log.GeneralMessage{
		Severity: log.Severity_Info,
		Content:  "restored",
	})
	if fallback.value != "[Info] restored" {
		t.Fatalf("fallback handler was not restored after unregistering non-comparable handlers, got %q", fallback.value)
	}
}
