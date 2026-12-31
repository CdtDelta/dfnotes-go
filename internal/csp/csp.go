package csp

import (
	"net/http"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

// contentSecurityPolicy is defense in depth against script injection through
// rendered note HTML. It is sent as a response header rather than a meta tag
// because the header applies before the document parser runs (a meta tag let
// the WebKitGTK preload scanner fetch a remote <img> in testing) and because
// frame-ancestors is ignored in a meta tag.
//
// script-src must never include 'unsafe-inline' or 'unsafe-eval'; Wails loads
// its runtime and IPC shims as same-origin <script src> tags, and Go-to-JS
// calls (events, binding callbacks) run through the native WebView evaluate
// API, which page CSP does not govern.
var contentSecurityPolicy = strings.Join([]string{
	"default-src 'none'",
	"script-src 'self'",
	// No 'unsafe-inline': notes render with raw HTML off, so no style=""
	// attribute or <style> element can come from note text, and the app's own
	// styling goes through stylesheets and the CSSOM (React style props),
	// which this directive does not restrict.
	"style-src 'self'",
	// data: carries attachment images; blob: is unused today but harmless
	// because blob URLs can only be minted by script that already runs here.
	"img-src 'self' data: blob:",
	"font-src 'self' data:",
	"connect-src 'self'",
	"object-src 'none'",
	"base-uri 'none'",
	"form-action 'none'",
	"frame-src 'none'",
	"frame-ancestors 'none'",
}, "; ")

// trustedTypesReportOnly asks the WebView to report, without blocking, every
// text-to-HTML write that does not go through the dfnotes-note policy
// (frontend/src/utils/trustedHtml.ts). It is report-only because React and
// the Wails runtime have not been proven clean under enforcement on every
// platform; the reports land in the log as [CSP] lines. WebViews without
// Trusted Types ignore it.
var trustedTypesReportOnly = strings.Join([]string{
	"require-trusted-types-for 'script'",
	"trusted-types dfnotes-note",
}, "; ")

// Middleware returns the AssetServer middleware for this build: the policy
// headers in a production build, nothing under wails dev.
func Middleware() assetserver.Middleware { return assetMiddleware }

// withCSP sets the Content-Security-Policy headers on every AssetServer
// response, including the index.html that Wails rewrites to inject its
// runtime scripts.
func withCSP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		w.Header().Set("Content-Security-Policy-Report-Only", trustedTypesReportOnly)
		next.ServeHTTP(w, r)
	})
}
