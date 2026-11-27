package governance

import (
	"testing"

	configstoreTables "github.com/pin-gou/celer-route/framework/configstore/tables"
)

// TestUserModelConfigScopeRegistered pins P1-6a: OSS registers the user scope
// for model configs so member-level, per-model budgets/rate limits can be
// created. Without the registration TableModelConfig.BeforeSave rejects the row.
func TestUserModelConfigScopeRegistered(t *testing.T) {
	if !configstoreTables.IsValidModelConfigScope(configstoreTables.ModelConfigScopeUser) {
		t.Fatalf("expected scope %q to be valid in OSS", configstoreTables.ModelConfigScopeUser)
	}
}
