import { createFileRoute } from "@tanstack/react-router";
import MemberTeamWorkspacePage from "./page";

// /member/teams/$teamId — team owner/admin workspace (members, invitations,
// key-request approvals, model policies, read-only overview). The /member
// layout owns the auth gate and MemberShell chrome.
export const Route = createFileRoute("/member/teams/$teamId")({
	component: MemberTeamWorkspacePage,
});