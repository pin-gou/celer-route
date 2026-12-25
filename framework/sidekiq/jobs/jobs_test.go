package jobs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAlertNotificationDeadPathRemoved guards the S1 cleanup: the unused
// alert_notification sidekiq job used to be registered in server.go even
// though nothing ever enqueued it. The hard-threshold budget.exceeded event
// is emitted inline by AlertEvaluator (deduped per budget cooldown), so the
// dead job must not be reintroduced here without a real enqueue path.
func TestAlertNotificationDeadPathRemoved(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read jobs package dir: %v", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(".", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		content := string(data)
		if strings.Contains(content, "alert_notification") || strings.Contains(content, "AlertNotificationJob") {
			t.Errorf("dead alert_notification job remains referenced in %s", name)
		}
	}
}
