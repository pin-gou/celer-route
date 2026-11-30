package logging

import (
	"context"
	"testing"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/logstore"
)

// TestResolveLogUserIdentity pins the LLM log path's attribution source: the
// governance-resolved user key on the context, with the user name deliberately
// left empty (reports join on user_id; resolving a name would cost a store
// lookup per request).
func TestResolveLogUserIdentity(t *testing.T) {
	t.Run("reads the governance user id from context", func(t *testing.T) {
		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
		ctx.SetValue(schemas.BifrostContextKeyGovernanceUserID, "user-42")

		userID, userName := resolveLogUserIdentity(ctx)
		if userID != "user-42" {
			t.Fatalf("expected user id %q, got %q", "user-42", userID)
		}
		if userName != "" {
			t.Fatalf("expected empty user name (resolved lazily by reports), got %q", userName)
		}
	})

	t.Run("returns empty identity when context carries none", func(t *testing.T) {
		ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)

		userID, userName := resolveLogUserIdentity(ctx)
		if userID != "" || userName != "" {
			t.Fatalf("expected empty identity, got (%q, %q)", userID, userName)
		}
	})
}

// TestApplyOutputFieldsToEntryStampsResolvedUser verifies the resolved identity
// reaches the log row: user_id is set, user_name stays nil while empty.
func TestApplyOutputFieldsToEntryStampsResolvedUser(t *testing.T) {
	ctx := schemas.NewBifrostContext(context.Background(), schemas.NoDeadline)
	ctx.SetValue(schemas.BifrostContextKeyGovernanceUserID, "user-42")
	userID, userName := resolveLogUserIdentity(ctx)

	entry := &logstore.Log{}
	applyOutputFieldsToEntry(entry, "", "", "", "", "", "", "", "", "", "", "", "", "", userID, userName, "", "", 0, 0, nil)

	if entry.UserID == nil || *entry.UserID != "user-42" {
		t.Fatalf("expected user_id %q, got %#v", "user-42", entry.UserID)
	}
	if entry.UserName != nil {
		t.Fatalf("expected user_name to stay nil, got %#v", entry.UserName)
	}
}
