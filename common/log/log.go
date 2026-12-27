package log // import "github.com/xtls/xray-core/common/log"

import (
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/xtls/xray-core/common/serial"
)

// Message is the interface for all log messages.
type Message interface {
	String() string
}

// Handler is the interface for log handler.
type Handler interface {
	Handle(msg Message)
}

// GeneralMessage is a general log message that can contain all kind of content.
type GeneralMessage struct {
	Severity Severity
	Content  interface{}
}

// String implements Message.
func (m *GeneralMessage) String() string {
	return serial.Concat("[", m.Severity, "] ", m.Content)
}

// Record writes a message into log stream.
func Record(msg Message) {
	if h := logHandler.Load(); h != nil {
		(*h).Handle(msg)
	}
}

type SeverityLogger interface {
	Handler
	Severity() Severity
}

func GetSeverity() Severity {
	if h := logHandler.Load(); h != nil {
		if sh, ok := (*h).(SeverityLogger); ok {
			return sh.Severity()
		}
	}
	// log everything by default
	return Severity_Debug
}

var (
	logHandler      atomic.Pointer[Handler]
	logHandlerMu    sync.Mutex
	logHandlerStack []Handler
)

func sameHandler(a, b Handler) bool {
	return sameValue(reflect.ValueOf(a), reflect.ValueOf(b))
}

func sameValue(va, vb reflect.Value) bool {
	if !va.IsValid() || !vb.IsValid() || va.Type() != vb.Type() {
		return false
	}
	if va.Comparable() && vb.Comparable() {
		return va.Equal(vb)
	}
	switch va.Kind() {
	case reflect.Func, reflect.Map:
		return va.IsNil() == vb.IsNil() && va.Pointer() == vb.Pointer()
	case reflect.Slice:
		return va.IsNil() == vb.IsNil() && va.Pointer() == vb.Pointer() && va.Len() == vb.Len() && va.Cap() == vb.Cap()
	case reflect.Interface:
		if va.IsNil() || vb.IsNil() {
			return va.IsNil() && vb.IsNil()
		}
		return sameValue(va.Elem(), vb.Elem())
	case reflect.Struct:
		for i := range va.NumField() {
			if !sameValue(va.Field(i), vb.Field(i)) {
				return false
			}
		}
		return true
	case reflect.Array:
		for i := range va.Len() {
			if !sameValue(va.Index(i), vb.Index(i)) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// RegisterHandler registers a new handler as current log handler.
func RegisterHandler(handler Handler) {
	if handler == nil {
		panic("Log handler is nil")
	}
	logHandlerMu.Lock()
	for i := len(logHandlerStack) - 1; i >= 0; i-- {
		if sameHandler(logHandlerStack[i], handler) {
			logHandlerStack = slices.Delete(logHandlerStack, i, i+1)
		}
	}
	logHandlerStack = append(logHandlerStack, handler)
	h := handler
	logHandler.Store(&h)
	logHandlerMu.Unlock()
}

// UnregisterHandler removes handler from the active log handler stack and
// restores the previous registered handler (or clears it if none remain).
func UnregisterHandler(handler Handler) {
	if handler == nil {
		return
	}
	logHandlerMu.Lock()
	for i := len(logHandlerStack) - 1; i >= 0; i-- {
		if sameHandler(logHandlerStack[i], handler) {
			logHandlerStack = slices.Delete(logHandlerStack, i, i+1)
			break
		}
	}
	if n := len(logHandlerStack); n > 0 {
		prev := logHandlerStack[n-1]
		logHandler.Store(&prev)
	} else {
		logHandler.Store(nil)
	}
	logHandlerMu.Unlock()
}
