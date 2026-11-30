package logging

import (
	bifrost "github.com/pin-gou/celer-route/core"
	"github.com/pin-gou/celer-route/core/schemas"
)

// resolveLogUserIdentity returns the governance-resolved user id for the
// current request. It reads BifrostContextKeyGovernanceUserID, which the
// governance plugin populates from the virtual key's owner.
//
// The user name is intentionally left empty: resolving it would add a
// per-request store lookup on the hot path, and the reports join on user_id
// anyway.
func resolveLogUserIdentity(ctx *schemas.BifrostContext) (userID string, userName string) {
	return bifrost.GetStringFromContext(ctx, schemas.BifrostContextKeyGovernanceUserID), ""
}
