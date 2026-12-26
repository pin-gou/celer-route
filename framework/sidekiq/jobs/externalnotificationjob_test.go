package jobs

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/extnotify"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type noopJobLogger struct{ schemas.Logger }

func (noopJobLogger) Debug(string, ...any) {}
func (noopJobLogger) Info(string, ...any)  {}
func (noopJobLogger) Warn(string, ...any)  {}
func (noopJobLogger) Error(string, ...any) {}

func TestExternalNotificationDeliveryJobDrainsDueRowsAndMarksDisabledNoNetwork(t *testing.T) {
	store, err := configstore.NewConfigStore(context.Background(), &configstore.Config{
		Enabled: true,
		Type:    configstore.ConfigStoreTypeSQLite,
		Config:  &configstore.SQLiteConfig{Path: filepath.Join(t.TempDir(), "config.db")},
	}, noopJobLogger{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close(context.Background()) })

	ctx := context.Background()
	require.NoError(t, store.CreateExternalNotificationDelivery(ctx, &tables.TableExternalNotificationDelivery{
		Channel:   tables.ExternalNotificationChannelSlack,
		EventType: "alert.error_rate",
		Recipient: "slack",
		Body:      "safe text",
		Status:    tables.ExternalNotificationStatusQueued,
	}))

	// Config nil => all channels disabled. Draining must record disabled with
	// zero network calls.
	svc := extnotify.NewService(store, nil, noopJobLogger{})
	job := NewExternalNotificationDeliveryJob(svc, noopJobLogger{})
	metadata, err := job.Handle(ctx, tables.TableSidekiqJob{}, nil)
	require.NoError(t, err)
	var summary extnotify.ProcessSummary
	require.NoError(t, json.Unmarshal([]byte(metadata), &summary))
	assert.Equal(t, 1, summary.Processed)
	assert.Equal(t, 1, summary.Disabled)

	rows, _, err := store.ListExternalNotificationDeliveries(ctx, configstore.ExternalNotificationDeliveriesQueryParams{})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, tables.ExternalNotificationStatusDisabled, rows[0].Status)
	assert.NotEmpty(t, rows[0].LastError)
	assert.WithinDuration(t, time.Now().UTC(), rows[0].UpdatedAt, time.Minute)
}
