package handlers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/pin-gou/celer-route/framework/auth"
	"github.com/pin-gou/celer-route/framework/configstore"
	"github.com/pin-gou/celer-route/framework/configstore/tables"
	"github.com/pin-gou/celer-route/framework/encrypt"
)

// Reusable acceptance services for the public invitation / password-reset
// surfaces. Keeping the policy + identity checks here (instead of only inside
// the HTTP handlers) lets J4's in-portal invitation inbox call the same
// state machine with a member session identity without duplicating rules.
var (
	ErrTeamInvitationNotFound                 = errors.New("invitation not found")
	ErrTeamInvitationNotUsable                = errors.New("invitation is no longer valid")
	ErrTeamInvitationUserDisabled             = errors.New("user account is disabled")
	ErrTeamInvitationPasswordRequired         = errors.New("password is required")
	ErrTeamInvitationPasswordNotAllowed       = errors.New("existing account cannot set a new password via team invitation")
	ErrTeamInvitationExistingAccountRequired  = errors.New("current password or matching member session is required for an existing account")
	ErrTeamInvitationCurrentPasswordIncorrect = errors.New("current password is incorrect")
	ErrPasswordResetNotUsable                 = errors.New("password reset is no longer valid")
	ErrPasswordResetPasswordRequired          = errors.New("password is required")
)

// PasswordPolicyError reports which policy requirements a submitted password
// failed. The message contains only the fixed requirement labels — never the
// supplied password.
type PasswordPolicyError struct {
	Failures []string
}

func (e *PasswordPolicyError) Error() string {
	if e == nil || len(e.Failures) == 0 {
		return "password policy violation"
	}
	return fmt.Sprintf("password must include %s", strings.Join(e.Failures, ", "))
}

// TeamInvitationAcceptRequest is the input for one team-invitation acceptance.
// SessionUserID is the authenticated member-session user id when the caller
// has one (resolved from the cookie/Bearer token by the HTTP handler or the
// member middleware in J4). For a 360-degree check, the service confirms the
// session user's email matches the invited email before trusting it.
type TeamInvitationAcceptRequest struct {
	Token           string
	Password        string
	CurrentPassword string
	DisplayName     string
	SessionUserID   string
}

// TeamInvitationAcceptResult is the post-acceptance state plus additive
// response hints for the HTTP layer/UI.
type TeamInvitationAcceptResult struct {
	User                 *tables.TableUser
	Invitation           *tables.TableInvitation
	TeamMember           *tables.TableTeamMember
	ExistingAccount      bool
	AcceptedVia          string // member_session | current_password | new_password
	CancelledKeyRequests []*tables.TableKeyRequest
}

