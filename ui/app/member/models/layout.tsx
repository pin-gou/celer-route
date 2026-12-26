import { createFileRoute } from "@tanstack/react-router";
import MemberModelsPage from "./page";

// Member effective model catalog (/member/models). The /member parent layout
// owns the auth gate and MemberShell chrome; see ui/app/member/layout.tsx.
export const Route = createFileRoute("/member/models")({
	component: MemberModelsPage,
});