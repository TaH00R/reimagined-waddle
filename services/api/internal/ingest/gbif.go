package ingest

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"
)

const (
	gbifAPI      = "https://api.gbif.org/v1/"
	gbifBackbone = "d7dddbf4-2cf0-4f39-9b2a-bb099caae36c"
	gbifProvider = "GBIF Backbone Taxonomy"
	gbifLicense  = "CC BY 4.0"
	gbifPage     = 100 // larger pages stall while being sent
	gbifPages    = 60
)

type gbifTaxon struct {
	Key        int      `json:"key"`
	Name       string   `json:"canonicalName"`
	Authorship string   `json:"authorship"`
	Rank       string   `json:"rank"`
	Status     string   `json:"taxonomicStatus"`
	Extinct    *bool    `json:"extinct"`
	Habitats   []string `json:"habitats"`
	Kingdom    string   `json:"kingdom"`
	KingdomKey int      `json:"kingdomKey"`
	Phylum     string   `json:"phylum"`
	PhylumKey  int      `json:"phylumKey"`
	Class      string   `json:"class"`
	ClassKey   int      `json:"classKey"`
	Order      string   `json:"order"`
	OrderKey   int      `json:"orderKey"`
	Family     string   `json:"family"`
	FamilyKey  int      `json:"familyKey"`
	Genus      string   `json:"genus"`
	GenusKey   int      `json:"genusKey"`
	Vernacular []struct {
		Name string `json:"vernacularName"`
		Lang string `json:"language"`
	} `json:"vernacularNames"`
	retrieved time.Time
}

func (t gbifTaxon) record(key int, name, authority, rank string) aphiaRecord {
	page := "https://www.gbif.org/species/" + strconv.Itoa(key)
	return aphiaRecord{AphiaID: key, URL: page, Name: name, Authority: authority, Status: "accepted", Rank: rank,
		Citation:  "GBIF Secretariat (2023). GBIF Backbone Taxonomy. https://doi.org/10.48580/d477p. " + name + ", " + page,
		retrieved: t.retrieved, provider: gbifProvider}
}

// species converts a search result, adding its higher taxa to parents.
func (t gbifTaxon) species(group string, parents map[int]aphiaRecord) *species {
	s := &species{id: t.Key, group: group, rec: t.record(t.Key, t.Name, t.Authorship, "Species")}
	s.rec.Kingdom = t.Kingdom
	one := 1
	if slices.Contains(t.Habitats, "FRESHWATER") {
		s.rec.Freshwater = &one
	}
	if slices.Contains(t.Habitats, "MARINE") {
		s.rec.Marine = &one
	}
	if t.Extinct != nil && *t.Extinct {
		s.rec.Extinct = &one
	}
	for _, p := range []struct {
		key        int
		name, rank string
	}{{t.KingdomKey, t.Kingdom, "Kingdom"}, {t.PhylumKey, t.Phylum, "Phylum"}, {t.ClassKey, t.Class, "Class"},
		{t.OrderKey, t.Order, "Order"}, {t.FamilyKey, t.Family, "Family"}, {t.GenusKey, t.Genus, "Genus"}} {
		if p.key != 0 && p.name != "" {
			s.lineage = append(s.lineage, p.key)
			parents[p.key] = t.record(p.key, p.name, "", p.rank)
		}
	}
	for _, v := range t.Vernacular {
		s.common = append(s.common, vernacular{Name: v.Name, Lang: v.Lang})
	}
	return s
}

func (c *Client) gbifFreshwater(ctx context.Context, clade int) ([]gbifTaxon, error) {
	var out []gbifTaxon
	for page := range gbifPages {
		q := url.Values{"datasetKey": {gbifBackbone}, "rank": {"SPECIES"}, "status": {"ACCEPTED"}, "habitat": {"FRESHWATER"},
			"highertaxonKey": {strconv.Itoa(clade)}, "limit": {strconv.Itoa(gbifPage)}, "offset": {strconv.Itoa(page * gbifPage)}}
		var r struct {
			End     bool `json:"endOfRecords"`
			Results []gbifTaxon
		}
		at, err := c.GetJSON(ctx, gbifAPI+"species/search?"+q.Encode(), nil, &r)
		if err != nil {
			return nil, err
		}
		for _, t := range r.Results {
			if t.Status == "ACCEPTED" && t.Rank == "SPECIES" && t.Kingdom == "Animalia" && strings.Contains(t.Name, " ") {
				t.retrieved = at
				out = append(out, t)
			}
		}
		if r.End {
			break
		}
	}
	return out, nil
}

func (c *Client) gbifSynonyms(ctx context.Context, key int) ([]string, error) {
	var r struct{ Results []gbifTaxon }
	_, err := c.GetJSON(ctx, fmt.Sprintf("%sspecies/%d/synonyms?limit=300", gbifAPI, key), nil, &r)
	var names []string
	for _, t := range r.Results {
		if t.Rank == "SPECIES" {
			names = append(names, t.Name)
		}
	}
	return names, err
}

