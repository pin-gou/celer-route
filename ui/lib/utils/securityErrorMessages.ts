// Localizes known security-endpoint error strings so Chinese operators never
// see raw English technical messages from member/invitation/user/VK/MCP
// flows. Unknown errors fall back to the original message (callers pass
// getErrorMessage) so real failures are never swallowed.
export type SecurityErrorTranslate = (key: string, options?: Record<string, unknown>) => string;

export function localizeSecurityErrorMessage(rawMessage: string | null | undefined, t: SecurityErrorTranslate): string {
	const raw = (rawMessage ?? "").trim();
	if (!raw) return raw;
	const text = raw.toLowerCase();

	// Password policy + member account changes.
	if (text.includes("password must include") || text.includes("new_password must include")) {
		return t("securityErrors.passwordPolicy");
	}
	if (text.includes("current_password is required") || text.includes("current password is required")) {
		return t("securityErrors.currentPasswordRequired");
	}
	if (text.includes("new_password is required")) return t("securityErrors.newPasswordRequired");
	if (text.includes("password is required")) return t("securityErrors.passwordRequired");
	if (text.includes("current password is incorrect")) return t("securityErrors.currentPasswordIncorrect");
	if (text.includes("existing account cannot set a new password")) {
		return t("securityErrors.existingAccountPasswordBlocked");
	}

	// Invitations / password-reset tokens.
	if (text.includes("invitation is no longer valid")) return t("securityErrors.invitationInvalid");
	if (text.includes("invitation not found")) return t("securityErrors.invitationNotFound");
	if (text.includes("password reset is no longer valid")) return t("securityErrors.passwordResetInvalid");
	if (text.includes("password reset not found")) return t("securityErrors.passwordResetNotFound");
	if (text.includes("too many requests")) return t("securityErrors.tooManyRequests");
	if (text.includes("user account is disabled; ask an administrator to re-enable")) {
		return t("securityErrors.userDisabledAcceptReset");
	}
	if (text.includes("user account is disabled; re-enable the user")) {
		return t("securityErrors.userDisabledResetToken");
	}

	// Team members / users.
	if (text.includes("last active team owner")) return t("securityErrors.lastTeamOwner");
	if (text.includes("team member not found")) return t("securityErrors.teamMemberNotFound");
	if (text.includes("user not found")) return t("securityErrors.userNotFound");
	if (text.includes("team not found")) return t("securityErrors.teamNotFound");

	// Virtual keys.
	if (text.includes("virtual key not found")) return t("securityErrors.virtualKeyNotFound");
	if (text.includes("virtual key is inactive or expired")) return t("securityErrors.virtualKeyInactive");
	if (text.includes("a virtual key with this name already exists")) return t("securityErrors.virtualKeyNameExists");
	if (text.includes("cannot allow all keys on a team-owned virtual key")) {
		return t("securityErrors.allowAllKeysTeamForbidden");
	}

	// MCP strict SSRF rejection guidance.
	if (text.includes("strict ssrf policy") || text.includes("blocked connection to non-public address")) {
		return t("securityErrors.ssrfBlocked");
	}

	return raw;
}