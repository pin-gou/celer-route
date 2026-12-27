package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/valyala/fasthttp"
	"gorm.io/gorm"
)

// Shared team-management primitives used by BOTH the admin (global) handlers
// in invitations.go / keyrequests.go and the team-scoped member workspace
// handlers in teamworkspace.go. Keeping the state machine here prevents the
// two surfaces from drifting (last-owner guard, soft-delete + VK deactivation,
// join_team approval side effects, quota application semantics).

var (
	errTeamManagementTeamNotFound        = errors.New("Team not found")
	errTeamManagementMemberNotFound      = errors.New("Team member not found")
	errTeamManagementInvitationNotFound  = errors.New("Invitation not found")
	errTeamManagementInvitationNotReady  = errors.New("Only pending invitations can be revoked")
	errTeamManagementMemberAlreadyActive = errors.New("User is already an active member of this team; change their role in the members list instead")
	errInvalidInvitationEmailAddress     = errors.New("Valid email is required")
)

const invitationEmailMaxLen = 320

// normalizeInvitationEmail trims/lowercases an email and rejects obviously
// malformed values while staying tolerant of simple domains (e.g. user@acme)
// that existing data/tests use.
func normalizeInvitationEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" || len(email) > invitationEmailMaxLen {
		return "", errInvalidInvitationEmailAddress
	}
	if strings.ContainsAny(email, " \t\r\n\x00") || strings.Count(email, "@") != 1 {
		return "", errInvalidInvitationEmailAddress
	}
	local, domain, _ := strings.Cut(email, "@")
	if local == "" || domain == "" || len(local) > 64 {
		return "", errInvalidInvitationEmailAddress
	}
	if strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return "", errInvalidInvitationEmailAddress
	}
	return email, nil
}

// createInvitationRecord is the shared TEAM invitation row factory. It
// validates/normalizes the email, verifies the team exists (so an invitation
// can never be orphaned), refuses inviting an already-active member (role
// changes belong to the shared member-role state machine), and lets the store
// supersede any older pending invitation for the same team+email.
func createInvitationRecord(ctx context.Context, store configstore.ConfigStore, teamID, email, role, creatorID string, ttl time.Duration) (*tables.TableInvitation, error) {
	email, err := normalizeInvitationEmail(email)
	if err != nil {
		return nil, err
	}
	if ttl <= 0 {
		ttl = tables.DefaultInvitationTTL
	}
	if _, err := store.GetTeam(ctx, teamID); err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			return nil, errTeamManagementTeamNotFound
		}
		return nil, err
	}
	if user, uerr := store.GetUserByEmail(ctx, email); uerr != nil {
		return nil, uerr
	} else if user != nil {
		member, merr := store.GetTeamMembership(ctx, teamID, user.ID)
		if merr != nil {
			return nil, merr
		}
		if member != nil && member.Status == tables.TeamMemberStatusActive {
			return nil, errTeamManagementMemberAlreadyActive
		}
	}
	now := time.Now().UTC()
	inv := &tables.TableInvitation{
		ID:              uuid.New().String(),
		TeamID:          teamID,
		Email:           email,
		Token:           uuid.New().String(),
		Purpose:         tables.InvitationPurposeTeamInvite,
		RoleInTeam:      role,
		Status:          tables.InvitationStatusPending,
		CreatedByUserID: creatorID,
		ExpiresAt:       now.Add(ttl),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := store.CreateInvitation(ctx, inv); err != nil {
		return nil, err
	}
	return inv, nil
}

// invitationCreateErrorResponse maps createInvitationRecord sentinels to the
// shared HTTP status/message pair used by both admin and team-workspace
// invitation creation handlers.
func invitationCreateErrorResponse(err error) (int, string) {
	switch {
	case errors.Is(err, errTeamManagementTeamNotFound):
		return fasthttp.StatusNotFound, "Team not found"
	case errors.Is(err, errTeamManagementMemberAlreadyActive):
		return fasthttp.StatusConflict, err.Error()
	case errors.Is(err, errInvalidInvitationEmailAddress):
		return fasthttp.StatusBadRequest, err.Error()
	default:
		return fasthttp.StatusInternalServerError, fmt.Sprintf("Failed to create invitation: %v", err)
	}
}

