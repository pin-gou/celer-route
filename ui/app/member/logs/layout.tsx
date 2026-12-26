import { createFileRoute } from "@tanstack/react-router";
import MemberLogsPage from "./page";

// Member self-service logs (/member/logs). The /member parent layout owns the
// auth gate and MemberShell chrome; see ui/app/member/layout.tsx.
export const Route = createFileRoute("/member/logs")({
	component: MemberLogsPage,
});