import { createFileRoute } from "@tanstack/react-router";
import MyKeysPage from "./page";

// Member-self VK list (/member/keys). The /member parent layout owns the
// auth gate and MemberShell chrome; see ui/app/member/layout.tsx.
export const Route = createFileRoute("/member/keys")({
	component: MyKeysPage,
});