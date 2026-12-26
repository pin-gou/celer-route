package extnotify

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"time"

	corenetwork "github.com/pin-gou/celer-route/core/network"
)

// networkSSRFDialContext delegates to the shared strict SSRF dialer: every
// resolved IP is validated at dial time (rebinding-safe), blocking loopback,
// private, CGNAT, link-local, unspecified, multicast and metadata targets.
func networkSSRFDialContext() func(ctx context.Context, network, addr string) (net.Conn, error) {
	return corenetwork.SSRFSafeDialContext(0)
}

func isSSRFBlockedErr(err error) bool {
	return errors.Is(err, corenetwork.ErrNonPublicAddress)
}

// NewDefaultSlackHTTPClient builds the production Slack HTTP client: strict
// SSRF dialer, TLS >= 1.2 with certificate verification, no proxy env
// inheritance, and redirects refused (never follow a 3xx to a new host).
func NewDefaultSlackHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:           nil,
			DialContext:     networkSSRFDialContext(),
			TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
			MaxIdleConns:    4,
			IdleConnTimeout: 30 * time.Second,
		},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}
