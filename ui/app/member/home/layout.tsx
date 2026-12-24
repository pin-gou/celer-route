import { createFileRoute } from "@tanstack/react-router";
import MemberPortalPage from "./page";

// Member portal landing page (/member/home). The /member parent layout
// owns the auth gate and MemberShell chrome; this child only paints the
// landing view.
export const Route = createFileRoute("/member/home")({
	component: MemberPortalPage,
});