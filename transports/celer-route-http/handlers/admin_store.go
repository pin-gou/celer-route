package handlers

import (
	"fmt"
	"strings"
	"time"

	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
)

// These wrappers keep optional/minimal test config stores from panicking when
// a newer method is not implemented (some handler fakes embed a nil
// ConfigStore interface). Real stores implement the ConfigStore methods.

func getAdminUserByIDSafe(store configstore.ConfigStore, ctx *fasthttp.RequestCtx, id string) (user *tables.TableAdminUser, err error) {
	if store == nil {
		return nil, nil
	}
	defer func() {
		if r := recover(); r != nil {
			user = nil
			err = fmt.Errorf("admin user store unavailable: %v", r)
		}
	}()
	return store.GetAdminUserByID(ctx, id)
}

func getAdminUserByUsernameSafe(store configstore.ConfigStore, ctx *fasthttp.RequestCtx, username string) (user *tables.TableAdminUser, err error) {
	if store == nil {
		return nil, nil
	}
	defer func() {
		if r := recover(); r != nil {
			user = nil
			err = fmt.Errorf("admin user store unavailable: %v", r)
		}
	}()
	return store.GetAdminUserByUsername(ctx, username)
}

func listAdminUsersSafe(store configstore.ConfigStore, ctx *fasthttp.RequestCtx, params configstore.AdminUserQueryParams) (users []tables.TableAdminUser, total int64, err error) {
	if store == nil {
		return nil, 0, nil
	}
	defer func() {
		if r := recover(); r != nil {
			users = nil
			total = 0
			err = fmt.Errorf("admin user store unavailable: %v", r)
		}
	}()
	return store.ListAdminUsers(ctx, params)
}

func getSessionByIDSafe(store configstore.ConfigStore, ctx *fasthttp.RequestCtx, id int) (session *tables.SessionsTable, err error) {
	if store == nil {
		return nil, nil
	}
	defer func() {
		if r := recover(); r != nil {
			session = nil
			err = fmt.Errorf("session store unavailable: %v", r)
		}
	}()
	return store.GetSessionByID(ctx, id)
}

func listSessionsSafe(store configstore.ConfigStore, ctx *fasthttp.RequestCtx, params configstore.SessionsQueryParams) (rows []tables.SessionsTable, total int64, err error) {
	if store == nil {
		return nil, 0, nil
	}
	defer func() {
		if r := recover(); r != nil {
			rows = nil
			total = 0
			err = fmt.Errorf("session store unavailable: %v", r)
		}
	}()
	return store.ListSessions(ctx, params)
}

func deleteSessionByIDSafe(store configstore.ConfigStore, ctx *fasthttp.RequestCtx, id int) (deleted bool, err error) {
	if store == nil {
		return false, nil
	}
	defer func() {
		if r := recover(); r != nil {
			deleted = false
			err = fmt.Errorf("session store unavailable: %v", r)
		}
	}()
	return store.DeleteSessionByID(ctx, id)
}

func revokeAdminSessionsExceptSafe(store configstore.ConfigStore, ctx *fasthttp.RequestCtx, adminUserID *string, keepSessionID int) (count int64, err error) {
	if store == nil {
		return 0, nil
	}
	defer func() {
		if r := recover(); r != nil {
			count = 0
			err = fmt.Errorf("session store unavailable: %v", r)
		}
	}()
	return store.RevokeAdminSessionsExcept(ctx, adminUserID, keepSessionID)
}

func deleteAdminSessionsByAdminUserIDSafe(store configstore.ConfigStore, ctx *fasthttp.RequestCtx, adminUserID string) (err error) {
	if store == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("session store unavailable: %v", r)
		}
	}()
	return store.DeleteAdminSessionsByAdminUserID(ctx, adminUserID)
}

// resolveAdminSession resolves a session token into an authenticated admin
// principal. Member-kind sessions are rejected; admin-kind sessions with a
// user_id load the admin_users row and enforce status=active on every call so
// disabling/deleting an administrator immediately invalidates live sessions.
// Legacy admin sessions (user_id NULL) are treated as platform-admin.
func resolveAdminSession(ctx *fasthttp.RequestCtx, store configstore.ConfigStore, token, legacyUsername string) (*adminPrincipal, *tables.SessionsTable, bool) {
	if store == nil || strings.TrimSpace(token) == "" {
		return nil, nil, false
	}
	session, err := store.GetSession(ctx, token)
	if err != nil || session == nil {
		return nil, nil, false
	}
	if session.ExpiresAt.Before(time.Now()) {
		return nil, nil, false
	}
	if session.Kind == tables.SessionKindMember {
		return nil, nil, false
	}
	if session.Kind != "" && session.Kind != tables.SessionKindAdmin {
		return nil, nil, false
	}
	principal := &adminPrincipal{SessionID: session.ID}
	if session.UserID != nil && strings.TrimSpace(*session.UserID) != "" {
		user, uerr := getAdminUserByIDSafe(store, ctx, *session.UserID)
		if uerr != nil || user == nil || !user.IsActive() || !tables.AdminRoleValid(user.Role) {
			return nil, nil, false
		}
		principal.UserID = user.ID
		principal.Username = user.Username
		principal.DisplayName = user.DisplayName
		principal.Role = user.Role
		principal.Legacy = false
		return principal, session, true
	}
	principal.Role = tables.AdminRolePlatformAdmin
	principal.Legacy = true
	principal.Username = legacyUsername
	if principal.Username == "" {
		principal.Username = "admin"
	}
	return principal, session, true
}
