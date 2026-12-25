import { createFileRoute } from "@tanstack/react-router";
import AlertEventDetailPage from "./page";

export const Route = createFileRoute("/workspace/alerting/events/$eventId")({
	component: AlertEventDetailPage,
});