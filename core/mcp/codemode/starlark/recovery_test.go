//go:build !tinygo && !wasm

package starlark

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
)

type recordingRecoveryLogger struct {
	mu     sync.Mutex
	errors []string
}

func (l *recordingRecoveryLogger) Debug(string, ...any) {}
func (l *recordingRecoveryLogger) Info(string, ...any)  {}
func (l *recordingRecoveryLogger) Warn(string, ...any)  {}
func (l *recordingRecoveryLogger) Error(msg string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.errors = append(l.errors, fmt.Sprintf(msg, args...))
}
func (l *recordingRecoveryLogger) Fatal(string, ...any)                   {}
func (l *recordingRecoveryLogger) SetLevel(schemas.LogLevel)              {}
func (l *recordingRecoveryLogger) SetOutputType(schemas.LoggerOutputType) {}
func (l *recordingRecoveryLogger) LogHTTPRequest(schemas.LogLevel, string) schemas.LogEventBuilder {
	return schemas.NoopLogEvent
}

func (l *recordingRecoveryLogger) errorMessages() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, len(l.errors))
	copy(out, l.errors)
	return out
}

func TestRecoverStarlarkGoroutinePanic_LogsStackAndDoesNotPropagate(t *testing.T) {
	rec := &recordingRecoveryLogger{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer recoverStarlarkGoroutinePanic(rec, "starlark-test-label")
		panic("starlark boom")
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
	if !strings.Contains(msgs[0], "starlark-test-label") {
		t.Errorf("expected log to contain label, got: %s", msgs[0])
	}
	if !strings.Contains(msgs[0], "starlark boom") {
		t.Errorf("expected log to contain panic value, got: %s", msgs[0])
	}
	if !strings.Contains(msgs[0], "goroutine ") || !strings.Contains(msgs[0], ".go:") {
		t.Errorf("expected log to contain a stack trace, got: %s", msgs[0])
	}
}
