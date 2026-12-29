package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// getOcean lists animals with a cutout, ordered by their median sampled depth.
func (a *api) getOcean(w http.ResponseWriter, r *http.Request) error {
	var out json.RawMessage
	err := a.db.QueryRow(r.Context(), `SELECT jsonb_build_object('animals', coalesce(jsonb_agg(x ORDER BY x.depth_m, x.id), '[]')) FROM (
		SELECT t.id, t.accepted_name, `+preferredName+` AS common_name, d.depth_m, d.records,
			(SELECT max(a.value::float8 * CASE a.unit WHEN 'mm' THEN 0.001 WHEN 'cm' THEN 0.01 ELSE 1 END)
			 FROM assertion a WHERE a.taxon_id = t.id AND a.predicate = 'body_size'
				AND a.qualifiers->>'dimension' = 'length' AND a.unit IN ('mm', 'cm', 'm')) AS length_m,
			'/v1/cutouts/' || c.media_id || '.webp' AS image, c.width, c.height, c.illustration,
			m.license, m.attribution, s.url AS page_url
		FROM cutout c JOIN media m ON m.id = c.media_id JOIN source s ON s.id = m.source_id JOIN taxon t ON t.id = m.taxon_id
		JOIN LATERAL (SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY depth_m) AS depth_m, count(*) AS records
			FROM occurrence WHERE taxon_id = t.id AND depth_m IS NOT NULL HAVING count(*) >= 5) d ON true
		WHERE m.withdrawn_at IS NULL) x`).Scan(&out)
	if err != nil {
		return err
	}
	reply(w, 200, out)
	return nil
}

func (a *api) getCutout(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("file")
	id, err := strconv.ParseInt(trimWebp(name), 10, 64)
	if err != nil {
		return notFound("image")
	}
	var uri string
	err = a.db.QueryRow(r.Context(), `SELECT c.uri FROM cutout c JOIN media m ON m.id = c.media_id
		WHERE c.media_id = $1 AND m.withdrawn_at IS NULL`, id).Scan(&uri)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound("image")
	} else if err != nil {
		return err
	}
	f, err := a.assets.Open(uri)
	if err != nil {
		return fmt.Errorf("cutout file: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("ETag", fmt.Sprintf(`"%d-%d"`, st.ModTime().UnixNano(), st.Size()))
	http.ServeContent(w, r, "", time.Time{}, f)
	return nil
}

func trimWebp(s string) string {
	if len(s) > 5 && s[len(s)-5:] == ".webp" {
		return s[:len(s)-5]
	}
	return ""
}
