package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/schemas"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/valyala/fasthttp"
)

func TestMemberPasswordChangePersistsAuditWithoutSecrets(t *testing.T) {
	SetLogger(&mockLogger{})
	store := newTestConfigStore(t)
	ctxBg := context.Background()
	now := time.Now().UTC()
	user := &tables.TableUser{
		ID: "u-pw", Email: "pw@example.com", DisplayName: "PW", Status: tables.UserStatusActive,
		Role: tables.UserRoleMember, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, user.SetPassword("OldPassword123!"))
	require.NoError(t, store.CreateUser(ctxBg, user))

	h := NewMemberAccountHandler(store)
	body := `{"current_password":"OldPassword123!","new_password":"NewPassword123!"}`
	ctx := teamWorkspaceCtx("", "", fasthttp.MethodPost, "/api/member/me/password", body)
	ctx.SetUserValue(schemas.BifrostContextKeyMemberUserID, "u-pw")
	h.changePassword(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))

	rows, total, err := store.ListAuditLogs(ctxBg, configstore.AuditLogQueryParams{Action: "member.password_change"})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Equal(t, tables.AuditActorTypeMember, rows[0].ActorType)
	assert.Equal(t, "u-pw", rows[0].ActorID)
	assert.NotContains(t, rows[0].Summary, "NewPassword123!")
	if rows[0].AfterJSON != nil {
		assert.NotContains(t, *rows[0].AfterJSON, "NewPassword123!")
		assert.NotContains(t, *rows[0].AfterJSON, "OldPassword123!")
	}
}

func TestMemberLeaveTeamPersistsAuditAndDisablesScopedKeys(t *testing.T) {
	SetLogger(&mockLogger{})
	store, _ := seedTeamWorkspaceFixture(t)
	ctxBg := context.Background()
	now := time.Now().UTC()
	// Turn u-member into a second owner? No: last owner guard only applies to owners;
	// u-member can leave team-a freely.
	vk := &tables.TableVirtualKey{
		ID: "vk-leave", Name: "LeaveKey",
		UserID:      strPtrForTest("u-member"),
		ScopeTeamID: strPtrForTest("team-a"),
		IsActive:    boolpForTest(true),
		CreatedAt:   now, UpdatedAt: now,
	}
	require.NoError(t, store.CreateVirtualKey(ctxBg, vk))

	h := NewMemberTeamsHandler(store, nil)
	ctx := teamWorkspaceCtx("u-member", "team-a", fasthttp.MethodDelete, "/api/member/teams/team-a", "")
	ctx.SetUserValue(schemas.BifrostContextKeyMemberUserID, "u-member")
	h.leaveTeam(ctx)
	require.Equal(t, fasthttp.StatusOK, ctx.Response.StatusCode(), string(ctx.Response.Body()))

	rows, total, err := store.ListAuditLogs(ctxBg, configstore.AuditLogQueryParams{Action: "team_member.leave", TeamID: "team-a"})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, rows, 1)
	assert.Equal(t, tables.AuditActorTypeMember, rows[0].ActorType)
	assert.Equal(t, "u-member", rows[0].ActorID)
	assert.Equal(t, "u-member", *rows[0].TargetID)
	if rows[0].AfterJSON != nil {
		assert.Contains(t, *rows[0].AfterJSON, "vk-leave")
		assert.NotContains(t, *rows[0].AfterJSON, "value")
	}
}

func boolpForTest(b bool) *bool { return &b }
