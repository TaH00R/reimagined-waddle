package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Conservation categories in WoRMS are free text; match on the stable part.
var iucnFilters = map[string]string{
	"critically-endangered": "Critically Endangered%", "endangered": "Endangered%", "vulnerable": "Vulnerable%",
	"near-threatened": "%Near Threatened%", "least-concern": "%Least Concern%", "data-deficient": "Data Deficient%",
}

const latestIUCN = `(SELECT a.value FROM assertion a WHERE a.taxon_id = t.id AND a.predicate = 'iucn_category'
	ORDER BY a.qualifiers->>'year' DESC NULLS LAST, a.id LIMIT 1)`

// preferredName picks an English vernacular that the source lists first; the
// Wikipedia article title is preferred when it is also a recorded vernacular.
const preferredName = `(SELECT n.name FROM taxon_name n
	LEFT JOIN assertion d ON d.taxon_id = n.taxon_id AND d.predicate = 'description'
	LEFT JOIN source s ON s.id = d.source_id
	WHERE n.taxon_id = t.id AND n.type = 'vernacular' AND n.language = 'eng'
	ORDER BY lower(n.name) = lower(s.record_id) DESC NULLS LAST, length(n.name), n.name LIMIT 1)`

type photo struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	ThumbURL    string `json:"thumb_url"`
	PageURL     string `json:"page_url"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	License     string `json:"license"`
	Attribution string `json:"attribution"`
	// ok, or why the photo is likely to make a poor model; null if not screened.
	Suitability *string `json:"suitability"`
}

type speciesItem struct {
	ID           string  `json:"id"`
	AcceptedName string  `json:"accepted_name"`
	CommonName   *string `json:"common_name"`
	Group        string  `json:"group"`
	Marine       *bool   `json:"marine"`
	Brackish     *bool   `json:"brackish"`
	Freshwater   *bool   `json:"freshwater"`
	IUCN         *string `json:"iucn_category"`
	Photo        *photo  `json:"photo"`
	HasModel     bool    `json:"has_model"`
	MatchedName  *string `json:"matched_name"`
}

// photoOrder puts photos that suit reconstruction first and known poor ones last.
const photoOrder = `CASE WHEN m.suitability = 'ok' THEN 0 WHEN m.suitability IS NULL THEN 1 ELSE 2 END, m.position, m.id`

const itemColumns = `t.id, t.accepted_name, ` + preferredName + ` AS common_name, t.body_group AS "group",
	t.marine, t.brackish, t.freshwater, ` + latestIUCN + ` AS iucn,
	(SELECT jsonb_build_object('id', m.id, 'title', m.title, 'url', m.uri, 'thumb_url', m.thumb_uri, 'page_url', s.url,
		'width', m.width, 'height', m.height, 'license', m.license, 'attribution', m.attribution, 'suitability', m.suitability)
	 FROM media m JOIN source s ON s.id = m.source_id
	 WHERE m.taxon_id = t.id AND m.withdrawn_at IS NULL ORDER BY ` + photoOrder + ` LIMIT 1) AS photo,
	EXISTS (SELECT 1 FROM asset x WHERE x.taxon_id = t.id AND x.status = 'ready') AS has_model`

var likeEscape = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (a *api) listSpecies(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	offset, err := decodeCursor(q.Get("cursor"))
	if err != nil {
		return err
	}
	limit := 24
	if v := q.Get("limit"); v != "" {
		if limit, err = strconv.Atoi(v); err != nil || limit < 1 || limit > 100 {
			return badRequest("limit must be between 1 and 100.")
		}
	}
	text := strings.ToLower(strings.Join(strings.Fields(q.Get("q")), " "))
	if len(text) > 100 {
		return badRequest("q must be at most 100 bytes.")
	}
	args := pgx.NamedArgs{"q": text, "like": "%" + likeEscape.Replace(text) + "%", "prefix": likeEscape.Replace(text) + "%"}
	where := []string{"t.rank = 'Species'"}
	switch h := q.Get("habitat"); h {
	case "":
	case "marine", "brackish", "freshwater":
		where = append(where, "t."+h)
	default:
		return badRequest("habitat must be marine, brackish or freshwater.")
	}
	if g := q.Get("group"); g != "" {
		args["group"] = g
		where = append(where, "t.body_group = @group")
	}
	if c := q.Get("conservation"); c != "" {
		p, ok := iucnFilters[c]
		if !ok {
			return badRequest("conservation is not a known category.")
		}
		args["iucn"] = p
		where = append(where, latestIUCN+" ILIKE @iucn")
	}
	if v := q.Get("has_model"); v == "true" {
		where = append(where, "EXISTS (SELECT 1 FROM asset x WHERE x.taxon_id = t.id AND x.status = 'ready')")
	} else if v != "" {
		return badRequest("has_model can only be true.")
	}
	// A few stray records are not evidence of a habitat: some datasets give the
	// sea floor under a surface sighting. A species needs five sampled depths,
	// a fifth of them inside the band.
	for key, op := range map[string]string{"min_depth": ">=", "max_depth": "<="} {
		if v := q.Get(key); v != "" {
			m, err := strconv.ParseFloat(v, 64)
			if err != nil || m < 0 || m > 11000 {
				return badRequest(key + " must be metres between 0 and 11000.")
			}
			args[key] = m
			where = append(where, "o.depth_m "+op+" @"+key)
		}
	}
	var conds, depth []string
	for _, c := range where {
		if strings.HasPrefix(c, "o.") {
			depth = append(depth, c)
		} else {
			conds = append(conds, c)
		}
	}
	if depth != nil {
		conds = append(conds, "(SELECT count(*) FILTER (WHERE "+strings.Join(depth, " AND ")+") >= 0.2 * count(*) AND count(*) >= 5"+
			" FROM occurrence o WHERE o.taxon_id = t.id AND o.depth_m IS NOT NULL)")
	}
	with, join, matched, order := "", "", "NULL::text", "t.prominence DESC, t.id"
	if text != "" {
		// Names first, then the group and higher taxa ("Lamnidae", "sharks").
		with = `WITH RECURSIVE named AS (
			SELECT DISTINCT ON (n.taxon_id) n.taxon_id, n.name,
				CASE WHEN lower(n.name) = @q THEN 4 WHEN lower(n.name) LIKE @prefix THEN 3
				     WHEN lower(n.name) LIKE @like THEN 2 ELSE similarity(lower(n.name), @q) END AS score
			FROM taxon_name n WHERE lower(n.name) LIKE @like OR lower(n.name) % @q
			ORDER BY n.taxon_id, score DESC, n.type, n.language = 'eng' DESC, n.name),
		clade AS (
			SELECT id FROM taxon WHERE rank <> 'Species' AND lower(accepted_name) LIKE @prefix
			UNION SELECT c.id FROM taxon c JOIN clade p ON c.parent_id = p.id),
		hit AS (
			SELECT taxon_id, max(name) AS name, max(score) AS score FROM (
				SELECT taxon_id, name, score FROM named
				UNION ALL SELECT id, NULL, 1.5 FROM clade
				UNION ALL SELECT id, NULL, 1.4 FROM taxon WHERE lower(body_group) LIKE @like) u
			GROUP BY taxon_id) `
		join = " JOIN hit ON hit.taxon_id = t.id"
		matched, order = "hit.name", "hit.score DESC, "+order
	}
	from := " FROM taxon t" + join + " WHERE " + strings.Join(conds, " AND ")
	var total int
	if err := a.db.QueryRow(r.Context(), with+"SELECT count(*)"+from, args).Scan(&total); err != nil {
		return err
	}
	args["limit"], args["offset"] = limit, offset
	rows, err := a.db.Query(r.Context(), with+"SELECT "+itemColumns+", "+matched+" AS matched_name"+from+
		" ORDER BY "+order+" LIMIT @limit OFFSET @offset", args)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[speciesItem])
	if err != nil {
		return err
	}
	var next *string
	if offset+len(items) < total && len(items) > 0 {
		c := encodeCursor(offset + len(items))
		next = &c
	}
	reply(w, 200, map[string]any{"items": items, "total": total, "next_cursor": next})
	return nil
}

func (a *api) getFacets(w http.ResponseWriter, r *http.Request) error {
	var out json.RawMessage
	err := a.db.QueryRow(r.Context(), `SELECT jsonb_build_object(
		'species', (SELECT count(*) FROM taxon WHERE rank = 'Species'),
		'models', (SELECT count(DISTINCT taxon_id) FROM asset WHERE status = 'ready'),
		'groups', (SELECT coalesce(jsonb_agg(jsonb_build_object('name', body_group, 'count', n) ORDER BY n DESC, body_group), '[]')
			FROM (SELECT body_group, count(*) n FROM taxon WHERE rank = 'Species' GROUP BY 1) g))`).Scan(&out)
	if err != nil {
		return err
	}
	reply(w, 200, out)
	return nil
}

type sourceRef struct {
	Provider    string    `json:"provider"`
	RecordID    string    `json:"record_id"`
	URL         string    `json:"url"`
	License     string    `json:"license"`
	Attribution string    `json:"attribution"`
	RetrievedAt time.Time `json:"retrieved_at"`
}

const sourceJSON = `jsonb_build_object('provider', s.provider, 'record_id', s.record_id, 'url', s.url,
	'license', s.license, 'attribution', s.attribution, 'retrieved_at', s.retrieved_at)`

func (a *api) getSpecies(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	rows, err := a.db.Query(r.Context(), "SELECT "+itemColumns+", NULL::text AS matched_name FROM taxon t WHERE t.id = $1 AND t.rank = 'Species'", id)
	if err != nil {
		return err
	}
	item, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[speciesItem])
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound("species")
	} else if err != nil {
		return err
	}
	var detail struct {
		Authority   *string         `json:"authority"`
		Extinct     *bool           `json:"extinct"`
		ExternalIDs json.RawMessage `json:"external_ids"`
		Source      sourceRef       `json:"source"`
		Lineage     json.RawMessage `json:"lineage"`
		Names       json.RawMessage `json:"names"`
		Assertions  json.RawMessage `json:"assertions"`
		Photos      json.RawMessage `json:"photos"`
		Depth       json.RawMessage `json:"recorded_depth"`
	}
	err = a.db.QueryRow(r.Context(), `SELECT t.authority, t.extinct, t.external_ids, `+sourceJSON+`,
		(WITH RECURSIVE up AS (SELECT id, accepted_name, rank, parent_id, 0 AS d FROM taxon WHERE id = t.parent_id
			UNION ALL SELECT p.id, p.accepted_name, p.rank, p.parent_id, d + 1 FROM taxon p JOIN up ON p.id = up.parent_id)
		 SELECT coalesce(jsonb_agg(jsonb_build_object('id', id, 'name', accepted_name, 'rank', rank) ORDER BY d DESC), '[]') FROM up),
		(SELECT coalesce(jsonb_agg(jsonb_build_object('name', name, 'language', language, 'type', type) ORDER BY type, language, name), '[]')
		 FROM taxon_name WHERE taxon_id = t.id),
		(SELECT coalesce(jsonb_agg(jsonb_build_object('predicate', a.predicate, 'value', a.value, 'unit', a.unit,
			'qualifiers', a.qualifiers, 'uncertainty', a.uncertainty, 'source',
			(SELECT `+sourceJSON+` FROM source s WHERE s.id = a.source_id)) ORDER BY a.id), '[]')
		 FROM assertion a WHERE a.taxon_id = t.id),
		(SELECT coalesce(jsonb_agg(jsonb_build_object('id', m.id, 'title', m.title, 'url', m.uri, 'thumb_url', m.thumb_uri,
			'page_url', ms.url, 'width', m.width, 'height', m.height, 'license', m.license, 'attribution', m.attribution, 'suitability', m.suitability)
			ORDER BY `+photoOrder+`), '[]')
		 FROM media m JOIN source ms ON ms.id = m.source_id WHERE m.taxon_id = t.id AND m.withdrawn_at IS NULL),
		(SELECT jsonb_build_object('min', min(depth_m), 'max', max(depth_m), 'records', count(depth_m), 'unit', 'm')
		 FROM occurrence WHERE taxon_id = t.id HAVING count(depth_m) > 0)
		FROM taxon t JOIN source s ON s.id = t.source_id WHERE t.id = $1`, id).Scan(
		&detail.Authority, &detail.Extinct, &detail.ExternalIDs, &detail.Source, &detail.Lineage, &detail.Names,
		&detail.Assertions, &detail.Photos, &detail.Depth)
	if err != nil {
		return err
	}
	reply(w, 200, map[string]any{"species": item, "detail": detail})
	return nil
}

func (a *api) getOccurrences(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	var out json.RawMessage
	err := a.db.QueryRow(r.Context(), `SELECT jsonb_build_object(
		'coordinate_precision_degrees', 0.1,
		'note', 'A sample of documented records, not a range map. Empty areas may be unsampled.',
		'points', (SELECT coalesce(jsonb_agg(jsonb_build_object('lon', ST_X(location::geometry), 'lat', ST_Y(location::geometry),
			'depth_m', depth_m, 'date', event_date, 'source_id', source_id)), '[]') FROM occurrence WHERE taxon_id = t.id),
		'sources', (SELECT coalesce(jsonb_object_agg(s.id, `+sourceJSON+`), '{}') FROM source s
			WHERE s.id IN (SELECT source_id FROM occurrence WHERE taxon_id = t.id)))
		FROM taxon t WHERE id = $1 AND rank = 'Species'`, id).Scan(&out)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound("species")
	} else if err != nil {
		return err
	}
	reply(w, 200, out)
	return nil
}
