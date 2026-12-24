import { createFileRoute } from "@tanstack/react-router";
import KeyRequestsPage from "./page";

// /workspace/governance/key-requests — admin approval queue for member
// key requests (join_team / extend_quota / add_vk).
export const Route = createFileRoute("/workspace/governance/key-requests")({
	component: KeyRequestsPage,
});