package logging

import (
	"context"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/logstore"
)

func newCostAccuracyTestPlugin(t *testing.T) (*LoggerPlugin, logstore.LogStore) {
	t.Helper()
	store := newTestStore(t)
	plugin, err := Init(context.Background(), &Config{}, testLogger{}, store, nil, nil)
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	return plugin, store
}

func cleanupCostAccuracyPlugin(t *testing.T, plugin *LoggerPlugin) {
	t.Helper()
	if err := plugin.Cleanup(); err != nil {
		t.Fatalf("Cleanup() error = %v", err)
	}
}

// TestClassifyLogCostAccuracy covers the three-band truth table directly:
// provider usage wins, gateway-estimated token counters without provider
// usage map to gateway_estimated, and neither maps to unknown.
func TestClassifyLogCostAccuracy(t *testing.T) {
	cases := []struct {
		name  string
		entry *logstore.Log
		want  string
	}{
		{
			name: "provider usage",
			entry: &logstore.Log{
				TokenUsageParsed: &schemas.BifrostLLMUsage{PromptTokens: 10, TotalTokens: 10},
			},
			want: logstore.CostAccuracyProviderReported,
		},
		{
			name: "gateway estimated token counters",
			entry: &logstore.Log{
				PromptTokens: 10,
				TotalTokens:  10,
			},
			want: logstore.CostAccuracyGatewayEstimated,
		},
		{
			name:  "neither",
			entry: &logstore.Log{},
			want:  logstore.CostAccuracyUnknown,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyLogCostAccuracy(tc.entry); got != tc.want {
				t.Fatalf("classifyLogCostAccuracy() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestPostLLMHookWritesProviderReportedCostAccuracy pins the success path: a
// provider response that carried usage stamps logs.cost_accuracy as
// provider_reported so gateway-delta accuracy filters can find the row.
func TestPostLLMHookWritesProviderReportedCostAccuracy(t *testing.T) {
	plugin, store := newCostAccuracyTestPlugin(t)
	ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
	ctx.SetValue(schemas.BifrostContextKeyRequestID, "req-cost-accuracy-provider")

	_, _, err := plugin.PreLLMHook(ctx, &schemas.BifrostRequest{
		RequestType: schemas.ChatCompletionRequest,
		ChatRequest: &schemas.BifrostChatRequest{
			Provider: schemas.OpenAI,
			Model:    "gpt-4o",
			Params:   &schemas.ChatParameters{},
		},
	})
	if err != nil {
		t.Fatalf("PreLLMHook() error = %v", err)
	}

	usage := &schemas.BifrostLLMUsage{PromptTokens: 100, CompletionTokens: 50, TotalTokens: 150}
	result := &schemas.BifrostResponse{
		ChatResponse: &schemas.BifrostChatResponse{
			Usage: usage,
			ExtraFields: schemas.BifrostResponseExtraFields{
				RequestType:            schemas.ChatCompletionRequest,
				Provider:               schemas.OpenAI,
				OriginalModelRequested: "gpt-4o",
				ResolvedModelUsed:      "gpt-4o",
			},
		},
	}
	if _, _, err := plugin.PostLLMHook(ctx, result, nil); err != nil {
		t.Fatalf("PostLLMHook() error = %v", err)
	}
	cleanupCostAccuracyPlugin(t, plugin)

	entry, err := store.FindByID(context.Background(), "req-cost-accuracy-provider")
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}
	if entry.CostAccuracy != logstore.CostAccuracyProviderReported {
		t.Fatalf("cost_accuracy = %q, want %q", entry.CostAccuracy, logstore.CostAccuracyProviderReported)
	}
	_ = store.Close(context.Background())
}

// TestPostLLMHookWritesUnknownCostAccuracyWhenNoUsageOrEstimate pins the
// failure path with no provider usage and no gateway token estimate.
func TestPostLLMHookWritesUnknownCostAccuracyWhenNoUsageOrEstimate(t *testing.T) {
	plugin, store := newCostAccuracyTestPlugin(t)
	ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
	ctx.SetValue(schemas.BifrostContextKeyRequestID, "req-cost-accuracy-unknown")

	_, _, err := plugin.PreLLMHook(ctx, &schemas.BifrostRequest{
		RequestType: schemas.ChatCompletionRequest,
		ChatRequest: &schemas.BifrostChatRequest{
			Provider: schemas.OpenAI,
			Model:    "gpt-4o",
			Params:   &schemas.ChatParameters{},
		},
	})
	if err != nil {
		t.Fatalf("PreLLMHook() error = %v", err)
	}
	status := 500
	bifrostErr := &schemas.BifrostError{
		IsBifrostError: true,
		StatusCode:     &status,
		Error:          &schemas.ErrorField{Message: "upstream failed"},
		ExtraFields: schemas.BifrostErrorExtraFields{
			RequestType:            schemas.ChatCompletionRequest,
			Provider:               schemas.OpenAI,
			OriginalModelRequested: "gpt-4o",
			ResolvedModelUsed:      "gpt-4o",
		},
	}
	if _, _, err := plugin.PostLLMHook(ctx, nil, bifrostErr); err != nil {
		t.Fatalf("PostLLMHook() error = %v", err)
	}
	cleanupCostAccuracyPlugin(t, plugin)

	entry, err := store.FindByID(context.Background(), "req-cost-accuracy-unknown")
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}
	if entry.CostAccuracy != logstore.CostAccuracyUnknown {
		t.Fatalf("cost_accuracy = %q, want %q", entry.CostAccuracy, logstore.CostAccuracyUnknown)
	}
	_ = store.Close(context.Background())
}

// TestUpdateLogEntryWritesCostAccuracy pins the update path: the update map
// must carry the accuracy band for both provider-reported usage and
// gateway-estimated token counters.
func TestUpdateLogEntryWritesCostAccuracy(t *testing.T) {
	tests := []struct {
		name string
		data UpdateLogData
		want string
	}{
		{
			name: "provider usage",
			data: UpdateLogData{
				Status:     "success",
				TokenUsage: &schemas.BifrostLLMUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
			},
			want: logstore.CostAccuracyProviderReported,
		},
		{
			name: "gateway estimated tokens",
			data: UpdateLogData{
				Status:             "cancelled",
				HasEstimatedTokens: true,
			},
			want: logstore.CostAccuracyGatewayEstimated,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			plugin, store := newCostAccuracyTestPlugin(t)
			defer store.Close(context.Background())
			requestID := "req-cost-accuracy-update"
			now := time.Now().UTC()
			if err := plugin.store.CreateIfNotExists(context.Background(), &logstore.Log{
				ID:        requestID,
				Timestamp: now,
				CreatedAt: now,
				Object:    string(schemas.ChatCompletionRequest),
				Provider:  string(schemas.OpenAI),
				Model:     "gpt-4o",
				Status:    logStatusProcessing,
			}); err != nil {
				t.Fatalf("CreateIfNotExists() error = %v", err)
			}
			data := tc.data
			if err := plugin.updateLogEntry(context.Background(), requestID, "", "", 0, "", "", "", "", 0, nil, "", &data, false); err != nil {
				t.Fatalf("updateLogEntry() error = %v", err)
			}
			entry, err := store.FindByID(context.Background(), requestID)
			if err != nil {
				t.Fatalf("FindByID() error = %v", err)
			}
			if entry.CostAccuracy != tc.want {
				t.Fatalf("cost_accuracy = %q, want %q", entry.CostAccuracy, tc.want)
			}
		})
	}
}

// TestLegacyRowsKeepUnknownCostAccuracy pins that rows created without the
// new writer keep the column default instead of being migrated/backfilled.
func TestLegacyRowsKeepUnknownCostAccuracy(t *testing.T) {
	store := newTestStore(t)
	defer store.Close(context.Background())
	now := time.Now().UTC()
	if err := store.CreateIfNotExists(context.Background(), &logstore.Log{
		ID:        "legacy-cost-accuracy",
		Timestamp: now,
		CreatedAt: now,
		Object:    string(schemas.ChatCompletionRequest),
		Provider:  string(schemas.OpenAI),
		Model:     "gpt-4o",
		Status:    "success",
	}); err != nil {
		t.Fatalf("CreateIfNotExists() error = %v", err)
	}
	entry, err := store.FindByID(context.Background(), "legacy-cost-accuracy")
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}
	if entry.CostAccuracy != logstore.CostAccuracyUnknown {
		t.Fatalf("cost_accuracy = %q, want %q", entry.CostAccuracy, logstore.CostAccuracyUnknown)
	}
}

// TestCostAccuracyFilterFindsWrittenBands exercises the gateway-delta query
// path end to end: after logging writes rows with different accuracy bands,
// the log-store filter returns exactly the matching row.
func TestCostAccuracyFilterFindsWrittenBands(t *testing.T) {
	plugin, store := newCostAccuracyTestPlugin(t)
	now := time.Now().UTC()

	// Provider-reported row written through the normal PostLLMHook path.
	ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
	ctx.SetValue(schemas.BifrostContextKeyRequestID, "req-filter-provider")
	if _, _, err := plugin.PreLLMHook(ctx, &schemas.BifrostRequest{
		RequestType: schemas.ChatCompletionRequest,
		ChatRequest: &schemas.BifrostChatRequest{
			Provider: schemas.OpenAI,
			Model:    "gpt-4o",
			Params:   &schemas.ChatParameters{},
		},
	}); err != nil {
		t.Fatalf("PreLLMHook() error = %v", err)
	}
	result := &schemas.BifrostResponse{
		ChatResponse: &schemas.BifrostChatResponse{
			Usage: &schemas.BifrostLLMUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
			ExtraFields: schemas.BifrostResponseExtraFields{
				RequestType:            schemas.ChatCompletionRequest,
				Provider:               schemas.OpenAI,
				OriginalModelRequested: "gpt-4o",
				ResolvedModelUsed:      "gpt-4o",
			},
		},
	}
	if _, _, err := plugin.PostLLMHook(ctx, result, nil); err != nil {
		t.Fatalf("PostLLMHook() error = %v", err)
	}

	// Gateway-estimated row written through the update path.
	if err := store.CreateIfNotExists(context.Background(), &logstore.Log{
		ID:        "req-filter-estimated",
		Timestamp: now,
		CreatedAt: now,
		Object:    string(schemas.ChatCompletionStreamRequest),
		Provider:  string(schemas.OpenAI),
		Model:     "gpt-4o",
		Status:    logStatusProcessing,
	}); err != nil {
		t.Fatalf("CreateIfNotExists() error = %v", err)
	}
	estimated := &UpdateLogData{Status: "cancelled", HasEstimatedTokens: true}
	if err := plugin.updateLogEntry(context.Background(), "req-filter-estimated", "", "", 0, "", "", "", "", 0, nil, "", estimated, false); err != nil {
		t.Fatalf("updateLogEntry() error = %v", err)
	}
	cleanupCostAccuracyPlugin(t, plugin)

	for band, wantID := range map[string]string{
		logstore.CostAccuracyProviderReported: "req-filter-provider",
		logstore.CostAccuracyGatewayEstimated: "req-filter-estimated",
	} {
		res, err := store.SearchLogs(context.Background(), logstore.SearchFilters{CostAccuracy: []string{band}}, logstore.PaginationOptions{Limit: 10})
		if err != nil {
			t.Fatalf("SearchLogs(%s) error = %v", band, err)
		}
		if len(res.Logs) != 1 || res.Logs[0].ID != wantID {
			t.Fatalf("SearchLogs(%s) returned %d rows (%+v), want only %s", band, len(res.Logs), res.Logs, wantID)
		}
	}
	_ = store.Close(context.Background())
}
