import { createFileRoute } from "@tanstack/react-router";
import NotificationChannelsPage from "./page";

export const Route = createFileRoute("/workspace/config/notifications")({
	component: NotificationChannelsPage,
});