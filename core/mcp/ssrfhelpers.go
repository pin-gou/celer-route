package mcp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/pin-gou/celer-route/core/network"
)

// mcpSSRFGuidance explains why an MCP HTTP/SSE connection was blocked and how
// operators can legitimately reach an internal/local server. This release
// deliberately has no allow_private_network switch; the dial-time policy stays
// strict (loopback/private/CGNAT/link-local/metadata rejected).
const mcpSSRFGuidance = "MCP server connection blocked by the strict SSRF policy (loopback, private, CGNAT, link-local and metadata targets are rejected); to reach an internal or local MCP server, expose it through an operator-managed reverse proxy, allowlist, or public entrypoint — this release does not provide a setting to relax the policy"

// formatMCPSSRFError adds operator guidance when err is the strict SSRF policy
// rejection; all other dial errors are returned unchanged. The original error
// (including host/address) stays wrapped for diagnosis.
func formatMCPSSRFError(err error) error {
	if err == nil || !errors.Is(err, network.ErrNonPublicAddress) {
		return err
	}
	return fmt.Errorf("%s: %w", mcpSSRFGuidance, err)
}

// mcpSSRFSafeDialContext is the MCP-specific wrapper around the shared strict
// SSRF dialer. Every dial still goes through network.SSRFSafeDialContext; the
// wrapper only enriches the blocked-address error with operator guidance.
func mcpSSRFSafeDialContext(dialTimeout time.Duration) func(ctx context.Context, netw, addr string) (net.Conn, error) {
	safeDial := network.SSRFSafeDialContext(dialTimeout)
	return func(ctx context.Context, netw, addr string) (net.Conn, error) {
		conn, err := safeDial(ctx, netw, addr)
		if err != nil {
			return nil, formatMCPSSRFError(err)
		}
		return conn, nil
	}
}

// mcpDialContextFactory is the seam buildTLSHTTPClient uses to obtain its
// dialer. Production always uses mcpSSRFSafeDialContext; package tests that
// exercise real loopback httptest MCP servers swap in a direct dialer for the
// duration of that test only, keeping the production policy strict.
var mcpDialContextFactory = mcpSSRFSafeDialContext
