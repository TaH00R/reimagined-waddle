// Package ingest imports species records with provenance from open sources.
package ingest

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"
)

const (
	wormsLicense     = "CC BY 4.0"
	wikipediaLicense = "CC BY-SA 4.0"
	maxImages        = 4
	thumbWidth       = 960
	maxOccurrences   = 120
)

type species struct {
	id       int
	group    string
	lineage  []int
	rec      aphiaRecord
	wiki     *wikiItem
	files    []commonsFile
	synonyms []string
	common   []vernacular
	attrs    []attribute
	attrsAt  time.Time
	occ      []obisOccurrence
	text     *article
}

// Report summarises an import.
type Report struct {
	Species, HigherTaxa, Images, Occurrences, Datasets, DatasetsRefused, ImagesRefused int
}

// Run imports the marine sample from WoRMS and OBIS, then the freshwater one
// from GBIF.
func Run(ctx context.Context, c *Client, pool *pgxpool.Pool, groups []Group, fresh []FreshGroup) (Report, error) {
	rep, err := runMarine(ctx, c, pool, groups)
	if err != nil {
		return rep, err
	}
	return rep, runFresh(ctx, c, pool, fresh, &rep)
}

// runMarine selects species for the groups, gathers their records and stores them.
// It is safe to repeat: rows are replaced per species in one transaction.
func runMarine(ctx context.Context, c *Client, pool *pgxpool.Pool, groups []Group) (Report, error) {
	var rep Report
	list, refused, err := choose(ctx, c, groups)
	if err != nil {
		return rep, err
	}
	rep.ImagesRefused = refused
	slog.Info("species selected", "count", len(list))
	datasets, err := gather(ctx, c, list)
	if err != nil {
		return rep, err
	}
	var higher []int
	for _, s := range list {
		higher = append(higher, s.lineage...)
	}
	slices.Sort(higher)
	parents, err := c.aphiaRecords(ctx, slices.Compact(higher))
	if err != nil {
		return rep, err
	}
	for _, d := range datasets {
		rep.Datasets++
		if _, ok := DatasetLicense(d.Rights); !ok {
			rep.DatasetsRefused++
		}
	}
	for _, s := range list {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			return store(ctx, &writer{tx: tx, sources: map[string]int64{}}, s, parents, datasets, &rep)
		})
		if err != nil {
			return rep, fmt.Errorf("store %s: %w", s.rec.Name, err)
		}
		rep.Species++
	}
	err = pool.QueryRow(ctx, "SELECT count(*) FROM taxon WHERE rank <> 'Species'").Scan(&rep.HigherTaxa)
	return rep, err
}

// choose ranks each clade's species by Wikipedia coverage and keeps those that
// are accepted aquatic animals with at least one freely licensed photograph.
func choose(ctx context.Context, c *Client, groups []Group) ([]*species, int, error) {
	seen := map[int]bool{}
	var list []*species
	refused := 0
	for _, g := range groups {
		for _, clade := range g.Clades {
			taxa, err := c.checklist(ctx, clade)
			if err != nil {
				return nil, 0, err
			}
			if len(taxa) == 0 {
				return nil, 0, fmt.Errorf("clade %s has no species: check its name", clade.Name)
			}
			ids := make([]int, len(taxa))
			line := map[int][]int{}
			for i, t := range taxa {
				ids[i] = t.ID
				line[t.ID] = t.lineage()
			}
			wiki, err := c.wikidata(ctx, "P850", ids)
			if err != nil {
				return nil, 0, err
			}
			ids = slices.DeleteFunc(ids, func(id int) bool { return wiki[id] == nil || seen[id] })
			slices.SortFunc(ids, func(a, b int) int {
				return cmp.Or(cmp.Compare(wiki[b].Sitelinks, wiki[a].Sitelinks), cmp.Compare(a, b))
			})
			ids = ids[:min(len(ids), clade.Quota*3/2+5)] // spare candidates for refusals
			recs, err := c.aphiaRecords(ctx, ids)
			if err != nil {
				return nil, 0, err
			}
			var names []string
			for _, id := range ids {
				wiki[id].Images = wiki[id].Images[:min(len(wiki[id].Images), maxImages)]
				names = append(names, wiki[id].Images...)
			}
			files, err := c.commons(ctx, names)
			if err != nil {
				return nil, 0, err
			}
			kept := 0
			for _, id := range ids {
				if kept == clade.Quota {
					break
				}
				r, ok := recs[id]
				if !ok || r.Status != "accepted" || r.Rank != "Species" || r.Kingdom != "Animalia" || !aquatic(r) {
					continue
				}
				s := &species{id: id, group: g.Name, lineage: line[id], rec: r, wiki: wiki[id]}
				for _, n := range wiki[id].Images {
					if f, found := files[n]; found && !f.OK {
						refused++
					}
				}
				s.files = usable(files, wiki[id].Images)
				if len(s.files) == 0 {
					continue
				}
				seen[id] = true
				kept++
				list = append(list, s)
			}
			slog.Info("clade", "name", clade.Name, "candidates", len(taxa), "kept", kept)
		}
	}
	return list, refused, nil
}

