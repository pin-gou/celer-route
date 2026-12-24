import { createFileRoute } from "@tanstack/react-router";
import MyUsagePage from "./page";

// Member-self usage page (/member/usage). The /member parent layout owns
// the auth gate and MemberShell chrome; see ui/app/member/layout.tsx.
export const Route = createFileRoute("/member/usage")({
	component: MyUsagePage,
});