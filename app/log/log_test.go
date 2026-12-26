package log_test

import (
	"context"
	"net"
	"sync"
	"testing"

	"github.com/golang/mock/gomock"
	"github.com/xtls/xray-core/app/log"
	"github.com/xtls/xray-core/common"
	clog "github.com/xtls/xray-core/common/log"
	"github.com/xtls/xray-core/testing/mocks"
)

func TestCustomLogHandler(t *testing.T) {
	mockCtl := gomock.NewController(t)
	defer mockCtl.Finish()

	var loggedValue []string

	mockHandler := mocks.NewLogHandler(mockCtl)
	mockHandler.EXPECT().Handle(gomock.Any()).AnyTimes().DoAndReturn(func(msg clog.Message) {
		loggedValue = append(loggedValue, msg.String())
	})

	prevCreator := log.HandlerCreators[log.LogType_Console]
	t.Cleanup(func() {
		log.HandlerCreators[log.LogType_Console] = prevCreator
	})
	log.HandlerCreators[log.LogType_Console] = func(lt log.LogType, options log.HandlerCreatorOptions) (clog.Handler, error) {
		return mockHandler, nil
	}

	logger, err := log.New(context.Background(), &log.Config{
		ErrorLogLevel: clog.Severity_Debug,
		ErrorLogType:  log.LogType_Console,
		AccessLogType: log.LogType_None,
	})
	common.Must(err)

	common.Must(logger.Start())

	clog.Record(&clog.GeneralMessage{
		Severity: clog.Severity_Debug,
		Content:  "test",
	})

	if len(loggedValue) < 2 {
		t.Fatal("expected 2 log messages, but actually ", loggedValue)
	}

	if loggedValue[1] != "[Debug] test" {
		t.Fatal("expected '[Debug] test', but actually ", loggedValue[1])
	}

	common.Must(logger.Close())
}

func TestMaskAddress(t *testing.T) {
	m4, m6, err := log.ParseMaskAddress("half")
	if err != nil {
		t.Fatal(err)
	}
	maskedAddr := log.MaskedMsgWrapper{
		Mask4: m4,
		Mask6: m6,
	}
	maskedAddr.Message = net.ParseIP("11.45.1.4")
	if maskedAddr.String() != "11.45.*.*" {
		t.Fatal("expected '11.45.*.*', but actually ", maskedAddr.String())
	}
	maskedAddr.Message = net.ParseIP("11:45:14:19:19:81:0::")
	if maskedAddr.String() != "11:45::/32" {
		t.Fatal("expected '11:45::/32', but actually", maskedAddr.String())
	}

	m4, m6, err = log.ParseMaskAddress("/16+/64")
	if err != nil {
		t.Fatal(err)
	}
	maskedAddr = log.MaskedMsgWrapper{
		Mask4: m4,
		Mask6: m6,
	}
	maskedAddr.Message = net.ParseIP("11.45.1.4")
	if maskedAddr.String() != "11.45.*.*" {
		t.Fatal("expected '11.45.*.*', but actually ", maskedAddr.String())
	}
	maskedAddr.Message = net.ParseIP("11:45:14:19:19:81:0::")
	if maskedAddr.String() != "11:45:14:19::/64" {
		t.Fatal("expected '11:45:14:19::/64', but actually", maskedAddr.String())
	}
}

func TestRestartLoggerReregistersHandler(t *testing.T) {
	mockCtl := gomock.NewController(t)
	defer mockCtl.Finish()

	var logged []string
	mockHandler := mocks.NewLogHandler(mockCtl)
	mockHandler.EXPECT().Handle(gomock.Any()).AnyTimes().DoAndReturn(func(msg clog.Message) {
		logged = append(logged, msg.String())
	})

	prevCreator := log.HandlerCreators[log.LogType_Console]
	t.Cleanup(func() {
		log.HandlerCreators[log.LogType_Console] = prevCreator
	})
	log.HandlerCreators[log.LogType_Console] = func(lt log.LogType, options log.HandlerCreatorOptions) (clog.Handler, error) {
		return mockHandler, nil
	}

	logger, err := log.New(context.Background(), &log.Config{
		ErrorLogLevel: clog.Severity_Debug,
		ErrorLogType:  log.LogType_Console,
		AccessLogType: log.LogType_None,
	})
	common.Must(err)
	defer func() { _ = logger.Close() }()

	// Simulate RestartLogger: Close() then Start() must re-register the global handler.
	common.Must(logger.Close())
	logged = nil
	common.Must(logger.Start())

	clog.Record(&clog.GeneralMessage{
		Severity: clog.Severity_Info,
		Content:  "after-restart",
	})

	found := false
	for _, entry := range logged {
		if entry == "[Info] after-restart" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected '[Info] after-restart' after Close/Start, got %v", logged)
	}
}

