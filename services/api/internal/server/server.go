// Package server implements the atlas HTTP API described in openapi.yaml.
package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/time/rate"
)

// Config holds deployment settings.
type Config struct {
	AssetRoot string
	Token     string // bearer token for creating and cancelling jobs; empty disables both
	// PollEvery is how often an event stream checks its job. Zero means 700ms.
	PollEvery time.Duration
	// CreateRate limits accepted reconstruction requests. Nil means one per 2s, burst 10.
	CreateRate *rate.Limiter
}

type api struct {
	db     *pgxpool.Pool
	cfg    Config
	assets *os.Root
}

// New returns the API handler.
func New(db *pgxpool.Pool, cfg Config) (http.Handler, error) {
	root, err := os.OpenRoot(cfg.AssetRoot) // keeps every asset read inside the directory
	if err != nil {
		return nil, err
	}
	if cfg.PollEvery == 0 {
		cfg.PollEvery = 700 * time.Millisecond
	}
	if cfg.CreateRate == nil {
		cfg.CreateRate = rate.NewLimiter(rate.Every(2*time.Second), 10)
	}
	a := &api{db: db, cfg: cfg, assets: root}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /readyz", a.ready)
	handle := func(pattern string, f func(http.ResponseWriter, *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) { a.finish(w, r, f(w, r)) })
	}
	handle("GET /v1/species", a.listSpecies)
	handle("GET /v1/species/{id}", a.getSpecies)
	handle("GET /v1/species/{id}/occurrences", a.getOccurrences)
	handle("GET /v1/species/{id}/assets", a.getAssets)
	handle("POST /v1/species/{id}/reconstructions", a.authed(a.createJob))
	handle("GET /v1/facets", a.getFacets)
	handle("GET /v1/ocean", a.getOcean)
	handle("GET /v1/cutouts/{file}", a.getCutout)
	handle("GET /v1/queue", a.getQueue)
	handle("GET /v1/jobs/{id}", a.getJob)
	handle("GET /v1/jobs/{id}/events", a.jobEvents)
	handle("DELETE /v1/jobs/{id}", a.authed(a.cancelJob))
	handle("GET /v1/assets/{id}", a.getAsset)
	handle("GET /v1/assets/{id}/model.glb", a.getModel)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { a.finish(w, r, notFound("route")) })
	return logged(mux), nil
}

// apiError is an error whose code and message are safe to return.
type apiError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *apiError) Error() string { return e.Code + ": " + e.Message }

func fail(status int, code, msg string) error { return &apiError{status, code, msg} }
func notFound(what string) error              { return fail(404, "not_found", "No such "+what+".") }
func badRequest(msg string) error             { return fail(400, "invalid_request", msg) }

func (a *api) finish(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil || r.Context().Err() != nil {
		return
	}
	var e *apiError
	if !errors.As(err, &e) {
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		e = &apiError{500, "internal", "Something went wrong on our side."}
	}
	if e.Status == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", "5")
	}
	reply(w, e.Status, map[string]any{"error": e})
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (a *api) authed(f func(http.ResponseWriter, *http.Request) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		if a.cfg.Token == "" {
			return fail(503, "generation_disabled", "Model generation is turned off: GENERATION_TOKEN is not set.")
		}
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		x, y := sha256.Sum256([]byte(got)), sha256.Sum256([]byte(a.cfg.Token))
		if !ok || subtle.ConstantTimeCompare(x[:], y[:]) != 1 {
			return fail(401, "unauthorized", "A valid bearer token is required.")
		}
		return f(w, r)
	}
}

func (a *api) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	var ok bool
	if err := a.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migration)").Scan(&ok); err != nil || !ok {
		reply(w, 503, map[string]string{"status": "database unavailable"})
		return
	}
	reply(w, 200, map[string]string{"status": "ready"})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(c int)           { s.status = c; s.ResponseWriter.WriteHeader(c) }
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		sw := &statusWriter{w, 200}
		next.ServeHTTP(sw, r)
		slog.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.status, "ms", time.Since(start).Milliseconds())
	})
}

// Cursors are opaque to clients; today they carry an offset.
func encodeCursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte("o" + strconv.Itoa(offset)))
}

func decodeCursor(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err == nil && len(b) > 1 && b[0] == 'o' {
		if n, err := strconv.Atoi(string(b[1:])); err == nil && n >= 0 && n <= 1_000_000 {
			return n, nil
		}
	}
	return 0, badRequest("cursor is not valid.")
}