// revokeInvitationRecord marks a pending invitation revoked. When
// requireTeamMatch is true a row belonging to another team collapses to
// not-found so team-scoped callers cannot probe/act on foreign invitations.
func revokeInvitationRecord(ctx context.Context, store configstore.ConfigStore, teamID, invID string, requireTeamMatch bool) (*tables.TableInvitation, error) {
	inv, err := store.GetInvitationByID(ctx, invID)
	if err != nil {
		return nil, err
	}
	if inv == nil || (requireTeamMatch && inv.TeamID != teamID) ||
		inv.EffectivePurpose() != tables.InvitationPurposeTeamInvite {
		return nil, errTeamManagementInvitationNotFound
	}
	if inv.Status != tables.InvitationStatusPending {
		return nil, errTeamManagementInvitationNotReady
	}
	inv.MarkRevoked()
	inv.UpdatedAt = time.Now().UTC()
	if err := store.UpdateInvitation(ctx, inv); err != nil {
		return nil, err
	}
	return inv, nil
}

// updateTeamMemberRoleRecord applies the shared role-change state machine:
// load team + membership (404 on missing/removed), validate enum, guard the
// last active owner inside the same transaction as the update.
func updateTeamMemberRoleRecord(ctx context.Context, store configstore.ConfigStore, teamID, userID, role string) (*tables.TableTeamMember, string, error) {
	if teamID == "" || userID == "" {
		return nil, "", errTeamManagementTeamNotFound
	}
	switch role {
	case tables.TeamMemberRoleOwner, tables.TeamMemberRoleAdmin, tables.TeamMemberRoleMember:
	default:
		return nil, "", fmt.Errorf("role_in_team must be owner, admin or member")
	}
	if _, err := store.GetTeam(ctx, teamID); err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			return nil, "", errTeamManagementTeamNotFound
		}
		return nil, "", err
	}
	member, err := store.GetTeamMembership(ctx, teamID, userID)
	if err != nil {
		return nil, "", err
	}
	if member == nil || member.Status == tables.TeamMemberStatusRemoved {
		return nil, "", errTeamManagementMemberNotFound
	}
	oldRole := member.RoleInTeam
	if oldRole != role {
		err := store.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
			if member.Status == tables.TeamMemberStatusActive && oldRole == tables.TeamMemberRoleOwner && role != tables.TeamMemberRoleOwner {
				owners, cerr := store.CountActiveTeamOwners(ctx, teamID, tx)
				if cerr != nil {
					return cerr
				}
				if owners <= 1 {
					return configstore.ErrLastTeamOwner
				}
			}
			return store.UpdateTeamMemberRole(ctx, teamID, userID, role, tx)
		})
		if err != nil {
			if errors.Is(err, configstore.ErrNotFound) {
				return nil, oldRole, errTeamManagementMemberNotFound
			}
			return nil, oldRole, err
		}
		member.RoleInTeam = role
	}
	return member, oldRole, nil
}

// removeTeamMemberRecord soft-deletes the membership and deactivates the
// member's team-scoped VKs in one transaction. An already-removed row is a
// no-op returning alreadyRemoved=true. Errors:
//   - errTeamManagementTeamNotFound / errTeamManagementMemberNotFound
//   - configstore.ErrLastTeamOwner
func removeTeamMemberRecord(ctx context.Context, store configstore.ConfigStore, teamID, userID string) (disabled []string, alreadyRemoved bool, err error) {
	if _, gerr := store.GetTeam(ctx, teamID); gerr != nil {
		if errors.Is(gerr, configstore.ErrNotFound) {
			return nil, false, errTeamManagementTeamNotFound
		}
		return nil, false, gerr
	}
	member, merr := store.GetTeamMembership(ctx, teamID, userID)
	if merr != nil {
		return nil, false, merr
	}
	if member == nil {
		return nil, false, errTeamManagementMemberNotFound
	}
	if member.Status == tables.TeamMemberStatusRemoved {
		return []string{}, true, nil
	}
	err = store.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
		if member.Status == tables.TeamMemberStatusActive && member.RoleInTeam == tables.TeamMemberRoleOwner {
			owners, cerr := store.CountActiveTeamOwners(ctx, teamID, tx)
			if cerr != nil {
				return cerr
			}
			if owners <= 1 {
				return configstore.ErrLastTeamOwner
			}
		}
		if err := store.UpdateTeamMemberStatus(ctx, teamID, userID, tables.TeamMemberStatusRemoved, tx); err != nil {
			return err
		}
		ids, err := store.DeactivateTeamMemberScopedVirtualKeys(ctx, teamID, userID, tx)
		if err != nil {
			return err
		}
		disabled = ids
		return nil
	})
	if err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			return nil, false, errTeamManagementMemberNotFound
		}
		return nil, false, err
	}
	return disabled, false, nil
}

