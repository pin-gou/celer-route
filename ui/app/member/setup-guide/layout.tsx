import { createFileRoute } from "@tanstack/react-router";
import SetupGuidePage from "./page";

// Member-self setup guide (/member/setup-guide). The /member parent layout
// owns the auth gate and MemberShell chrome; see ui/app/member/layout.tsx.
export const Route = createFileRoute("/member/setup-guide")({
	component: SetupGuidePage,
});