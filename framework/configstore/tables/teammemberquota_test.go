package tables

import (
	"testing"
	"time"
)

func TestTableTeamMemberQuotaBeforeSaveValidation(t *testing.T) {
	now := time.Now().UTC()
	q := &TableTeamMemberQuota{
		TeamID: "team-a", UserID: "user-1", MaxLimit: 10, ResetDuration: "1d",
		CreatedAt: now, LastReset: now, UpdatedAt: now,
	}
	if err := q.BeforeSave(nil); err != nil {
		t.Fatalf("valid quota rejected: %v", err)
	}
	if q.ID == "" {
		t.Fatal("BeforeSave should generate an id")
	}

	cases := []struct {
		name string
		mod  func(*TableTeamMemberQuota)
	}{
		{"missing team", func(q *TableTeamMemberQuota) { q.TeamID = "" }},
		{"missing user", func(q *TableTeamMemberQuota) { q.UserID = "" }},
		{"bad duration", func(q *TableTeamMemberQuota) { q.ResetDuration = "nope" }},
		{"zero duration", func(q *TableTeamMemberQuota) { q.ResetDuration = "0s" }},
		{"negative limit", func(q *TableTeamMemberQuota) { q.MaxLimit = -1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := *q
			bad.ID = ""
			tc.mod(&bad)
			if err := bad.BeforeSave(nil); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestTableTeamMemberQuotaWindowStartAndResetTarget(t *testing.T) {
	anchor := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	q := &TableTeamMemberQuota{
		TeamID: "team-a", UserID: "user-1", MaxLimit: 10, ResetDuration: "1h",
		CreatedAt: anchor, LastReset: anchor,
	}
	if target := q.ResetTarget(anchor.Add(30 * time.Minute)); target != nil {
		t.Fatalf("window still open, got target %s", target)
	}
	target := q.ResetTarget(anchor.Add(90 * time.Minute))
	if target == nil || !target.Equal(anchor.Add(time.Hour)) {
		t.Fatalf("want lattice boundary %s, got %v", anchor.Add(time.Hour), target)
	}
	// Advancing LastReset to the boundary closes the window; long idle jumps
	// collapse directly to the latest boundary (no perpetual-due spin).
	q.LastReset = *target
	if next := q.ResetTarget(anchor.Add(90 * time.Minute)); next != nil {
		t.Fatalf("expected no reset immediately after advancing boundary, got %s", next)
	}
	next := q.ResetTarget(anchor.Add(3*time.Hour + 5*time.Minute))
	if next == nil || !next.Equal(anchor.Add(3*time.Hour)) {
		t.Fatalf("want collapsed boundary %s, got %v", anchor.Add(3*time.Hour), next)
	}
}
