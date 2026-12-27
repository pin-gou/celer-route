import { Outlet, createFileRoute, useChildMatches } from "@tanstack/react-router";
import MemberTeamsPage from "./page";

// /member/teams is the member's read-only team list (and parent layout for
// the owner/admin team workspace at /member/teams/$teamId). When a child
// workspace route is active, render the Outlet instead of the list.
function RouteComponent() {
	const childMatches = useChildMatches();
	if (childMatches.length === 0) return <MemberTeamsPage />;
	return <Outlet />;
}

export const Route = createFileRoute("/member/teams")({
	component: RouteComponent,
});