import { createFileRoute } from "@tanstack/react-router";
import AdminUsersPage from "./page";

// /workspace/admin-users — platform-admin-only administration of admin_users
// accounts (roles, status, password reset). Backend RBAC enforces the same
// boundary; the page only surfaces the management UX.
export const Route = createFileRoute("/workspace/admin-users")({
	component: AdminUsersPage,
});