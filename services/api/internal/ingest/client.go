package ingest

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/time/rate"
)

const (
	maxResponse = 64 << 20
	maxTries    = 6
)

// Client fetches source records politely: a rate limit per host, retries with
// backoff, and an on-disk response cache. The cache is the import checkpoint,
// so an interrupted run resumes without repeating finished requests.
type Client struct {
	// UserAgent names this client to the sources. The default is generic;
	// operators can set HTTP_USER_AGENT to identify themselves.
	UserAgent string
	HTTP      *http.Client
	CacheDir  string
	Backoff   time.Duration
	limits    map[string]*rate.Limiter
}

func NewClient(cacheDir string) *Client {
	every := func(d time.Duration) *rate.Limiter { return rate.NewLimiter(rate.Every(d), 1) }
	return &Client{
		UserAgent: cmp.Or(os.Getenv("HTTP_USER_AGENT"), "species-atlas-client/0.1"),
		HTTP:      &http.Client{Timeout: 90 * time.Second},
		CacheDir:  cacheDir,
		Backoff:   2 * time.Second,
		limits: map[string]*rate.Limiter{
			"www.marinespecies.org": every(200 * time.Millisecond),
			"api.obis.org":          every(250 * time.Millisecond),
			"api.gbif.org":          every(250 * time.Millisecond),
			"query.wikidata.org":    every(2 * time.Second),
			"commons.wikimedia.org": every(time.Second),
			"en.wikipedia.org":      every(time.Second),
		},
	}
}

type cached struct {
	Retrieved time.Time       `json:"retrieved"`
	URL       string          `json:"url"`
	Body      json.RawMessage `json:"body"`
}

// GetJSON decodes the response into out and returns when it was retrieved.
// A 204 response leaves out untouched. A non-nil form makes it a POST.
func (c *Client) GetJSON(ctx context.Context, rawURL string, form url.Values, out any) (time.Time, error) {
	sum := sha256.Sum256([]byte(rawURL + "\n" + form.Encode()))
	path := filepath.Join(c.CacheDir, hex.EncodeToString(sum[:])+".json")
	if b, err := os.ReadFile(path); err == nil {
		var hit cached
		if json.Unmarshal(b, &hit) == nil {
			return hit.Retrieved, decode(hit.Body, out)
		}
	}
	body, err := c.fetch(ctx, rawURL, form)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: %w", rawURL, err)
	}
	now := time.Now().UTC()
	b, err := json.Marshal(cached{now, rawURL, body})
	if err != nil {
		return now, fmt.Errorf("%s: response is not JSON: %w", rawURL, err)
	}
	if err := os.MkdirAll(c.CacheDir, 0o755); err != nil {
		return now, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return now, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return now, err
	}
	return now, decode(body, out)
}

func decode(b json.RawMessage, out any) error {
	if string(b) == "null" {
		return nil
	}
	return json.Unmarshal(b, out)
}

var errRetry = errors.New("temporary failure")

func (c *Client) fetch(ctx context.Context, rawURL string, form url.Values) (json.RawMessage, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	limit, ok := c.limits[u.Host]
	if !ok {
		return nil, fmt.Errorf("host %q is not an enabled source", u.Host)
	}
	wait := c.Backoff
	for try := 1; ; try++ {
		if err := limit.Wait(ctx); err != nil {
			return nil, err
		}
		tryCtx, cancel := ctx, context.CancelFunc(func() {})
		if u.Host == "api.gbif.org" { // answers often freeze part-way; a fresh request is quicker
			tryCtx, cancel = context.WithTimeout(ctx, 20*time.Second)
		}
		body, after, err := c.once(tryCtx, rawURL, form)
		cancel()
		if tryCtx.Err() != nil && ctx.Err() == nil && err != nil {
			err = fmt.Errorf("%w: %w", errRetry, err)
		}
		if err == nil || !errors.Is(err, errRetry) || try == maxTries {
			return body, err
		}
		d := max(wait, after)
		slog.Warn("retrying", "host", u.Host, "try", try, "wait", d, "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(d):
		}
		wait *= 2
	}
}

func (c *Client) once(ctx context.Context, rawURL string, form url.Values) (json.RawMessage, time.Duration, error) {
	method, reqBody := http.MethodGet, io.Reader(nil)
	if form != nil {
		method, reqBody = http.MethodPost, strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reqBody)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/sparql-results+json, application/json")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		return nil, 0, fmt.Errorf("%w: %v", errRetry, err)
	}
	defer res.Body.Close()
	after, _ := strconv.Atoi(res.Header.Get("Retry-After"))
	pause := min(time.Duration(after)*time.Second, 2*time.Minute)
	switch {
	case res.StatusCode == http.StatusNoContent:
		return json.RawMessage("null"), 0, nil
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
		return nil, pause, fmt.Errorf("%w: http %d", errRetry, res.StatusCode)
	case res.StatusCode != http.StatusOK:
		return nil, 0, fmt.Errorf("http %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %v", errRetry, err)
	}
	if len(b) > maxResponse {
		return nil, 0, errors.New("response too large")
	}
	if !json.Valid(b) {
		return nil, pause, fmt.Errorf("%w: body is not JSON", errRetry)
	}
	return b, 0, nil
}
