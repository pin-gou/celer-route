import { createFileRoute } from "@tanstack/react-router";
import AuditLogsPage from "./page";

// /workspace/audit — admin-only persistent audit log center. Read-only:
// filters, pagination, and a detail sheet with whitelisted before/after diffs.
export const Route = createFileRoute("/workspace/audit")({
	component: AuditLogsPage,
});