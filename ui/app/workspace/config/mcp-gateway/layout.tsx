import { createFileRoute, redirect } from "@tanstack/react-router";

// `/workspace/config/mcp-gateway` renders the same MCPView as
// `/workspace/mcp-settings`. Keep the old link reachable and redirect to the
// canonical MCP Settings entry under the MCP Gateway navigation item.
export const Route = createFileRoute("/workspace/config/mcp-gateway")({
	beforeLoad: () => {
		throw redirect({ to: "/workspace/mcp-settings", replace: true });
	},
});