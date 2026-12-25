package mcp

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
)

// recordingLogger captures the formatted error messages emitted during a test
// so recovery behaviour (log content, stack trace, redaction) can be asserted.
type recordingLogger struct {
	mu     sync.Mutex
	errors []string
}

func (l *recordingLogger) Debug(msg string, args ...any) {}
func (l *recordingLogger) Info(msg string, args ...any)  {}
func (l *recordingLogger) Warn(msg string, args ...any)  {}
func (l *recordingLogger) Error(msg string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.errors = append(l.errors, fmt.Sprintf(msg, args...))
}
func (l *recordingLogger) Fatal(msg string, args ...any)          {}
func (l *recordingLogger) SetLevel(schemas.LogLevel)              {}
func (l *recordingLogger) SetOutputType(schemas.LoggerOutputType) {}
func (l *recordingLogger) LogHTTPRequest(schemas.LogLevel, string) schemas.LogEventBuilder {
	return schemas.NoopLogEvent
}

func (l *recordingLogger) errorMessages() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, len(l.errors))
	copy(out, l.errors)
	return out
}

func TestRecoverGoroutinePanic_LogsStackAndDoesNotPropagate(t *testing.T) {
	rec := &recordingLogger{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer recoverGoroutinePanic(rec, "unit-test-label")
		panic("boom")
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
	if !strings.Contains(msgs[0], "unit-test-label") {
		t.Errorf("expected log to contain label, got: %s", msgs[0])
	}
	if !strings.Contains(msgs[0], "boom") {
		t.Errorf("expected log to contain panic value, got: %s", msgs[0])
	}
	if !strings.Contains(msgs[0], "goroutine ") || !strings.Contains(msgs[0], ".go:") {
		t.Errorf("expected log to contain a stack trace, got: %s", msgs[0])
	}
}

func TestRecoverGoroutinePanic_RedactsSecretVarPanicValue(t *testing.T) {
	rec := &recordingLogger{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer recoverGoroutinePanic(rec, "secret-label")
		panic(*schemas.NewSecretVar("sk-super-secret-value"))
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("goroutine did not return after panic")
	}

	msgs := rec.errorMessages()
	if len(msgs) != 1 {
		t.Fatalf("expected exactly one error log, got %d: %v", len(msgs), msgs)
	}
	if strings.Contains(msgs[0], "sk-super-secret-value") {
		t.Fatalf("panic log leaked a SecretVar value: %s", msgs[0])
	}
}

type panicOnForceRefreshCredStore struct {
	*fakeAdminCredStore
}

func (p *panicOnForceRefreshCredStore) ForceRefresh(*schemas.BifrostContext, *schemas.MCPClientConfig) error {
	panic("force refresh panic")
}

func TestTriggerBackgroundReconnect_RecoversPanicAndUnblocksResultChannel(t *testing.T) {
	rec := &recordingLogger{}
	m := &ToolsManager{
		clientManager: &MockClientManager{},
		credStore:     &panicOnForceRefreshCredStore{fakeAdminCredStore: &fakeAdminCredStore{}},
		logger:        rec,
	}
	config := &schemas.MCPClientConfig{ID: "client-1", Name: "client-one"}

	result := m.triggerBackgroundReconnect(config)
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("expected an error after background reconnect panic, got nil")
		}
		if !strings.Contains(err.Error(), "panicked") {
			t.Errorf("expected panic-derived error, got: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("triggerBackgroundReconnect result channel blocked after goroutine panic")
	}

	msgs := rec.errorMessages()
	if len(msgs) != 1 {
		t.Fatalf("expected exactly one panic log, got %d: %v", len(msgs), msgs)
	}
	if !strings.Contains(msgs[0], "client-one") {
		t.Errorf("expected log to identify the client, got: %s", msgs[0])
	}
	if !strings.Contains(msgs[0], "goroutine ") {
		t.Errorf("expected log to contain stack trace, got: %s", msgs[0])
	}
}

func TestAgentParallelToolExecution_RecoversPanicAndSendsFailedToolResult(t *testing.T) {
	toolCall := func(id, name string) schemas.ChatAssistantMessageToolCall {
		return schemas.ChatAssistantMessageToolCall{
			ID: schemas.Ptr(id),
			Function: schemas.ChatAssistantMessageToolCallFunction{
				Name:      schemas.Ptr(name),
				Arguments: `{}`,
			},
		}
	}

	initialResponse := &schemas.BifrostChatResponse{
		Choices: []schemas.BifrostResponseChoice{
			{
				FinishReason: schemas.Ptr("tool_calls"),
				ChatNonStreamResponseChoice: &schemas.ChatNonStreamResponseChoice{
					Message: &schemas.ChatMessage{
						Role: schemas.ChatMessageRoleAssistant,
						ChatAssistantMessage: &schemas.ChatAssistantMessage{
							ToolCalls: []schemas.ChatAssistantMessageToolCall{
								toolCall("call-ok", "ok_tool"),
								toolCall("call-boom", "boom_tool"),
							},
						},
					},
				},
			},
		},
	}

	var capturedReq *schemas.BifrostChatRequest
	makeReq := func(ctx *schemas.BifrostContext, req *schemas.BifrostChatRequest) (*schemas.BifrostChatResponse, *schemas.BifrostError) {
		capturedReq = req
		return &schemas.BifrostChatResponse{
			Choices: []schemas.BifrostResponseChoice{
				{
					FinishReason: schemas.Ptr("stop"),
					ChatNonStreamResponseChoice: &schemas.ChatNonStreamResponseChoice{
						Message: &schemas.ChatMessage{
							Role:    schemas.ChatMessageRoleAssistant,
							Content: &schemas.ChatMessageContent{ContentStr: schemas.Ptr("done")},
						},
					},
				},
			},
		}, nil
	}

	executeToolFunc := func(ctx *schemas.BifrostContext, req *schemas.BifrostMCPRequest) (*schemas.BifrostMCPResponse, error) {
		if req.ChatAssistantMessageToolCall != nil && req.ChatAssistantMessageToolCall.Function.Name != nil &&
			*req.ChatAssistantMessageToolCall.Function.Name == "boom_tool" {
			panic("tool execution panic")
		}
		toolCallID := ""
		if req.ChatAssistantMessageToolCall != nil && req.ChatAssistantMessageToolCall.ID != nil {
			toolCallID = *req.ChatAssistantMessageToolCall.ID
		}
		return &schemas.BifrostMCPResponse{
			ChatMessage: &schemas.ChatMessage{
				Role: schemas.ChatMessageRoleTool,
				ChatToolMessage: &schemas.ChatToolMessage{
					ToolCallID: &toolCallID,
				},
				Content: &schemas.ChatMessageContent{ContentStr: schemas.Ptr("ok")},
			},
		}, nil
	}

	rec := &recordingLogger{}
	executor := &AgentModeExecutor{logger: rec}
	ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
	originalReq := &schemas.BifrostChatRequest{
		Provider: schemas.OpenAI,
		Model:    "gpt-4",
		Input: []schemas.ChatMessage{
			{
				Role:    schemas.ChatMessageRoleUser,
				Content: &schemas.ChatMessageContent{ContentStr: schemas.Ptr("run tools")},
			},
		},
	}

	result, err := executor.ExecuteAgentForChatRequest(ctx, 10, originalReq, initialResponse, makeReq, nil, executeToolFunc, &MockAutoClientManager{})
	if err != nil {
		t.Fatalf("unexpected agent error: %v", err)
	}
	if result == nil {
		t.Fatal("expected a final response")
	}
	if capturedReq == nil {
		t.Fatal("expected the agent loop to continue with tool results")
	}

	foundPanickedResult := false
	for _, msg := range capturedReq.Input {
		if msg.Content != nil && msg.Content.ContentStr != nil && strings.Contains(*msg.Content.ContentStr, "tool execution panicked") {
			foundPanickedResult = true
		}
	}
	if !foundPanickedResult {
		t.Errorf("expected a failed tool result message for the panicked tool call, got input: %+v", capturedReq.Input)
	}

	msgs := rec.errorMessages()
	if len(msgs) != 1 {
		t.Fatalf("expected exactly one panic log, got %d: %v", len(msgs), msgs)
	}
	if !strings.Contains(msgs[0], "boom_tool") {
		t.Errorf("expected log to identify the tool, got: %s", msgs[0])
	}
	if !strings.Contains(msgs[0], "goroutine ") {
		t.Errorf("expected log to contain stack trace, got: %s", msgs[0])
	}
}
