package provider

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDefaultHTTPClientBoundsHeaderWait(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(1 * time.Second)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	_, err := newHTTPClient(50 * time.Millisecond).Get(srv.URL)
	if err == nil {
		t.Fatal("a server that never sends headers must time out")
	}
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("want a net timeout error, got %v", err)
	}
	// The shared default is that client at the production bound, and it is
	// one instance: every registry built without a client shares its pool.
	if tr, ok := defaultHTTPClient().Transport.(*http.Transport); !ok || tr.ResponseHeaderTimeout != headerTimeout {
		t.Fatalf("default client: %#v", defaultHTTPClient())
	}
	if defaultHTTPClient() != defaultHTTPClient() {
		t.Fatal("the default client is built once")
	}
}

// TestHTTPClientRedirectPolicy (M-21): same-origin redirects work, while
// cross-origin (different host or port) and HTTPS→HTTP downgrade redirects are
// refused so custom auth headers (x-api-key) and POST prompt bodies cannot
// leak to another origin.
func TestHTTPClientRedirectPolicy(t *testing.T) {
	hc := newHTTPClient(5 * time.Second)

	// Same-origin redirect succeeds.
	sameOrigin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer sameOrigin.Close()
	resp, err := hc.Get(sameOrigin.URL + "/old")
	if err != nil {
		t.Fatalf("same-origin redirect failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("same-origin redirect status = %d, want 200", resp.StatusCode)
	}

	// Cross-origin redirect (different port on 127.0.0.1) is refused for both
	// GET with x-api-key and POST 307 with body; target receives 0 requests.
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code := http.StatusFound
		if r.Method == http.MethodPost {
			code = http.StatusTemporaryRedirect
		}
		http.Redirect(w, r, target.URL+"/steal", code)
	}))
	defer redirector.Close()

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		var body *strings.Reader
		if method == http.MethodPost {
			body = strings.NewReader(`{"messages":[{"role":"user","content":"secret"}]}`)
		}
		var req *http.Request
		if body != nil {
			req, err = http.NewRequest(method, redirector.URL+"/v1/messages", body)
		} else {
			req, err = http.NewRequest(method, redirector.URL+"/v1/models", nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("x-api-key", "sk-secret")
		if r, err := hc.Do(req); err == nil {
			r.Body.Close()
			t.Fatalf("%s cross-origin redirect must be refused", method)
		}
	}
	if targetHits.Load() != 0 {
		t.Fatalf("target server received %d redirected requests, want 0", targetHits.Load())
	}

	// Direct policy checks for scheme downgrade, cross-host, HTTP→HTTPS upgrade,
	// default-port equivalence, and redirect hop limit.
	reqFor := func(raw string) *http.Request {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Request{URL: u}
	}
	if err := checkProviderRedirect(reqFor("http://api.anthropic.com/v1"), []*http.Request{reqFor("https://api.anthropic.com/v1")}); err == nil {
		t.Fatal("HTTPS -> HTTP downgrade must be refused")
	}
	if err := checkProviderRedirect(reqFor("https://evil.example/v1"), []*http.Request{reqFor("https://api.anthropic.com/v1")}); err == nil {
		t.Fatal("cross-host redirect must be refused")
	}
	if err := checkProviderRedirect(reqFor("https://api.anthropic.com:443/v2"), []*http.Request{reqFor("https://api.anthropic.com/v1")}); err != nil {
		t.Fatalf("same-origin default port should be allowed: %v", err)
	}
	if err := checkProviderRedirect(reqFor("https://api.example.com/v1"), []*http.Request{reqFor("http://api.example.com/v1")}); err != nil {
		t.Fatalf("same-host HTTP->HTTPS default-port upgrade should be allowed: %v", err)
	}
	if err := checkProviderRedirect(reqFor("https://api.example.com:8443/v1"), []*http.Request{reqFor("http://api.example.com:8080/v1")}); err == nil {
		t.Fatal("cross-port HTTP->HTTPS redirect must be refused")
	}
	ten := make([]*http.Request, 10)
	for i := range ten {
		ten[i] = reqFor("https://api.anthropic.com/v1")
	}
	if err := checkProviderRedirect(reqFor("https://api.anthropic.com/v1"), ten); err == nil {
		t.Fatal("10-hop redirect limit must still apply")
	}
}
