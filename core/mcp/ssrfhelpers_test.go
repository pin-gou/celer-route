package mcp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pin-gou/celer-route/core/network"
)

// allowLoopbackMCPDialerForTest lets a single test reach a local httptest MCP
// server without weakening the strict production dialer for other tests or
// production code. Restored automatically when the test finishes.
func allowLoopbackMCPDialerForTest(t *testing.T) {
	t.Helper()
	prev := mcpDialContextFactory
	mcpDialContextFactory = func(timeout time.Duration) func(ctx context.Context, netw, addr string) (net.Conn, error) {
		return (&net.Dialer{Timeout: timeout}).DialContext
	}
	t.Cleanup(func() { mcpDialContextFactory = prev })
}

func TestFormatMCPSSRFErrorAddsOperatorGuidance(t *testing.T) {
	blocked := fmt.Errorf("%w 10.0.0.5 (host internal.example)", network.ErrNonPublicAddress)
	err := formatMCPSSRFError(blocked)
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{
		"strict SSRF policy",
		"reverse proxy",
		"allowlist",
		"public entrypoint",
		"does not provide a setting",
		"10.0.0.5",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("guided error missing %q: %v", want, err)
		}
	}
	if !errors.Is(err, network.ErrNonPublicAddress) {
		t.Fatalf("guided error must wrap the SSRF sentinel: %v", err)
	}
}

func TestFormatMCPSSRFErrorLeavesOtherErrorsUnchanged(t *testing.T) {
	orig := errors.New("connection refused")
	if got := formatMCPSSRFError(orig); got != orig {
		t.Fatalf("non-SSRF error should be returned unchanged, got %v", got)
	}
	if got := formatMCPSSRFError(nil); got != nil {
		t.Fatalf("nil should stay nil, got %v", got)
	}
}

func TestMCPSSRFSafeDialContextBlocksLoopbackWithGuidance(t *testing.T) {
	dial := mcpSSRFSafeDialContext(time.Second)
	_, err := dial(context.Background(), "tcp", "127.0.0.1:80")
	if err == nil {
		t.Fatal("loopback MCP target must be blocked")
	}
	if !errors.Is(err, network.ErrNonPublicAddress) {
		t.Fatalf("expected non-public sentinel, got %v", err)
	}
	for _, want := range []string{"strict SSRF policy", "reverse proxy", "allowlist", "does not provide a setting"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("blocked dial error missing %q: %v", want, err)
		}
	}
}
