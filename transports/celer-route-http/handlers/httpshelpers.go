package handlers

import "github.com/valyala/fasthttp"

// isHTTPSRequest reports whether the request arrived over TLS, either directly
// (fasthttp's TLS connection) or via a TLS-terminating reverse proxy that set
// X-Forwarded-Proto: https. It is the single HTTPS predicate shared by
// SecurityHeadersMiddleware (HSTS) and the admin/member session cookies
// (Secure), so direct-TLS deployments get the same protection as proxied ones.
func isHTTPSRequest(ctx *fasthttp.RequestCtx) bool {
	if ctx == nil {
		return false
	}
	return string(ctx.Request.Header.Peek("X-Forwarded-Proto")) == "https" || ctx.IsTLS()
}