// usable returns the photographs that may be used, those wider than the
// thumbnail first because they make better model inputs.
func usable(files map[string]commonsFile, names []string) []commonsFile {
	var out []commonsFile
	for _, n := range names {
		if f, ok := files[n]; ok && f.OK && photoType(f.Mime) {
			out = append(out, f)
		}
	}
	slices.SortStableFunc(out, func(a, b commonsFile) int {
		return cmp.Compare(min(b.Width, thumbWidth+1), min(a.Width, thumbWidth+1))
	})
	return out
}

func photoType(m string) bool { return m == "image/jpeg" || m == "image/png" || m == "image/webp" }

func yes(p *int) bool { return p != nil && *p == 1 }

func aquatic(r aphiaRecord) bool { return yes(r.Marine) || yes(r.Brackish) || yes(r.Freshwater) }

// gather fetches per-species detail from independent hosts at the same time.
func gather(ctx context.Context, c *Client, list []*species) (map[string]obisDataset, error) {
	g, ctx := errgroup.WithContext(ctx)
	datasets := map[string]obisDataset{}
	// A few requests in flight absorbs latency; the limiter still sets the rate.
	each := func(name string, f func(context.Context, *species) error) {
		g.Go(func() error {
			h, hctx := errgroup.WithContext(ctx)
			h.SetLimit(3)
			for _, s := range list {
				h.Go(func() error { return f(hctx, s) })
			}
			err := h.Wait()
			slog.Info("gathered", "part", name, "err", err)
			return err
		})
	}
	each("synonyms", func(ctx context.Context, s *species) (err error) { s.synonyms, err = c.synonyms(ctx, s.id); return })
	each("vernaculars", func(ctx context.Context, s *species) (err error) { s.common, err = c.vernaculars(ctx, s.id); return })
	each("attributes", func(ctx context.Context, s *species) (err error) {
		s.attrs, s.attrsAt, err = c.attributes(ctx, s.id)
		return
	})
	g.Go(func() error {
		h, hctx := errgroup.WithContext(ctx)
		h.SetLimit(4)
		for _, s := range list {
			h.Go(func() (err error) { s.occ, err = c.occurrences(hctx, s.id); return })
		}
		if err := h.Wait(); err != nil {
			return err
		}
		var ids []string
		for _, s := range list {
			for _, o := range s.occ {
				ids = append(ids, o.Dataset)
			}
		}
		slices.Sort(ids)
		ids = slices.Compact(ids)
		found := make([]obisDataset, len(ids))
		h, hctx = errgroup.WithContext(ctx)
		h.SetLimit(4)
		for i, id := range ids {
			h.Go(func() (err error) { found[i], err = c.dataset(hctx, id); return })
		}
		err := h.Wait()
		for i, id := range ids {
			datasets[id] = found[i]
		}
		slog.Info("gathered", "part", "occurrences", "datasets", len(ids), "err", err)
		return err
	})
	g.Go(func() error {
		var titles []string
		for _, s := range list {
			if s.wiki.Article != "" {
				titles = append(titles, s.wiki.Article)
			}
		}
		arts, err := c.articles(ctx, titles)
		for _, s := range list {
			if a, ok := arts[s.wiki.Article]; ok {
				s.text = &a
			}
		}
		return err
	})
	return datasets, g.Wait()
}

type writer struct {
	tx      pgx.Tx
	sources map[string]int64
}

func (w *writer) source(ctx context.Context, provider, record, url string, at time.Time, license, attribution string) (int64, error) {
	key := provider + "\x00" + record
	if id, ok := w.sources[key]; ok {
		return id, nil
	}
	var id int64
	err := w.tx.QueryRow(ctx, `INSERT INTO source (provider, record_id, url, retrieved_at, license, attribution)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (provider, record_id) DO UPDATE SET url = EXCLUDED.url, retrieved_at = EXCLUDED.retrieved_at,
			license = EXCLUDED.license, attribution = EXCLUDED.attribution
		RETURNING id`, provider, record, url, at, license, attribution).Scan(&id)
	w.sources[key] = id
	return id, err
}

func (w *writer) taxonSource(ctx context.Context, r aphiaRecord) (int64, error) {
	if r.provider != "" {
		return w.source(ctx, r.provider, strconv.Itoa(r.AphiaID), r.URL, r.retrieved, gbifLicense, r.Citation)
	}
	return w.source(ctx, "WoRMS", strconv.Itoa(r.AphiaID), r.URL, r.retrieved, wormsLicense, r.Citation)
}

