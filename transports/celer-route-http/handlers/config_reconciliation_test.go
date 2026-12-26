package handlers

import (
	"strings"
	"testing"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/reconciliation"
	"github.com/pin-gou/celer-route/transports/celer-route-http/lib"
)

func TestGetConfigDoesNotSerializeReconciliationSecrets(t *testing.T) {
	const sentinel = "SENTINEL_HANDLER_CONFIG_RECON_KEY"
	cfg := &lib.Config{
		ClientConfig: &configstore.ClientConfig{},
		Reconciliation: (&reconciliation.Config{
			UsageAPI: &reconciliation.UsageAPIConfig{
				Enabled: true,
				OpenAI:  &reconciliation.ProviderConfig{Enabled: true, APIKey: schemas.NewSecretVar(sentinel)},
			},
		}).Normalize(),
	}
	h := NewConfigHandler(storageEncryptionStubConfigManager{}, cfg)
	status, _, raw := runGetConfigForTest(t, h, false)
	if status != 200 {
		t.Fatalf("status = %d", status)
	}
	if strings.Contains(raw, sentinel) || strings.Contains(raw, "reconciliation") {
		t.Fatalf("GET /api/config must not expose reconciliation config/secrets: %s", raw)
	}
}
