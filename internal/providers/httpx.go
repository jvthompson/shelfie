package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const maxBody = 4 << 20 // upper bound on any provider response

// Client is a shared HTTP client that identifies Shelfie with a User-Agent, bounds
// response sizes and request time, and never leaks query strings (which can carry API
// keys) into error messages.
type Client struct {
	hc *http.Client
	ua string
}

func NewClient(userAgent string) *Client {
	if userAgent == "" {
		userAgent = "Shelfie"
	}
	return &Client{hc: &http.Client{Timeout: 15 * time.Second}, ua: userAgent}
}

// StatusError is returned for non-2xx responses.
type StatusError struct {
	Code int
	Host string
}

func (e *StatusError) Error() string { return fmt.Sprintf("%s returned HTTP %d", e.Host, e.Code) }

// request describes one outgoing call.
type request struct {
	method  string
	url     string
	headers map[string]string
	body    string
	limiter *rate.Limiter
}

// do sends the request and decodes a JSON response into out.
func (c *Client) do(ctx context.Context, r request, out any) error {
	if r.limiter != nil {
		if err := r.limiter.Wait(ctx); err != nil {
			return err
		}
	}
	var body io.Reader
	if r.body != "" {
		body = strings.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, r.url, body)
	if err != nil {
		return redact(err)
	}
	req.Header.Set("User-Agent", c.ua)
	req.Header.Set("Accept", "application/json")
	for k, v := range r.headers {
		req.Header.Set(k, v)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return redact(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return &StatusError{Code: resp.StatusCode, Host: req.URL.Host}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out); err != nil {
		return fmt.Errorf("decoding response from %s: %w", req.URL.Host, err)
	}
	return nil
}

func (c *Client) get(ctx context.Context, lim *rate.Limiter, rawURL string, headers map[string]string, out any) error {
	return c.do(ctx, request{method: http.MethodGet, url: rawURL, headers: headers, limiter: lim}, out)
}

// redact strips the URL (and so any API key in its query string) from transport errors.
func redact(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		host := ""
		if u, perr := url.Parse(ue.URL); perr == nil {
			host = u.Host
		}
		return fmt.Errorf("%s %s: %w", ue.Op, host, ue.Err)
	}
	return err
}

// ---- small TTL cache for search results ----

type cacheEntry struct {
	at  time.Time
	res []Result
}

type searchCache struct {
	mu  sync.Mutex
	ttl time.Duration
	m   map[string]cacheEntry
}

func newSearchCache() *searchCache {
	return &searchCache{ttl: 5 * time.Minute, m: map[string]cacheEntry{}}
}

func (c *searchCache) get(key string) ([]Result, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok || time.Since(e.at) > c.ttl {
		delete(c.m, key)
		return nil, false
	}
	return append([]Result(nil), e.res...), true
}

func (c *searchCache) set(key string, res []Result) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.m) >= 500 { // bound memory: drop everything rather than track LRU
		c.m = map[string]cacheEntry{}
	}
	c.m[key] = cacheEntry{at: time.Now(), res: append([]Result(nil), res...)}
}

// ---- helpers shared by providers ----

func yearFrom(s string) *int {
	if len(s) < 4 {
		return nil
	}
	var y int
	if _, err := fmt.Sscanf(s[:4], "%d", &y); err != nil || y < 1000 || y > 2999 {
		return nil
	}
	return &y
}

func truncate(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}

func joinMax(names []string, n int) string {
	if len(names) > n {
		names = names[:n]
	}
	return strings.Join(names, ", ")
}
