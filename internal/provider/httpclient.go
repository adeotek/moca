package provider

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// headerTimeout bounds the wait for provider response headers: the SSE stall
// timeout only covers the response body, so a server that accepts a request
// and then goes silent would hang an unattended run forever (seen once in
// the live ship-gate runs).
const headerTimeout = 120 * time.Second

// defaultHTTPClient is the client NewRegistry uses when its caller passes
// nil. Built once: `moca acp` makes a registry per session/new and
// authenticate, and one shared transport keeps one connection pool.
var defaultHTTPClient = sync.OnceValue(func() *http.Client { return newHTTPClient(headerTimeout) })

// DefaultHTTPClient returns the shared provider HTTP client (the same one a
// nil client selects), so a caller that must wrap its transport (ACP's
// request-bound cancellation) binds the real production client.
func DefaultHTTPClient() *http.Client { return defaultHTTPClient() }

// newHTTPClient clones http.DefaultTransport (proxy env, dial and TLS
// timeouts), bounds the wait for response headers, and refuses cross-origin
// or scheme-downgrade redirects so provider API keys and POST prompt bodies
// are never forwarded to another host.
func newHTTPClient(header time.Duration) *http.Client {
	tr, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Client{Transport: http.DefaultTransport, CheckRedirect: checkProviderRedirect}
	}
	ct := tr.Clone()
	ct.ResponseHeaderTimeout = header
	return &http.Client{Transport: ct, CheckRedirect: checkProviderRedirect}
}

// checkProviderRedirect allows same-origin redirects (and same-host HTTP→HTTPS
// upgrades on default ports) up to Go's default 10-hop limit, and rejects
// cross-host, cross-port, or HTTPS→HTTP downgrade redirects. Go's net/http
// does not strip custom auth headers (such as x-api-key or session routing
// headers) on cross-origin redirects and replays POST bodies on 307/308.
func checkProviderRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if len(via) == 0 || via[len(via)-1].URL == nil || req.URL == nil {
		return nil
	}
	prev := via[len(via)-1].URL
	next := req.URL
	prevScheme := strings.ToLower(prev.Scheme)
	nextScheme := strings.ToLower(next.Scheme)
	if prevScheme == "https" && nextScheme != "https" {
		return fmt.Errorf("refusing redirect downgrade (%s://%s -> %s://%s)", prev.Scheme, prev.Host, next.Scheme, next.Host)
	}
	if !strings.EqualFold(prev.Hostname(), next.Hostname()) {
		return fmt.Errorf("refusing cross-host redirect (%s://%s -> %s://%s)", prev.Scheme, prev.Host, next.Scheme, next.Host)
	}
	if prevScheme == nextScheme {
		if effectivePort(prev) != effectivePort(next) {
			return fmt.Errorf("refusing cross-port redirect (%s://%s -> %s://%s)", prev.Scheme, prev.Host, next.Scheme, next.Host)
		}
		return nil
	}
	if prevScheme != "http" || nextScheme != "https" || effectivePort(prev) != "80" || effectivePort(next) != "443" {
		return fmt.Errorf("refusing cross-origin redirect (%s://%s -> %s://%s)", prev.Scheme, prev.Host, next.Scheme, next.Host)
	}
	return nil
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	}
	return ""
}
