import { createFileRoute } from "@tanstack/react-router";
import MemberRequestsPage from "./page";

// Member application center (/member/requests). The /member parent layout
// owns the auth gate and MemberShell chrome.
export const Route = createFileRoute("/member/requests")({
	component: MemberRequestsPage,
});