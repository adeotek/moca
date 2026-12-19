package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
)

// Adapter streams one model turn. emit receives deltas and completed tool
// calls in order; the returned Response holds the assembled message.
type Adapter interface {
	Stream(ctx context.Context, req llm.Request, emit func(llm.Event)) (llm.Response, error)
}

// KeepaliveAdapter is the optional cache-refresh seam: it re-sends a cached
// request with a 1-token output ceiling and returns the usage. The request's
// thinking parameters are kept verbatim so the prompt-cache key is unchanged;
// a request that cannot take a 1-token ceiling returns ErrKeepaliveUnsupported.
type KeepaliveAdapter interface {
	Keepalive(ctx context.Context, req llm.Request) (llm.Usage, error)
}

// ErrKeepaliveUnsupported is returned by Keepalive when the request's
// parameters cannot be re-sent with a 1-token ceiling without changing its
// prompt-cache key (anthropic budget-mode thinking).
var ErrKeepaliveUnsupported = errors.New("keepalive unsupported for this request")

type Credential struct {
	Token   string
	OAuth   bool              // bearer token from `moca login` (phase 7)
	Headers map[string]string // provider-specific request extras (e.g. OpenCode Go session routing)
}

type CredentialFunc func(ctx context.Context, req llm.Request) (Credential, error)

// post sends a JSON body and returns the response on 2xx; non-2xx becomes *HTTPError.
func post(ctx context.Context, hc *http.Client, url string, hdr http.Header, body any) (*http.Response, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	r.Header = hdr
	r.Header.Set("User-Agent", "moca/"+config.Version)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "text/event-stream")
	resp, err := hc.Do(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		defer resp.Body.Close()
		return nil, newHTTPError(resp)
	}
	// A 200 that is not an event stream (gateway error page, wrong endpoint) is
	// not a truncated turn; surface it instead of retrying it five times.
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(strings.ToLower(ct), "text/event-stream") {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		return nil, fmt.Errorf("unexpected %s response, want text/event-stream: %s", ct, b)
	}
	return resp, nil
}
