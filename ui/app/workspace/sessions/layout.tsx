import { createFileRoute } from "@tanstack/react-router";
import AccountSecurityPage from "./page";

// /workspace/sessions — personal security center for every authenticated
// administrator: change own password, manage TOTP 2FA (admin_users accounts),
// and review/revoke admin or (platform-admin) member sessions.
export const Route = createFileRoute("/workspace/sessions")({
	component: AccountSecurityPage,
});