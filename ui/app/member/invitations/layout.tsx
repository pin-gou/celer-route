import { createFileRoute } from "@tanstack/react-router";
import MemberInvitationsPage from "./page";

// Member team-invitation inbox (/member/invitations). The /member parent
// layout owns the auth gate and MemberShell chrome.
export const Route = createFileRoute("/member/invitations")({
	component: MemberInvitationsPage,
});