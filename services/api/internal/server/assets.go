package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// asset follows contracts/asset.schema.json, with extra descriptive fields.
type asset struct {
	ID              string          `json:"id"`
	TaxonID         string          `json:"taxon_id"`
	Kind            string          `json:"kind"`
	Format          string          `json:"format"`
	ModelVersion    string          `json:"model_version"`
	PipelineVersion string          `json:"pipeline_version"`
	License         string          `json:"license"`
	Sources         json.RawMessage `json:"sources"`
	Metrics         json.RawMessage `json:"metrics"`
	Bytes           int64           `json:"bytes"`
	CreatedAt       time.Time       `json:"created_at"`
	URL             string          `json:"url"`
}

const assetColumns = `id, taxon_id, kind, format, model_version, pipeline_version, provenance->>'license',
	provenance->'sources', metrics, bytes, created_at, '/v1/assets/' || id || '/model.glb'`

func (a *api) getAssets(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	var ok bool
	if err := a.db.QueryRow(r.Context(), "SELECT EXISTS (SELECT 1 FROM taxon WHERE id = $1 AND rank = 'Species')", id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return notFound("species")
	}
	rows, err := a.db.Query(r.Context(), "SELECT "+assetColumns+" FROM asset WHERE taxon_id = $1 AND status = 'ready' ORDER BY created_at DESC", id)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[asset])
	if err != nil {
		return err
	}
	reply(w, 200, map[string]any{"items": items})
	return nil
}

func (a *api) getAsset(w http.ResponseWriter, r *http.Request) error {
	rows, err := a.db.Query(r.Context(), "SELECT "+assetColumns+" FROM asset WHERE id = $1 AND status = 'ready'", r.PathValue("id"))
	if err != nil {
		return err
	}
	v, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[asset])
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound("model")
	} else if err != nil {
		return err
	}
	reply(w, 200, v)
	return nil
}

func (a *api) getModel(w http.ResponseWriter, r *http.Request) error {
	var uri, sha string
	err := a.db.QueryRow(r.Context(), "SELECT uri, sha256 FROM asset WHERE id = $1 AND status = 'ready'", r.PathValue("id")).Scan(&uri, &sha)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound("model")
	} else if err != nil {
		return err
	}
	f, err := a.assets.Open(uri)
	if err != nil {
		return fmt.Errorf("asset file: %w", err)
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", "model/gltf-binary")
	h.Set("ETag", `"`+sha+`"`)
	// Asset ids never change content, but a withdrawn model must stop being
	// served, so clients revalidate after an hour.
	h.Set("Cache-Control", "public, max-age=3600")
	http.ServeContent(w, r, "", time.Time{}, f)
	return nil
}

// DeleteAsset marks one generated model deleted and removes its file.
func DeleteAsset(ctx context.Context, db *pgxpool.Pool, root, id string) (int, error) {
	n, err := deleteAssets(ctx, db, root, "id = $1", id)
	if err == nil && n == 0 {
		err = fmt.Errorf("no ready asset %q", id)
	}
	return n, err
}

// WithdrawMedia hides an image, cancels its jobs and deletes its cutout and
// the models made from it.
func WithdrawMedia(ctx context.Context, db *pgxpool.Pool, root, arg string) (int, error) {
	id, err := strconv.ParseInt(arg, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("media id: %w", err)
	}
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE media SET withdrawn_at = coalesce(withdrawn_at, now()) WHERE id = $1", id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("no media %d", id)
		}
		_, err = tx.Exec(ctx, `UPDATE job SET status = 'cancelled', stage = 'cancelled', finished_at = now(),
			lease_owner = NULL, lease_until = NULL WHERE media_id = $1 AND status IN ('queued', 'running')`, id)
		return err
	})
	if err != nil {
		return 0, err
	}
	var uri string
	err = db.QueryRow(ctx, "DELETE FROM cutout WHERE media_id = $1 RETURNING uri", id).Scan(&uri)
	if err == nil {
		err = removeFiles(root, []string{uri})
	} else if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	if err != nil {
		return 0, err
	}
	return deleteAssets(ctx, db, root, "$1 = ANY (input_ids)", id)
}

func deleteAssets(ctx context.Context, db *pgxpool.Pool, root, where string, arg any) (int, error) {
	rows, err := db.Query(ctx, "UPDATE asset SET status = 'deleted' WHERE status = 'ready' AND "+where+" RETURNING uri", arg)
	if err != nil {
		return 0, err
	}
	uris, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	return len(uris), removeFiles(root, uris)
}

func removeFiles(root string, uris []string) error {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	for _, u := range uris {
		if err := dir.Remove(u); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Audit reports licence, provenance and file problems.
func Audit(ctx context.Context, db *pgxpool.Pool, root string) ([]string, error) {
	checks := []struct{ label, sql string }{
		{"catalogue", `SELECT 'has no species' WHERE NOT EXISTS (SELECT 1 FROM taxon WHERE rank = 'Species')`},
		{"source without licence, attribution or URL", `SELECT provider || ' ' || record_id FROM source
			WHERE license = '' OR attribution = '' OR url !~ '^https?://'`},
		{"image with a licence that is not allowed", `SELECT id || ' ' || license FROM media
			WHERE license !~ '^(CC0 1\.0|Public domain|CC BY(-SA)? \d\.\d)$'`},
		{"occurrence dataset with a licence that is not allowed", `SELECT record_id || ' ' || license FROM source
			WHERE provider IN ('OBIS', 'GBIF') AND license NOT IN ('CC0 1.0', 'CC BY 4.0')`},
		{"species without an accepted name record", `SELECT id FROM taxon t WHERE rank = 'Species'
			AND NOT EXISTS (SELECT 1 FROM taxon_name n WHERE n.taxon_id = t.id AND n.type = 'accepted' AND n.name = t.accepted_name)`},
		{"accepted name used by two species", `SELECT accepted_name FROM taxon WHERE rank = 'Species' GROUP BY 1 HAVING count(*) > 1`},
		{"model without source attribution", `SELECT id FROM asset WHERE status = 'ready'
			AND coalesce(jsonb_array_length(provenance->'sources'), 0) = 0`},
		{"model made from a withdrawn image", `SELECT a.id FROM asset a JOIN media m ON m.id = ANY (a.input_ids)
			WHERE a.status = 'ready' AND m.withdrawn_at IS NOT NULL`},
	}
	var out []string
	for _, c := range checks {
		rows, err := db.Query(ctx, c.sql)
		if err != nil {
			return nil, err
		}
		found, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		for _, f := range found {
			out = append(out, c.label+": "+f)
		}
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	rows, err := db.Query(ctx, "SELECT id, uri, bytes FROM asset WHERE status = 'ready'")
	if err != nil {
		return nil, err
	}
	type file struct {
		ID, URI string
		Bytes   int64
	}
	files, err := pgx.CollectRows(rows, pgx.RowToStructByPos[file])
	for _, f := range files {
		if st, err := dir.Stat(f.URI); err != nil || st.Size() != f.Bytes {
			out = append(out, "model file missing or wrong size: "+f.ID)
		}
	}
	return out, err
}