func reloadDeactivatedVirtualKeys(ctx context.Context, manager GovernanceManager, ids []string, reason string) {
	if manager == nil {
		return
	}
	for _, vkID := range ids {
		if _, err := manager.ReloadVirtualKey(ctx, vkID); err != nil {
			if logger != nil {
				logger.Warn("Failed to reload deactivated virtual key %s (%s): %v", vkID, reason, err)
			}
		}
	}
}

// reloadTeamMemberQuota pushes a (team, user) quota state change into the
// governance hot-path store: installs an active member's quota after a write,
// or evicts a removed member's / deleted quota's cached entry. Reload failure
// is non-fatal because the DB is authoritative and the next load converges,
// but it is logged so the staleness is visible.
func reloadTeamMemberQuota(ctx context.Context, manager GovernanceManager, teamID, userID, reason string) {
	if manager == nil || teamID == "" || userID == "" {
		return
	}
	if err := manager.ReloadTeamMemberQuota(ctx, teamID, userID); err != nil {
		if logger != nil {
			logger.Warn("Failed to reload team member quota for team %s user %s (%s): %v", teamID, userID, reason, err)
		}
	}
}

// keyRequestApprovePayload mirrors the approve request body shared by the
// admin queue and the team workspace queue.
type keyRequestApprovePayload struct {
	VirtualKeyID  string   `json:"virtual_key_id,omitempty"`
	DecisionNote  string   `json:"decision_note,omitempty"`
	BudgetLimit   *float64 `json:"budget_limit,omitempty"`
	ResetDuration string   `json:"reset_duration,omitempty"`
}

// applyKeyRequestApproval runs the shared approve state machine for an already
// loaded request. It returns (memberQuotaApplied, httpStatus, errorMessage);
// httpStatus == 0 means success. Callers own request validation that is
// surface-specific (team match / kind restriction) and the audit write.
func applyKeyRequestApproval(ctx *fasthttp.RequestCtx, store configstore.ConfigStore, governanceManager GovernanceManager, req *tables.TableKeyRequest, approver string, payload keyRequestApprovePayload) (bool, int, string) {
	hasLimit := payload.BudgetLimit != nil
	resetDuration := strings.TrimSpace(payload.ResetDuration)
	hasDuration := resetDuration != ""
	if hasLimit != hasDuration {
		return false, 400, "budget_limit and reset_duration must be provided together"
	}
	if req.IsTerminal() {
		return false, 409, "Key request already decided"
	}
	if hasLimit && req.Kind != tables.KeyRequestKindExtendQuota {
		return false, 400, "budget_limit and reset_duration are only supported for extend_quota requests"
	}
	applyQuota := hasLimit && req.Kind == tables.KeyRequestKindExtendQuota
	if applyQuota {
		user, err := store.GetUserByID(ctx, req.UserID)
		if err != nil {
			return false, 500, fmt.Sprintf("Failed to load user: %v", err)
		}
		if user == nil {
			return false, 400, fmt.Sprintf("User '%s' not found", req.UserID)
		}
		grant := newBudgetFromRequest(CreateBudgetRequest{MaxLimit: *payload.BudgetLimit, ResetDuration: resetDuration}, false)
		if err := validateBudget(&grant); err != nil {
			return false, 400, fmt.Sprintf("Invalid quota grant: %v", err)
		}
	}

	now := time.Now().UTC()
	req.MarkApproved(approver, payload.DecisionNote, now)
	if payload.VirtualKeyID != "" {
		req.VirtualKeyID = &payload.VirtualKeyID
	}

	if req.Kind == tables.KeyRequestKindJoinTeam {
		err := store.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
			existing, err := store.GetTeamMembership(ctx, req.TeamID, req.UserID)
			if err != nil {
				return err
			}
			switch {
			case existing == nil:
				member := &tables.TableTeamMember{
					ID:         uuid.New().String(),
					TeamID:     req.TeamID,
					UserID:     req.UserID,
					RoleInTeam: tables.TeamMemberRoleMember,
					Status:     tables.TeamMemberStatusActive,
					JoinedAt:   now,
					CreatedAt:  now,
					UpdatedAt:  now,
				}
				if err := store.CreateTeamMember(ctx, member, tx); err != nil {
					return err
				}
			case existing.Status == tables.TeamMemberStatusInvited:
				return errJoinTeamInvited
			case existing.Status == tables.TeamMemberStatusRemoved:
				if err := store.RestoreTeamMemberForJoin(ctx, req.TeamID, req.UserID, now, tx); err != nil {
					return err
				}
			case existing.Status == tables.TeamMemberStatusActive:
				// Already active: idempotent with respect to membership.
			default:
				return fmt.Errorf("unsupported team membership status %q", existing.Status)
			}
			return store.UpdateKeyRequest(ctx, req, tx)
		})
		if err != nil {
			switch {
			case errors.Is(err, errJoinTeamInvited):
				return false, 409, err.Error()
			case errors.Is(err, configstore.ErrNotFound):
				return false, 409, "Team membership changed while approving; retry"
			default:
				return false, 500, fmt.Sprintf("Failed to approve join_team request: %v", err)
			}
		}
		// A retained historical team member quota becomes effective again once
		// the membership is active; refresh it into the hot-path store now.
		reloadTeamMemberQuota(ctx, governanceManager, req.TeamID, req.UserID, "approving join_team request")
		return false, 0, ""
	}

	if applyQuota {
		mcID, err := applyMemberQuotaToUser(ctx, store, req.UserID, *payload.BudgetLimit, resetDuration)
		if err != nil {
			return false, 500, fmt.Sprintf("Failed to apply member quota: %v", err)
		}
		if governanceManager != nil {
			if _, err := governanceManager.ReloadModelConfig(ctx, mcID); err != nil && logger != nil {
				logger.Error("failed to reload member quota model config %s in memory: %v", mcID, err)
			}
		}
	}

	if err := store.UpdateKeyRequest(ctx, req); err != nil {
		return false, 500, fmt.Sprintf("Failed to update key request: %v", err)
	}
	return applyQuota, 0, ""
}