func (c *Client) gbifOccurrences(ctx context.Context, key int) ([]obisOccurrence, error) {
	var r struct {
		Results []struct {
			Key         int64    `json:"key"`
			Lon         *float64 `json:"decimalLongitude"`
			Lat         *float64 `json:"decimalLatitude"`
			Uncertainty *float64 `json:"coordinateUncertaintyInMeters"`
			Date        string   `json:"eventDate"`
			Dataset     string   `json:"datasetKey"`
			Basis       string   `json:"basisOfRecord"`
		}
	}
	_, err := c.GetJSON(ctx, fmt.Sprintf("%soccurrence/search?taxonKey=%d&hasCoordinate=true&hasGeospatialIssue=false"+
		"&occurrenceStatus=PRESENT&license=CC0_1_0&license=CC_BY_4_0&limit=300", gbifAPI, key), nil, &r)
	var out []obisOccurrence
	for _, o := range r.Results {
		// Zoo animals and fossils say nothing about where a species lives.
		if o.Basis == "FOSSIL_SPECIMEN" || o.Basis == "LIVING_SPECIMEN" {
			continue
		}
		out = append(out, obisOccurrence{ID: "gbif:" + strconv.FormatInt(o.Key, 10), Lon: o.Lon, Lat: o.Lat,
			Uncertainty: o.Uncertainty, Date: o.Date, Dataset: o.Dataset, Basis: o.Basis})
	}
	return out, err
}

func (c *Client) gbifDataset(ctx context.Context, id string) (obisDataset, error) {
	var r struct {
		Title, License string
		Citation       struct{ Text string }
	}
	at, err := c.GetJSON(ctx, gbifAPI+"dataset/"+url.PathEscape(id), nil, &r)
	d := obisDataset{ID: id, Title: r.Title, Citation: r.Citation.Text, retrieved: at, provider: "GBIF"}
	switch {
	case strings.Contains(r.License, "/licenses/by/4.0"):
		d.Rights = "CC BY 4.0"
	case strings.Contains(r.License, "/publicdomain/zero/"):
		d.Rights = "CC0 1.0"
	}
	return d, err
}

// runFresh adds freshwater species the marine import does not already hold
// under any accepted name or synonym.
func runFresh(ctx context.Context, c *Client, pool *pgxpool.Pool, groups []FreshGroup, rep *Report) error {
	rows, err := pool.Query(ctx, `SELECT DISTINCT lower(name) FROM taxon_name WHERE type IN ('accepted', 'synonym') AND taxon_id LIKE 'worms:%'`)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	held := map[string]bool{}
	for _, n := range names {
		held[n] = true
	}
	parents := map[int]aphiaRecord{}
	var list []*species
	for _, g := range groups {
		taxa, err := c.gbifFreshwater(ctx, g.Key)
		if err != nil {
			return err
		}
		byKey := map[int]gbifTaxon{}
		var ids []int
		for _, t := range taxa {
			if !held[strings.ToLower(t.Name)] {
				byKey[t.Key] = t
				ids = append(ids, t.Key)
			}
		}
		slices.Sort(ids)
		wiki, err := c.wikidata(ctx, "P846", ids)
		if err != nil {
			return err
		}
		ids = slices.DeleteFunc(ids, func(id int) bool { return wiki[id] == nil })
		slices.SortFunc(ids, func(a, b int) int {
			return cmp.Or(cmp.Compare(wiki[b].Sitelinks, wiki[a].Sitelinks), cmp.Compare(a, b))
		})
		ids = ids[:min(len(ids), g.Quota*3/2+3)]
		var photos []string
		for _, id := range ids {
			wiki[id].Images = wiki[id].Images[:min(len(wiki[id].Images), maxImages)]
			photos = append(photos, wiki[id].Images...)
		}
		files, err := c.commons(ctx, photos)
		if err != nil {
			return err
		}
		kept := 0
		for _, id := range ids {
			t := byKey[id]
			fs := usable(files, wiki[id].Images)
			if kept == g.Quota || len(fs) == 0 || held[strings.ToLower(t.Name)] {
				continue
			}
			syn, err := c.gbifSynonyms(ctx, id)
			if err != nil {
				return err
			}
			if slices.ContainsFunc(syn, func(n string) bool { return held[strings.ToLower(n)] }) {
				continue // the marine import has it under another name
			}
			s := t.species(g.Name, parents)
			s.wiki, s.files, s.synonyms = wiki[id], fs, syn
			held[strings.ToLower(t.Name)] = true
			list = append(list, s)
			kept++
		}
		slog.Info("freshwater clade", "group", g.Name, "key", g.Key, "candidates", len(taxa), "kept", kept)
	}
	datasets, err := gatherFresh(ctx, c, list)
	if err != nil {
		return err
	}
	for _, s := range list {
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			return store(ctx, &writer{tx: tx, sources: map[string]int64{}}, s, parents, datasets, rep)
		})
		if err != nil {
			return fmt.Errorf("store %s: %w", s.rec.Name, err)
		}
		rep.Species++
	}
	rep.Datasets += len(datasets)
	return pool.QueryRow(ctx, "SELECT count(*) FROM taxon WHERE rank <> 'Species'").Scan(&rep.HigherTaxa)
}

func gatherFresh(ctx context.Context, c *Client, list []*species) (map[string]obisDataset, error) {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	var titles []string
	for _, s := range list {
		g.Go(func() (err error) { s.occ, err = c.gbifOccurrences(gctx, s.id); return })
		if s.wiki.Article != "" {
			titles = append(titles, s.wiki.Article)
		}
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	arts, err := c.articles(ctx, titles)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, s := range list {
		if a, ok := arts[s.wiki.Article]; ok {
			s.text = &a
		}
		for _, o := range s.occ {
			ids = append(ids, o.Dataset)
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	found := make([]obisDataset, len(ids))
	g, gctx = errgroup.WithContext(ctx)
	g.SetLimit(4)
	for i, id := range ids {
		g.Go(func() (err error) { found[i], err = c.gbifDataset(gctx, id); return })
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	out := map[string]obisDataset{}
	for i, id := range ids {
		out[id] = found[i]
	}
	return out, nil
}
