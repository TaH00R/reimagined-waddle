package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const maxQueued = 50

// job is exactly contracts/job.schema.json.
type job struct {
	ID        string  `json:"id"`
	TaxonID   string  `json:"taxon_id"`
	Status    string  `json:"status"`
	Stage     string  `json:"stage"`
	AssetID   *string `json:"asset_id,omitempty"`
	ErrorCode *string `json:"error_code,omitempty"`
}

func (j job) done() bool { return j.Status != "queued" && j.Status != "running" }

const jobColumns = "id, taxon_id, status, stage, asset_id, error_code"

type querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func findJob(ctx context.Context, db querier, where string, args ...any) (job, error) {
	rows, err := db.Query(ctx, "SELECT "+jobColumns+" FROM job WHERE "+where, args...)
	if err != nil {
		return job{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[job])
}

// cacheKey identifies a result by its inputs. A change of image content,
// licence, model or pipeline gives a different key.
func cacheKey(taxon, sha1, license, model, pipeline string) string {
	b, _ := json.Marshal([]string{taxon, sha1, license, model, pipeline})
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func (a *api) createJob(w http.ResponseWriter, r *http.Request) error {
	ctx, taxon := r.Context(), r.PathValue("id")
	idem := r.Header.Get("Idempotency-Key")
	if len(idem) < 8 || len(idem) > 200 {
		return badRequest("An Idempotency-Key header of 8 to 200 characters is required.")
	}
	var body struct {
		MediaIDs []int64 `json:"media_ids"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if err := d.Decode(&body); err != nil {
		return badRequest("The body must be JSON with media_ids.")
	}
	if len(body.MediaIDs) != 1 {
		return badRequest("media_ids must name exactly one image: this backend reconstructs from a single photo.")
	}
	var sha1, license string
	err := a.db.QueryRow(ctx, `SELECT sha1, license FROM media WHERE id = $1 AND taxon_id = $2 AND withdrawn_at IS NULL`,
		body.MediaIDs[0], taxon).Scan(&sha1, &license)
	if errors.Is(err, pgx.ErrNoRows) {
		return fail(422, "media_not_available", "That image is not a vetted image of this species.")
	} else if err != nil {
		return err
	}
	var model, pipeline string
	err = a.db.QueryRow(ctx, "SELECT model_version, pipeline_version FROM worker ORDER BY last_seen DESC LIMIT 1").Scan(&model, &pipeline)
	if errors.Is(err, pgx.ErrNoRows) {
		return fail(503, "no_worker", "No reconstruction worker has ever connected.")
	} else if err != nil {
		return err
	}
	key := cacheKey(taxon, sha1, license, model, pipeline)

	// A replayed key returns its job; the same key for other work is an error.
	var prior string
	err = a.db.QueryRow(ctx, "SELECT cache_key FROM job WHERE idempotency_key = $1", idem).Scan(&prior)
	if err == nil {
		if prior != key {
			return fail(409, "idempotency_conflict", "That Idempotency-Key was used for a different request.")
		}
		j, err := findJob(ctx, a.db, "idempotency_key = $1", idem)
		if err != nil {
			return err
		}
		reply(w, 200, j)
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	const reusable = `cache_key = $1 AND (status IN ('queued', 'running') OR (status = 'succeeded' AND EXISTS
		(SELECT 1 FROM asset x WHERE x.id = job.asset_id AND x.status = 'ready'))) ORDER BY created_at DESC LIMIT 1`
	if j, err := findJob(ctx, a.db, reusable, key); err == nil {
		reply(w, 200, j)
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if !a.cfg.CreateRate.Allow() {
		return fail(429, "rate_limited", "Too many new reconstructions. Try again shortly.")
	}
	var queued int
	if err := a.db.QueryRow(ctx, "SELECT count(*) FROM job WHERE status = 'queued'").Scan(&queued); err != nil {
		return err
	}
	if queued >= maxQueued {
		return fail(429, "queue_full", "The reconstruction queue is full. Try again later.")
	}
	attempts := 3
	if n, err := strconv.Atoi(os.Getenv("MAX_GENERATION_ATTEMPTS")); err == nil && n > 0 {
		attempts = n
	}
	_, err = a.db.Exec(ctx, `INSERT INTO job (id, taxon_id, media_id, cache_key, model_version, pipeline_version, idempotency_key, max_attempts)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, "job_"+rand.Text(), taxon, body.MediaIDs[0], key, model, pipeline, idem, attempts)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		// Another request for the same result won the race.
		j, err := findJob(ctx, a.db, reusable, key)
		if err != nil {
			return err
		}
		reply(w, 200, j)
		return nil
	} else if err != nil {
		return err
	}
	j, err := findJob(ctx, a.db, "idempotency_key = $1", idem)
	if err != nil {
		return err
	}
	w.Header().Set("Location", "/v1/jobs/"+j.ID)
	reply(w, 202, j)
	return nil
}

func (a *api) getJob(w http.ResponseWriter, r *http.Request) error {
	j, err := findJob(r.Context(), a.db, "id = $1", r.PathValue("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound("job")
	} else if err != nil {
		return err
	}
	reply(w, 200, j)
	return nil
}

func (a *api) cancelJob(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	tag, err := a.db.Exec(r.Context(), `UPDATE job SET status = 'cancelled', stage = 'cancelled', finished_at = now(),
		lease_owner = NULL, lease_until = NULL WHERE id = $1 AND status IN ('queued', 'running')`, id)
	if err != nil {
		return err
	}
	j, err := findJob(r.Context(), a.db, "id = $1", id)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound("job")
	} else if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 && j.Status != "cancelled" {
		return fail(409, "job_finished", "The job already finished.")
	}
	reply(w, 200, j)
	return nil
}

// jobEvents streams a "job" event for each state change until the job ends.
func (a *api) jobEvents(w http.ResponseWriter, r *http.Request) error {
	ctx, id := r.Context(), r.PathValue("id")
	j, err := findJob(ctx, a.db, "id = $1", id)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound("job")
	} else if err != nil {
		return err
	}
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	var last string
	tick := time.NewTicker(a.cfg.PollEvery)
	defer tick.Stop()
	quiet := time.Now()
	for {
		b, _ := json.Marshal(j)
		if s := string(b); s != last {
			fmt.Fprintf(w, "event: job\ndata: %s\n\n", s)
			last, quiet = s, time.Now()
		} else if time.Since(quiet) > 15*time.Second {
			fmt.Fprint(w, ": keep-alive\n\n")
			quiet = time.Now()
		}
		if rc.Flush() != nil || j.done() {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		// The stream has started, so an error can only end it; clients reconnect.
		if j, err = findJob(ctx, a.db, "id = $1", id); err != nil {
			return nil
		}
	}
}

func (a *api) getQueue(w http.ResponseWriter, r *http.Request) error {
	var out json.RawMessage
	err := a.db.QueryRow(r.Context(), `SELECT jsonb_build_object(
		'queued', (SELECT count(*) FROM job WHERE status = 'queued'),
		'running', (SELECT count(*) FROM job WHERE status = 'running'),
		'workers_online', (SELECT count(*) FROM worker WHERE last_seen > now() - interval '45 seconds'),
		'device', (SELECT device FROM worker ORDER BY last_seen DESC LIMIT 1),
		'finished', (SELECT jsonb_build_object('count', count(*),
			'p50_seconds', percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM finished_at - started_at)),
			'p95_seconds', percentile_cont(0.95) WITHIN GROUP (ORDER BY extract(epoch FROM finished_at - started_at)))
			FROM job WHERE status = 'succeeded'),
		'failed', (SELECT coalesce(jsonb_object_agg(error_code, n), '{}') FROM
			(SELECT error_code, count(*) n FROM job WHERE status = 'failed' GROUP BY 1) f))`).Scan(&out)
	if err != nil {
		return err
	}
	reply(w, 200, out)
	return nil
}
