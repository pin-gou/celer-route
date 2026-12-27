import { describe, expect, it } from "vitest";
import { localizeSecurityErrorMessage } from "./securityErrorMessages";

const t = (key: string) => key;

describe("localizeSecurityErrorMessage", () => {
	it.each([
		["password must include at least one uppercase letter", "securityErrors.passwordPolicy"],
		["new_password must include at least one special character", "securityErrors.passwordPolicy"],
		["Current password is incorrect", "securityErrors.currentPasswordIncorrect"],
		["Invitation is no longer valid", "securityErrors.invitationInvalid"],
		["Current password is required to accept this invitation for an existing account", "securityErrors.currentPasswordRequired"],
		[
			"Existing account cannot set a new password via a team invitation; sign in or provide current_password",
			"securityErrors.existingAccountPasswordBlocked",
		],
		["Password reset is no longer valid", "securityErrors.passwordResetInvalid"],
		["Password reset not found", "securityErrors.passwordResetNotFound"],
		["Too many requests. Please try again later.", "securityErrors.tooManyRequests"],
		[
			"User account is disabled; ask an administrator to re-enable the account before accepting a password reset",
			"securityErrors.userDisabledAcceptReset",
		],
		["User account is disabled; re-enable the user before issuing a password reset token", "securityErrors.userDisabledResetToken"],
		["Cannot demote the last active team owner; promote another member to owner first", "securityErrors.lastTeamOwner"],
		["virtual key is inactive or expired; create a new key instead", "securityErrors.virtualKeyInactive"],
		["A virtual key with this name already exists", "securityErrors.virtualKeyNameExists"],
		[
			"provider openai cannot allow all keys on a team-owned virtual key; list the team's keys explicitly",
			"securityErrors.allowAllKeysTeamForbidden",
		],
		["MCP server connection blocked by the strict SSRF policy", "securityErrors.ssrfBlocked"],
		["dial tcp: blocked connection to non-public address 10.0.0.5 (host internal)", "securityErrors.ssrfBlocked"],
	])("maps %q to %s", (raw, expectedKey) => {
		expect(localizeSecurityErrorMessage(raw, t)).toBe(expectedKey);
	});

	it("falls back to the original message for unknown errors", () => {
		expect(localizeSecurityErrorMessage("database is locked", t)).toBe("database is locked");
	});
});