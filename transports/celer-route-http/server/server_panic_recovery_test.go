package server

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/modelcatalog"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
)

type panicCaptureLogger struct {
	mu     sync.Mutex
	errors []string
}

func (l *panicCaptureLogger) Debug(string, ...any) {}
func (l *panicCaptureLogger) Info(string, ...any)  {}
func (l *panicCaptureLogger) Warn(string, ...any)  {}
func (l *panicCaptureLogger) Error(msg string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.errors = append(l.errors, fmt.Sprintf(msg, args...))
}
func (l *panicCaptureLogger) Fatal(string, ...any)                   {}
func (l *panicCaptureLogger) SetLevel(schemas.LogLevel)              {}
func (l *panicCaptureLogger) SetOutputType(schemas.LoggerOutputType) {}
func (l *panicCaptureLogger) LogHTTPRequest(schemas.LogLevel, string) schemas.LogEventBuilder {
	return schemas.NoopLogEvent
}

func (l *panicCaptureLogger) errorMessages() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, len(l.errors))
	copy(out, l.errors)
	return out
}

func TestRecoverServerGoroutinePanic_LogsStackAndDoesNotPropagate(t *testing.T) {
	prevLogger := logger
	rec := &panicCaptureLogger{}
	logger = rec
	defer func() { logger = prevLogger }()

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer recoverServerGoroutinePanic("server-test-label")
		panic("server boom")
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("goroutine did not return after panic (recovery did not complete)")
	}

	msgs := rec.errorMessages()
	if len(msgs) != 1 {
		t.Fatalf("expected exactly one error log, got %d: %v", len(msgs), msgs)
	}
	if !strings.Contains(msgs[0], "server-test-label") {
		t.Errorf("expected log to contain label, got: %s", msgs[0])
	}
	if !strings.Contains(msgs[0], "server boom") {
		t.Errorf("expected log to contain panic value, got: %s", msgs[0])
	}
	if !strings.Contains(msgs[0], "goroutine ") || !strings.Contains(msgs[0], ".go:") {
		t.Errorf("expected log to contain a stack trace, got: %s", msgs[0])
	}
}

// TestFetchAndStoreLiveForKey_RecoversGoroutinePanic exercises both
// list-models goroutines with a nil Client: dereferencing it panics, and the
// test proves the panic is recovered, wg.Wait still returns (no hang), and the
// panic is logged with the provider/key identifiers plus a stack trace.
func TestFetchAndStoreLiveForKey_RecoversGoroutinePanic(t *testing.T) {
	prevLogger := logger
	rec := &panicCaptureLogger{}
	logger = rec
	defer func() { logger = prevLogger }()

	s := &BifrostHTTPServer{
		Config: &lib.Config{
			ModelCatalog: modelcatalog.NewTestCatalog(nil),
			Providers: map[schemas.ModelProvider]configstore.ProviderConfig{
				"custom-provider": {},
			},
		},
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		s.FetchAndStoreLiveForKey(context.Background(), "custom-provider", "key-1")
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("FetchAndStoreLiveForKey blocked after goroutine panic (wg.Done skipped)")
	}

	msgs := rec.errorMessages()
	if len(msgs) < 2 {
		t.Fatalf("expected both list-models goroutines to log a recovered panic, got %d: %v", len(msgs), msgs)
	}
	joined := strings.Join(msgs, "\n")
	if !strings.Contains(joined, "custom-provider") {
		t.Errorf("expected panic logs to identify the provider, got: %s", joined)
	}
	if !strings.Contains(joined, "key-1") {
		t.Errorf("expected panic logs to identify the key ID, got: %s", joined)
	}
	if !strings.Contains(joined, "goroutine ") || !strings.Contains(joined, ".go:") {
		t.Errorf("expected panic logs to contain a stack trace, got: %s", joined)
	}
}