func boolOf(p *int) *bool {
	if p == nil {
		return nil
	}
	b := *p == 1
	return &b
}

func store(ctx context.Context, w *writer, s *species, parents map[int]aphiaRecord, datasets map[string]obisDataset, rep *Report) error {
	var parent *string
	upsert := func(r aphiaRecord, group *string, ext map[string]string, prominence int) (int64, error) {
		src, err := w.taxonSource(ctx, r)
		if err != nil {
			return 0, err
		}
		if r.provider == "" {
			ext["worms"] = strconv.Itoa(r.AphiaID)
		} else {
			ext["gbif"] = strconv.Itoa(r.AphiaID)
		}
		_, err = w.tx.Exec(ctx, `INSERT INTO taxon (id, accepted_name, authority, rank, parent_id, status, body_group,
				marine, brackish, freshwater, extinct, external_ids, prominence, source_id)
			VALUES ($1,$2,NULLIF($3,''),$4,$5,'accepted',$6,$7,$8,$9,$10,$11,$12,$13)
			ON CONFLICT (id) DO UPDATE SET accepted_name = EXCLUDED.accepted_name, authority = EXCLUDED.authority,
				rank = EXCLUDED.rank, parent_id = EXCLUDED.parent_id, body_group = EXCLUDED.body_group,
				marine = EXCLUDED.marine, brackish = EXCLUDED.brackish, freshwater = EXCLUDED.freshwater,
				extinct = EXCLUDED.extinct, external_ids = EXCLUDED.external_ids, prominence = EXCLUDED.prominence,
				source_id = EXCLUDED.source_id`,
			r.taxonID(r.AphiaID), r.Name, r.Authority, r.Rank, parent, group,
			boolOf(r.Marine), boolOf(r.Brackish), boolOf(r.Freshwater), boolOf(r.Extinct), ext, prominence, src)
		return src, err
	}
	for _, id := range s.lineage {
		r, ok := parents[id]
		if !ok || r.Status != "accepted" {
			continue
		}
		if _, err := upsert(r, nil, map[string]string{}, 0); err != nil {
			return err
		}
		p := s.rec.taxonID(id)
		parent = &p
	}
	ext := map[string]string{"wikidata": s.wiki.QID}
	if s.wiki.GBIF != "" {
		ext["gbif"] = s.wiki.GBIF
	}
	wormsSrc, err := upsert(s.rec, &s.group, ext, s.wiki.Sitelinks)
	if err != nil {
		return err
	}
	id := s.rec.taxonID(s.id)
	// Media rows are kept because jobs and assets refer to them.
	for _, t := range []string{"taxon_name", "assertion", "occurrence"} {
		if _, err := w.tx.Exec(ctx, "DELETE FROM "+t+" WHERE taxon_id = $1", id); err != nil {
			return err
		}
	}

	name := func(n, lang, typ string) error {
		if n = strings.TrimSpace(n); n == "" {
			return nil
		}
		_, err := w.tx.Exec(ctx, `INSERT INTO taxon_name (taxon_id, name, language, type, source_id)
			VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, id, n, lang, typ, wormsSrc)
		return err
	}
	if err := name(s.rec.Name, "", "accepted"); err != nil {
		return err
	}
	for _, n := range s.synonyms {
		if err := name(n, "", "synonym"); err != nil {
			return err
		}
	}
	for _, v := range s.common {
		if err := name(v.Name, v.Lang, "vernacular"); err != nil {
			return err
		}
	}

	assert := func(pred, val, unit string, qual map[string]string, uncertainty string, src int64) error {
		_, err := w.tx.Exec(ctx, `INSERT INTO assertion (taxon_id, predicate, value, unit, qualifiers, uncertainty, source_id)
			VALUES ($1,$2,$3,NULLIF($4,''),$5,NULLIF($6,''),$7)`, id, pred, val, unit, qual, uncertainty, src)
		return err
	}
	for _, a := range attributeClaims(s.attrs, s.id) {
		if err := assert(a.predicate, a.value, a.unit, a.qualifiers, "", wormsSrc); err != nil {
			return err
		}
	}
	if s.text != nil {
		page := "https://en.wikipedia.org/w/index.php?oldid=" + strconv.FormatInt(s.text.Revision, 10)
		src, err := w.source(ctx, "Wikipedia", s.text.Title, page, s.text.retrieved, wikipediaLicense,
			fmt.Sprintf("Wikipedia contributors, \"%s\", revision %d", s.text.Title, s.text.Revision))
		if err != nil {
			return err
		}
		if err := assert("description", s.text.Text, "", map[string]string{}, "", src); err != nil {
			return err
		}
	}

	for i, f := range s.files {
		src, err := w.source(ctx, "Wikimedia Commons", f.Title, f.Page, f.retrieved, f.License, f.Attribution)
		if err != nil {
			return err
		}
		if _, err := w.tx.Exec(ctx, `INSERT INTO media (taxon_id, title, sha1, uri, thumb_uri, width, height, bytes, mime,
				license, attribution, position, source_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
			ON CONFLICT (taxon_id, sha1) DO UPDATE SET title = EXCLUDED.title, uri = EXCLUDED.uri,
				thumb_uri = EXCLUDED.thumb_uri, license = EXCLUDED.license, attribution = EXCLUDED.attribution,
				position = EXCLUDED.position, source_id = EXCLUDED.source_id,
				-- a different rendition has different bytes, so it is pinned and screened again
				sha256 = CASE WHEN media.thumb_uri = EXCLUDED.thumb_uri THEN media.sha256 END,
				screening = CASE WHEN media.thumb_uri = EXCLUDED.thumb_uri THEN media.screening END,
				suitability = CASE WHEN media.thumb_uri = EXCLUDED.thumb_uri THEN media.suitability END`,
			id, f.Title, f.SHA1, f.URL, f.Thumb, f.Width, f.Height, f.Bytes, f.Mime, f.License, f.Attribution, i, src); err != nil {
			return err
		}
		rep.Images++
	}

	kept := 0
	for _, o := range s.occ {
		d, ok := datasets[o.Dataset]
		lic, allowed := DatasetLicense(d.Rights)
		if !ok || !allowed || kept == maxOccurrences || o.Lat == nil || o.Lon == nil ||
			math.Abs(*o.Lat) > 90 || math.Abs(*o.Lon) > 180 || o.Basis == "FossilSpecimen" {
			continue
		}
		page := "https://obis.org/dataset/" + d.ID
		if d.provider != "" {
			page = "https://www.gbif.org/dataset/" + d.ID
		}
		src, err := w.source(ctx, cmp.Or(d.provider, "OBIS"), d.ID, page, d.retrieved, lic, cmp.Or(d.Citation, d.Title))
		if err != nil {
			return err
		}
		// Published to 0.1 degree so that no exact site can be recovered.
		lat, lon := math.Round(*o.Lat*10)/10, math.Round(*o.Lon*10)/10
		depth := o.Depth
		if depth != nil && (*depth < 0 || *depth > 11000) {
			depth = nil
		}
		if _, err := w.tx.Exec(ctx, `INSERT INTO occurrence (taxon_id, record_id, location, coordinate_uncertainty_m,
				depth_m, event_date, source_id)
			VALUES ($1,$2,ST_SetSRID(ST_MakePoint($3,$4),4326)::geography,$5,$6,NULLIF($7,''),$8) ON CONFLICT DO NOTHING`,
			id, o.ID, lon, lat, o.Uncertainty, depth, o.Date, src); err != nil {
			return err
		}
		kept++
	}
	rep.Occurrences += kept
	return nil
}

type claim struct {
	predicate, value, unit string
	qualifiers             map[string]string
}

// attributeClaims keeps the WoRMS traits the atlas shows. Traits inherited
// from a higher taxon are skipped: they are not statements about the species.
func attributeClaims(attrs []attribute, aphia int) []claim {
	var out []claim
	put := func(a attribute, pred, unit string, q map[string]string) {
		for k, v := range q {
			if v == "" {
				delete(q, k)
			}
		}
		if a.Reference != "" {
			q["reference"] = a.Reference
		}
		if a.Quality != "" {
			q["quality"] = a.Quality
		}
		out = append(out, claim{pred, a.Value, unit, q})
	}
	for _, a := range attrs {
		if a.Inherited != aphia || a.Value == "" {
			continue
		}
		switch a.Type {
		case "Body size":
			unit := a.find("Unit")
			if _, err := strconv.ParseFloat(a.Value, 64); err != nil || unit == "" {
				continue
			}
			put(a, "body_size", unit, map[string]string{"type": a.find("Type"), "dimension": a.find("Dimension"),
				"sex": a.find("Sex"), "stage": a.find("Stage")})
		case "Species importance to society":
			if a.Value == "IUCN Red List" {
				if cat := a.find("IUCN Red List Category"); cat != "" {
					year := a.find("Year Assessed")
					a.Value = cat
					put(a, "iucn_category", "", map[string]string{"year": year})
				}
			}
		case "Functional group":
			put(a, "functional_group", "", map[string]string{"stage": a.find("Stage")})
		case "Feeding type", "Feeding method", "Trophic level", "Diet":
			put(a, "feeding", "", map[string]string{"trait": a.Type, "stage": a.find("Stage")})
		}
	}
	return out
}

// String renders the report as JSON.
func (r Report) String() string { b, _ := json.Marshal(r); return string(b) }