func TestLogHandlerLIFORestore(t *testing.T) {
	mockCtl := gomock.NewController(t)
	defer mockCtl.Finish()

	var logsA, logsB []string
	handlerA := mocks.NewLogHandler(mockCtl)
	handlerA.EXPECT().Handle(gomock.Any()).AnyTimes().DoAndReturn(func(msg clog.Message) {
		logsA = append(logsA, msg.String())
	})
	handlerB := mocks.NewLogHandler(mockCtl)
	handlerB.EXPECT().Handle(gomock.Any()).AnyTimes().DoAndReturn(func(msg clog.Message) {
		logsB = append(logsB, msg.String())
	})

	prevCreator := log.HandlerCreators[log.LogType_Console]
	t.Cleanup(func() {
		log.HandlerCreators[log.LogType_Console] = prevCreator
	})
	next := 0
	log.HandlerCreators[log.LogType_Console] = func(lt log.LogType, options log.HandlerCreatorOptions) (clog.Handler, error) {
		next++
		if next == 1 {
			return handlerA, nil
		}
		return handlerB, nil
	}

	loggerA, err := log.New(context.Background(), &log.Config{
		ErrorLogLevel: clog.Severity_Info,
		ErrorLogType:  log.LogType_Console,
		AccessLogType: log.LogType_None,
	})
	common.Must(err)
	defer func() { _ = loggerA.Close() }()

	loggerB, err := log.New(context.Background(), &log.Config{
		ErrorLogLevel: clog.Severity_Info,
		ErrorLogType:  log.LogType_Console,
		AccessLogType: log.LogType_None,
	})
	common.Must(err)

	clog.Record(&clog.GeneralMessage{Severity: clog.Severity_Info, Content: "to-B"})
	common.Must(loggerB.Close())
	clog.Record(&clog.GeneralMessage{Severity: clog.Severity_Info, Content: "restored-A"})

	if len(logsB) == 0 || logsB[len(logsB)-1] != "[Info] to-B" {
		t.Fatalf("expected loggerB to receive 'to-B', got %v", logsB)
	}
	if len(logsA) == 0 || logsA[len(logsA)-1] != "[Info] restored-A" {
		t.Fatalf("expected loggerA to be restored after loggerB.Close(), got %v", logsA)
	}
}

func TestConcurrentStartCloseNeverLeavesInactiveHandlerRegistered(t *testing.T) {
	var mu sync.Mutex
	var baseLogs []string
	baseHandler := &recordingHandler{onHandle: func(s string) {
		mu.Lock()
		baseLogs = append(baseLogs, s)
		mu.Unlock()
	}}
	clog.RegisterHandler(baseHandler)
	t.Cleanup(func() { clog.UnregisterHandler(baseHandler) })

	prevCreator := log.HandlerCreators[log.LogType_Console]
	t.Cleanup(func() {
		log.HandlerCreators[log.LogType_Console] = prevCreator
	})
	log.HandlerCreators[log.LogType_Console] = func(lt log.LogType, options log.HandlerCreatorOptions) (clog.Handler, error) {
		return &recordingHandler{}, nil
	}

	logger, err := log.New(context.Background(), &log.Config{
		ErrorLogLevel: clog.Severity_Info,
		ErrorLogType:  log.LogType_Console,
		AccessLogType: log.LogType_None,
	})
	common.Must(err)

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 50 {
				_ = logger.Start()
			}
		}()
		go func() {
			defer wg.Done()
			for range 50 {
				_ = logger.Close()
			}
		}()
	}
	wg.Wait()
	common.Must(logger.Close())

	clog.Record(&clog.GeneralMessage{Severity: clog.Severity_Info, Content: "after-storm"})
	mu.Lock()
	got := append([]string(nil), baseLogs...)
	mu.Unlock()
	if len(got) == 0 || got[len(got)-1] != "[Info] after-storm" {
		t.Fatalf("base handler did not receive log after final Close(); inactive logger stayed on stack: %v", got)
	}
}

type recordingHandler struct {
	onHandle func(string)
}

func (h *recordingHandler) Handle(msg clog.Message) {
	if h.onHandle != nil {
		h.onHandle(msg.String())
	}
}
