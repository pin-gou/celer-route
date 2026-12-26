package logstore

import (
	"context"
	"testing"
	"time"
)

func TestSearchLogsLogIDsAndMemberProjectionSQLite(t *testing.T) {
	store := newTestSQLiteStore(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	userID := "u-1"

	seed := []*Log{
		{
			ID: "proj-a", Timestamp: base, CreatedAt: base,
			Object: "chat.completion", Provider: "openai", Model: "gpt-4o", Status: "error",
			UserID: &userID, CostAccuracy: CostAccuracyGatewayEstimated,
			StopReason: ptrStr("length"), PayloadStripped: true,
			ErrorDetails: `{"status_code":402,"error":{"message":"quota"}}`,
		},
		{
			ID: "proj-b", Timestamp: base.Add(time.Minute), CreatedAt: base.Add(time.Minute),
			Object: "chat.completion", Provider: "openai", Model: "gpt-4o", Status: "success",
			UserID: &userID,
		},
	}
	for _, row := range seed {
		if err := store.Create(ctx, row); err != nil {
			t.Fatalf("create %s: %v", row.ID, err)
		}
	}

	// LogIDs is applied in SQL and MemberProjection adds the audit-side scalar columns.
	res, err := store.SearchLogs(ctx, SearchFilters{UserIDs: []string{userID}, LogIDs: []string{"proj-a"}, MemberProjection: true}, PaginationOptions{Limit: 10})
	if err != nil {
		t.Fatalf("SearchLogs: %v", err)
	}
	if len(res.Logs) != 1 || res.Logs[0].ID != "proj-a" || res.Pagination.TotalCount != 1 {
		t.Fatalf("want only proj-a, got %+v total=%d", res.Logs, res.Pagination.TotalCount)
	}
	got := res.Logs[0]
	if got.CostAccuracy != CostAccuracyGatewayEstimated || got.StopReason == nil || *got.StopReason != "length" || !got.PayloadStripped {
		t.Fatalf("member projection fields missing: %+v", got)
	}
	if got.ErrorDetailsParsed == nil || got.ErrorDetailsParsed.StatusCode == nil || *got.ErrorDetailsParsed.StatusCode != 402 {
		t.Fatalf("member projection error_details missing: %+v", got.ErrorDetailsParsed)
	}

	// LogIDs never matches a row outside the user's scope.
	foreignUser := "u-2"
	if err := store.Create(ctx, &Log{
		ID: "proj-foreign", Timestamp: base.Add(2 * time.Minute), CreatedAt: base.Add(2 * time.Minute),
		Object: "chat.completion", Provider: "openai", Model: "gpt-4o", Status: "success", UserID: &foreignUser,
	}); err != nil {
		t.Fatalf("create foreign: %v", err)
	}
	scoped, err := store.SearchLogs(ctx, SearchFilters{UserIDs: []string{userID}, LogIDs: []string{"proj-foreign"}, MemberProjection: true}, PaginationOptions{Limit: 10})
	if err != nil {
		t.Fatalf("SearchLogs scoped: %v", err)
	}
	if len(scoped.Logs) != 0 || scoped.Pagination.TotalCount != 0 {
		t.Fatalf("scoped LogIDs leaked foreign row: %+v", scoped.Logs)
	}

	// LogIDs forces the raw path (matviews have no id column).
	if canUseMatViewFilters(SearchFilters{LogIDs: []string{"proj-a"}, UserIDs: []string{userID}}) {
		t.Fatal("LogIDs must disable the matview path")
	}
}

func ptrStr(s string) *string { return &s }
