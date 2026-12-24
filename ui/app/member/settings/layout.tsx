import { createFileRoute } from "@tanstack/react-router";
import MemberSettingsPage from "./page";

// Member self-service account settings (/member/settings). The /member
// parent layout owns the auth gate and MemberShell chrome.
export const Route = createFileRoute("/member/settings")({
	component: MemberSettingsPage,
});