// rejectKeyRequestRecord flips a pending request to rejected with the supplied
// reason. Callers validate pending/terminal and surface restrictions.
func rejectKeyRequestRecord(ctx context.Context, store configstore.ConfigStore, req *tables.TableKeyRequest, approver, reason string) error {
	req.MarkRejected(approver, reason, time.Now().UTC())
	return store.UpdateKeyRequest(ctx, req)
}

// applyMemberQuotaToUser is the shared member-quota grant applier: it upserts
// /reconciles the user-scoped wildcard model config to exactly one budget
// whose max_limit/reset_duration match the grant while carrying usage forward.
func applyMemberQuotaToUser(ctx context.Context, store configstore.ConfigStore, userID string, limit float64, resetDuration string) (string, error) {
	scopeID := userID
	mc, err := store.GetModelConfig(ctx, tables.ModelConfigScopeUser, &scopeID, tables.ModelConfigAllModels, nil)
	if err != nil && !errors.Is(err, configstore.ErrNotFound) {
		return "", err
	}
	mcID := ""
	if mc != nil {
		mcID = mc.ID
	}
	now := time.Now().UTC()
	err = store.ExecuteTransaction(ctx, func(tx *gorm.DB) error {
		if mc == nil {
			mc = &tables.TableModelConfig{
				ID:        uuid.NewString(),
				ModelName: tables.ModelConfigAllModels,
				Scope:     tables.ModelConfigScopeUser,
				ScopeID:   &scopeID,
				CreatedAt: now,
				UpdatedAt: now,
			}
			mcID = mc.ID
			if err := store.CreateModelConfig(ctx, mc, tx); err != nil {
				return err
			}
			budget := newBudgetFromRequest(CreateBudgetRequest{MaxLimit: limit, ResetDuration: resetDuration}, mc.CalendarAligned)
			budget.ModelConfigID = &mc.ID
			return store.CreateBudget(ctx, &budget, tx)
		}

		var keep *tables.TableBudget
		for i := range mc.Budgets {
			if keep == nil {
				b := mc.Budgets[i]
				keep = &b
				continue
			}
			if err := store.DeleteBudget(ctx, mc.Budgets[i].ID, tx); err != nil {
				return err
			}
		}
		if keep == nil {
			budget := newBudgetFromRequest(CreateBudgetRequest{MaxLimit: limit, ResetDuration: resetDuration}, mc.CalendarAligned)
			budget.ModelConfigID = &mc.ID
			return store.CreateBudget(ctx, &budget, tx)
		}
		keep.MaxLimit = limit
		keep.ResetDuration = resetDuration
		keep.ResetConfig = nil
		keep.ModelConfigID = &mc.ID
		return store.UpdateBudget(ctx, keep, tx)
	})
	return mcID, err
}
