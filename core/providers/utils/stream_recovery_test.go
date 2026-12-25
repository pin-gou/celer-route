package utils

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	schemas "github.com/pin-gou/celer-route/core/schemas"
)

type recordingStreamLogger struct {
	mu     sync.Mutex
	errors []string
}

func (l *recordingStreamLogger) Debug(string, ...any) {}
func (l *recordingStreamLogger) Info(string, ...any)  {}
func (l *recordingStreamLogger) Warn(string, ...any)  {}
func (l *recordingStreamLogger) Error(msg string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.errors = append(l.errors, fmt.Sprintf(msg, args...))
}
func (l *recordingStreamLogger) Fatal(string, ...any)                   {}
func (l *recordingStreamLogger) SetLevel(schemas.LogLevel)              {}
func (l *recordingStreamLogger) SetOutputType(schemas.LoggerOutputType) {}
func (l *recordingStreamLogger) LogHTTPRequest(schemas.LogLevel, string) schemas.LogEventBuilder {
	return schemas.NoopLogEvent
}

func (l *recordingStreamLogger) errorMessages() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, len(l.errors))
	copy(out, l.errors)
	return out
}

func TestRecoverStreamGoroutinePanic_LogsStackAndDoesNotPropagate(t *testing.T) {
	rec := &recordingStreamLogger{}
	SetLogger(rec)
	defer SetLogger(&noopLogger{})

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer recoverStreamGoroutinePanic("stream-test-label")
		panic("stream boom")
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
	if !strings.Contains(msgs[0], "stream-test-label") {
		t.Errorf("expected log to contain label, got: %s", msgs[0])
	}
	if !strings.Contains(msgs[0], "stream boom") {
		t.Errorf("expected log to contain panic value, got: %s", msgs[0])
	}
	if !strings.Contains(msgs[0], "goroutine ") || !strings.Contains(msgs[0], ".go:") {
		t.Errorf("expected log to contain a stack trace, got: %s", msgs[0])
	}
}
