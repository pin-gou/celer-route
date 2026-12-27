package configstore

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

var ErrNotFound = errors.New("not found")
var ErrAlreadyExists = errors.New("already exists")

// ErrInvitationNotFound is returned by AcceptInvitationTx when no invitation
// row carries the supplied token. The handler maps it to 410 Gone — the same
// response as an unusable token — so token validity is never an oracle that
// lets a caller enumerate which invite links exist.
var ErrInvitationNotFound = errors.New("invitation not found")

// ErrInvitationNotUsable is returned by AcceptInvitationTx when the token
// exists but can no longer be accepted (already accepted, revoked, or past
// its expiry). Also mapped to 410 Gone.
//
// The check runs INSIDE the transaction, against a row locked FOR UPDATE on
// Postgres, so two concurrent accepts of the same single-use token cannot
// both succeed: the loser observes accepted_at already stamped and returns
// this error instead of creating a duplicate team_members row.
var ErrInvitationNotUsable = errors.New("invitation is no longer valid")

// ErrUserDisabled is returned when a password reset / invitation acceptance or
// an admin reset-token request targets a disabled user account. Disabled users
// must be explicitly re-enabled by an admin rather than silently reactivated
// through a token. Handlers map it to 409 Conflict.
var ErrUserDisabled = errors.New("user account is disabled")

// ErrExistingAccountVerificationRequired is returned by AcceptInvitationTx
// when a team invitation targets an already-active user and the caller did
// not prove ownership of that account (matching member session or verified
// current password) or attempted to overwrite its password. Team invitations
// must never be used to take over an existing account.
var ErrExistingAccountVerificationRequired = errors.New("existing account verification required")

// ErrPendingJoinRequestExists is returned by CreateKeyRequest when the same
// user already has a pending join_team request for the same team.
var ErrPendingJoinRequestExists = errors.New("pending join request already exists")

// ErrLastTeamOwner is returned when a role update or membership removal would
// leave a team with no active owner. The handler maps it to 409 Conflict so
// the admin promotes another owner before demoting or removing the last one.
var ErrLastTeamOwner = errors.New("cannot demote or remove the last active team owner")

// ErrLastPlatformAdmin is returned when a role/status update or deletion would
// leave the gateway with no active platform-admin. Handlers map it to 409
// Conflict so the last administrator cannot lock everyone out.
var ErrLastPlatformAdmin = errors.New("cannot disable, demote or delete the last active platform-admin")

// ErrReconciliationAlreadyApplied is returned by ApplyReconciliationTx when
// the batch has already been applied. Applying is one-way: the correction is
// a multiplicative scale on the datasheet, so a second pass compounds it.
// The handler maps this to 409 Conflict.
//
// The status is re-read INSIDE the transaction under a row lock, which is
// what makes the guard hold when two operators click apply concurrently —
// a handler-level pre-check alone reads a stale `matched` for both callers
// and lets both scale the price book.
var ErrReconciliationAlreadyApplied = errors.New("reconciliation batch is already applied")

// ErrReencryptModeUnsupported is returned by ReencryptPlaintextRows when the
// caller asks for a mode the implementation does not support. rotate-key
// (re-keying already-encrypted rows) is reserved and not implemented, and
// neither encryption_key nor encryption_salt can be rotated in place: changing
// encryption_salt makes existing salt_version=1 ciphertext unreadable, and
// changing encryption_key requires cleaning up/rebuilding the database. The CLI
// surfaces this message as-is, so it is written for operators.
var ErrReencryptModeUnsupported = errors.New("re-encrypt mode is not supported by this build: rotate-key is reserved and unavailable; only plaintext-to-encrypted is supported. encryption_key cannot be rotated in place (changing it requires cleaning up the database), and encryption_salt cannot be changed once rows are written under it (changing it makes existing salt_version=1 ciphertext unreadable)")

// EncryptionNotConfiguredError is returned by the startup encryption policy
// when no encryption key is configured and the operator has not explicitly
// opted in to plaintext storage. It is fatal: the server refuses to boot rather
// than silently persisting provider keys and session tokens in the clear.
//
// Counts (optional) is the per-table breakdown of rows that would need
// migrating, so the operator can size the re-encrypt run before committing.
type EncryptionNotConfiguredError struct {
	Counts PlaintextRowCounts
}

func (e *EncryptionNotConfiguredError) Error() string {
	base := "refusing to start: no encryption_key is configured and allow_plaintext_storage is not enabled. Set encryption_key in config.json (or BIFROST_ENCRYPTION_KEY), or set allow_plaintext_storage=true (BIFROST_ALLOW_PLAINTEXT_STORAGE) to explicitly accept plaintext storage. After configuring encryption_key, restarting the server automatically migrates existing plaintext rows; use `celer-route-admin admin re-encrypt --dry-run` to review the row counts first, or `--confirm` to run a controlled/offline migration in a maintenance window"
	if len(e.Counts) == 0 {
		return base
	}
	// Sorted table order keeps the message (and any test asserting on it)
	// deterministic — map iteration is randomised in Go.
	tables := make([]string, 0, len(e.Counts))
	for table := range e.Counts {
		tables = append(tables, table)
	}
	sort.Strings(tables)
	parts := make([]string, 0, len(tables))
	for _, table := range tables {
		parts = append(parts, fmt.Sprintf("%s=%d", table, e.Counts[table]))
	}
	return fmt.Sprintf(
		"%s. The database currently holds %d plaintext sensitive rows (%s); after configuring encryption_key, restarting the server automatically migrates them, or run `celer-route-admin admin re-encrypt --dry-run` to verify the counts and `--confirm` to migrate them offline",
		base, sumCounts(e.Counts), strings.Join(parts, ", "),
	)
}

func sumCounts(c PlaintextRowCounts) int64 {
	var total int64
	for _, n := range c {
		total += n
	}
	return total
}

// ErrUnresolvedKeys is returned when one or more keys could not be resolved
type ErrUnresolvedKeys struct {
	Identifiers []string
}

func (e *ErrUnresolvedKeys) Error() string {
	return fmt.Sprintf("could not resolve keys: %s", strings.Join(e.Identifiers, ", "))
}