// AcceptTeamInvitation performs the shared team-invitation acceptance:
//   - existing active account: requires either a matching member session or a
//     correct current_password; never changes the password or revokes sessions;
//   - new / pending account: requires a policy-compliant password, sets the
//     hash, activates the user, and revokes stale member sessions;
//   - disabled account: rejected with ErrTeamInvitationUserDisabled;
//   - password_reset / unknown / spent tokens: ErrTeamInvitationNotUsable/NotFound.
func AcceptTeamInvitation(ctx context.Context, store configstore.ConfigStore, req TeamInvitationAcceptRequest) (*TeamInvitationAcceptResult, error) {
	if store == nil {
		return nil, errors.New("config store unavailable")
	}
	token := strings.TrimSpace(req.Token)
	if token == "" {
		return nil, ErrTeamInvitationNotFound
	}
	inv, err := store.GetInvitationByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if inv == nil {
		return nil, ErrTeamInvitationNotFound
	}
	if inv.EffectivePurpose() != tables.InvitationPurposeTeamInvite {
		return nil, ErrTeamInvitationNotUsable
	}
	now := time.Now().UTC()
	if !inv.IsUsable(now) {
		return nil, ErrTeamInvitationNotUsable
	}

	email := strings.ToLower(strings.TrimSpace(inv.Email))
	user, err := store.GetUserByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	if user != nil && user.Status == tables.UserStatusDisabled {
		return nil, ErrTeamInvitationUserDisabled
	}

	existingActive := user != nil && user.Status == tables.UserStatusActive
	var (
		passwordHash string
		confirmed    bool
		acceptedVia  string
	)
	if existingActive {
		// A team invitation must never overwrite an existing active account's
		// password. Reject an explicit password attempt outright.
		if strings.TrimSpace(req.Password) != "" {
			return nil, ErrTeamInvitationPasswordNotAllowed
		}
		if sessionUserID := strings.TrimSpace(req.SessionUserID); sessionUserID != "" {
			sessionUser, serr := store.GetUserByID(ctx, sessionUserID)
			if serr != nil {
				return nil, serr
			}
			if sessionUser != nil && sessionUser.Status == tables.UserStatusActive &&
				strings.ToLower(strings.TrimSpace(sessionUser.Email)) == email {
				confirmed = true
				acceptedVia = "member_session"
			}
		}
		if !confirmed {
			if strings.TrimSpace(req.CurrentPassword) == "" {
				return nil, ErrTeamInvitationExistingAccountRequired
			}
			ok, verr := user.VerifyPassword(req.CurrentPassword)
			if verr != nil {
				return nil, verr
			}
			if !ok {
				return nil, ErrTeamInvitationCurrentPasswordIncorrect
			}
			confirmed = true
			acceptedVia = "current_password"
		}
	} else {
		if strings.TrimSpace(req.Password) == "" {
			return nil, ErrTeamInvitationPasswordRequired
		}
		if failures := auth.GetPasswordPolicyFailures(req.Password); len(failures) > 0 {
			return nil, &PasswordPolicyError{Failures: failures}
		}
		hash, herr := encrypt.Hash(req.Password)
		if herr != nil {
			return nil, herr
		}
		passwordHash = hash
		acceptedVia = "new_password"
	}

	out, err := store.AcceptInvitationTx(ctx, configstore.AcceptInvitationInput{
		Token:                    token,
		PasswordHash:             passwordHash,
		DisplayName:              req.DisplayName,
		Now:                      now,
		ExistingAccountConfirmed: confirmed,
	})
	if err != nil {
		switch {
		case errors.Is(err, configstore.ErrInvitationNotFound):
			return nil, ErrTeamInvitationNotFound
		case errors.Is(err, configstore.ErrInvitationNotUsable):
			return nil, ErrTeamInvitationNotUsable
		case errors.Is(err, configstore.ErrUserDisabled):
			return nil, ErrTeamInvitationUserDisabled
		case errors.Is(err, configstore.ErrExistingAccountVerificationRequired):
			return nil, ErrTeamInvitationExistingAccountRequired
		default:
			return nil, err
		}
	}
	return &TeamInvitationAcceptResult{
		User:                 out.User,
		Invitation:           out.Invitation,
		TeamMember:           out.TeamMember,
		ExistingAccount:      out.ExistingAccount,
		AcceptedVia:          acceptedVia,
		CancelledKeyRequests: out.CancelledKeyRequests,
	}, nil
}

// AcceptPasswordReset performs the shared password-reset acceptance: password
// policy + bcrypt outside the transaction, then the store transaction updates
// the password, revokes member sessions, and never touches team_members.
func AcceptPasswordReset(ctx context.Context, store configstore.ConfigStore, token, password string) (*configstore.AcceptPasswordResetOutput, error) {
	if store == nil {
		return nil, errors.New("config store unavailable")
	}
	if strings.TrimSpace(token) == "" {
		return nil, ErrPasswordResetNotUsable
	}
	if strings.TrimSpace(password) == "" {
		return nil, ErrPasswordResetPasswordRequired
	}
	if failures := auth.GetPasswordPolicyFailures(password); len(failures) > 0 {
		return nil, &PasswordPolicyError{Failures: failures}
	}
	passwordHash, err := encrypt.Hash(password)
	if err != nil {
		return nil, err
	}
	out, err := store.AcceptPasswordResetTx(ctx, configstore.AcceptPasswordResetInput{
		Token:        token,
		PasswordHash: passwordHash,
		Now:          time.Now().UTC(),
	})
	if err != nil {
		switch {
		case errors.Is(err, configstore.ErrInvitationNotFound),
			errors.Is(err, configstore.ErrInvitationNotUsable):
			return nil, ErrPasswordResetNotUsable
		default:
			return nil, err
		}
	}
	return out, nil
}
