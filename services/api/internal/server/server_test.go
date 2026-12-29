package server

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/time/rate"

	"github.com/TaH00R/reimagined-waddle/services/api/internal/db"
)

const token = "test-token"

type env struct {
	*testing.T
	db   *pgxpool.Pool
	root string
	srv  *httptest.Server
}

// setup creates a throwaway database with two species.
func setup(t *testing.T) *env {
	t.Helper()
	admin := os.Getenv("TEST_DATABASE_URL")
	if admin == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	a, err := pgxpool.New(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	name := "waddle_test_" + strings.ToLower(rand.Text()[:10])
	if _, err := a.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	cfg, _ := pgxpool.ParseConfig(admin)
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{T: t, db: pool, root: t.TempDir()}
	t.Cleanup(func() {
		if e.srv != nil {
			e.srv.Close()
		}
		pool.Close()
		a.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		a.Close()
	})
	for i := range 2 {
		if applied, err := db.Migrate(ctx, pool); err != nil || (len(applied) == 0) != (i == 1) {
			t.Fatalf("migrate run %d: %v %v", i, applied, err)
		}
	}
	e.exec(`INSERT INTO source (provider, record_id, url, retrieved_at, license, attribution) VALUES
		('WoRMS', '1', 'https://example.org/1', now(), 'CC BY 4.0', 'WoRMS'),
		('Wikimedia Commons', 'a.jpg', 'https://example.org/a', now(), 'CC BY-SA 4.0', 'Ann'),
		('OBIS', 'd1', 'https://example.org/d1', now(), 'CC0 1.0', 'Dataset')`)
	e.exec(`INSERT INTO taxon (id, accepted_name, rank, parent_id, status, body_group, marine, freshwater, prominence, source_id) VALUES
		('worms:10', 'Lamnidae', 'Family', NULL, 'accepted', NULL, true, NULL, 0, 1),
		('worms:1', 'Carcharodon carcharias', 'Species', 'worms:10', 'accepted', 'Sharks', true, false, 100, 1),
		('worms:2', 'Salmo trutta', 'Species', NULL, 'accepted', 'Bony fishes', NULL, true, 50, 1)`)
	e.exec(`INSERT INTO taxon_name (taxon_id, name, language, type, source_id) VALUES
		('worms:1', 'Carcharodon carcharias', '', 'accepted', 1), ('worms:1', 'great white shark', 'eng', 'vernacular', 1),
		('worms:1', 'Squalus carcharias', '', 'synonym', 1),
		('worms:2', 'Salmo trutta', '', 'accepted', 1), ('worms:2', 'brown trout', 'eng', 'vernacular', 1)`)
	e.exec(`INSERT INTO assertion (taxon_id, predicate, value, qualifiers, source_id) VALUES
		('worms:1', 'iucn_category', 'Vulnerable', '{"year":"2018"}', 1), ('worms:1', 'iucn_category', 'Endangered', '{"year":"1996"}', 1)`)
	e.exec(`INSERT INTO media (taxon_id, title, sha1, uri, thumb_uri, width, height, bytes, mime, license, attribution, source_id) VALUES
		('worms:1', 'a.jpg', 'aa', 'https://upload.wikimedia.org/a.jpg', 'https://thumb/a', 10, 10, 1, 'image/jpeg', 'CC BY-SA 4.0', 'Ann', 2),
		('worms:2', 'b.jpg', 'bb', 'https://upload.wikimedia.org/b.jpg', 'https://thumb/b', 10, 10, 1, 'image/jpeg', 'CC BY-SA 4.0', 'Ann', 2)`)
	e.exec(`INSERT INTO occurrence (taxon_id, record_id, location, depth_m, source_id) VALUES
		('worms:1', 'o1', ST_MakePoint(10, 20)::geography, 300, 3), ('worms:1', 'o3', ST_MakePoint(10, 20)::geography, 310, 3),
		('worms:1', 'o4', ST_MakePoint(10, 20)::geography, 320, 3), ('worms:1', 'o5', ST_MakePoint(10, 20)::geography, 330, 3),
		('worms:1', 'o6', ST_MakePoint(10, 20)::geography, 340, 3), ('worms:1', 'o7', ST_MakePoint(10, 20)::geography, 5000, 3), ('worms:1', 'o2', ST_MakePoint(11, 21)::geography, NULL, 3)`)
	h, err := New(pool, Config{AssetRoot: e.root, Token: token, PollEvery: 20 * time.Millisecond, CreateRate: rate.NewLimiter(rate.Inf, 1)})
	if err != nil {
		t.Fatal(err)
	}
	e.srv = httptest.NewServer(h)
	return e
}

func (e *env) exec(sql string, args ...any) {
	e.Helper()
	if _, err := e.db.Exec(context.Background(), sql, args...); err != nil {
		e.Fatal(err)
	}
}

func (e *env) worker() {
	e.exec("INSERT INTO worker (id, model_version, pipeline_version, device) VALUES ('w', 'm@1', '1', 'cpu')")
}

func (e *env) call(method, path, body string, headers ...string) (int, map[string]any) {
	e.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	b, _ := io.ReadAll(res.Body)
	if json.Unmarshal(b, &out) != nil {
		e.Fatalf("%s %s: %d not JSON: %.200s", method, path, res.StatusCode, b)
	}
	return res.StatusCode, out
}

func (e *env) create(taxon, media, idem string) (int, map[string]any) {
	e.Helper()
	return e.call("POST", "/v1/species/"+taxon+"/reconstructions", `{"media_ids":[`+media+`]}`, "Idempotency-Key", idem)
}

func (e *env) complete(jobID string) {
	e.Helper()
	if err := os.WriteFile(filepath.Join(e.root, "m.glb"), []byte("glTF"), 0o644); err != nil {
		e.Fatal(err)
	}
	e.exec(`INSERT INTO asset SELECT 'asset_1', taxon_id, 'ai_reconstruction', 'glb', ARRAY[media_id],
		'{"license":"CC BY-SA 4.0","sources":[{"record_id":"a.jpg","license":"CC BY-SA 4.0","attribution":"Ann"}]}',
		model_version, pipeline_version, cache_key, 'ready', 'm.glb', 'sha', 4, '{}' FROM job WHERE id = $1`, jobID)
	e.exec("UPDATE job SET status = 'succeeded', stage = 'complete', asset_id = 'asset_1', started_at = now(), finished_at = now() WHERE id = $1", jobID)
}

func errCode(v map[string]any) string {
	m, _ := v["error"].(map[string]any)
	s, _ := m["code"].(string)
	return s
}

func TestSearchAndFilters(t *testing.T) {
	e := setup(t)
	for query, want := range map[string]string{
		"":                             "worms:1,worms:2",
		"q=great+white":                "worms:1",
		"q=squalus+carcharias":         "worms:1", // synonym
		"q=carcharadon":                "worms:1", // misspelt
		"q=lamnidae":                   "worms:1", // higher taxon
		"q=sharks":                     "worms:1",
		"q=100%25":                     "",
		"q=zzzzzz":                     "",
		"habitat=freshwater":           "worms:2",
		"habitat=marine":               "worms:1", // unknown is not treated as marine
		"group=Sharks":                 "worms:1",
		"conservation=vulnerable":      "worms:1",
		"conservation=endangered":      "", // superseded assessment
		"min_depth=200":                "worms:1",
		"min_depth=1000":               "", // one stray record of six
		"min_depth=200&max_depth=1000": "worms:1",
		"has_model=true":               "",
	} {
		code, out := e.call("GET", "/v1/species?"+query, "")
		var ids []string
		items, _ := out["items"].([]any)
		for _, i := range items {
			ids = append(ids, i.(map[string]any)["id"].(string))
		}
		if got := strings.Join(ids, ","); code != 200 || got != want {
			t.Errorf("%q: %d %q, want %q", query, code, got, want)
		}
	}
	for _, q := range []string{"limit=0", "limit=x", "habitat=lava", "cursor=%21", "conservation=x", "min_depth=-1", "q=" + strings.Repeat("a", 101)} {
		if code, out := e.call("GET", "/v1/species?"+q, ""); code != 400 || errCode(out) != "invalid_request" {
			t.Errorf("%s: %d %v", q, code, out)
		}
	}
}

func TestPagination(t *testing.T) {
	e := setup(t)
	_, first := e.call("GET", "/v1/species?limit=1", "")
	if first["total"] != 2.0 || first["next_cursor"] == nil {
		t.Fatalf("%v", first)
	}
	_, second := e.call("GET", "/v1/species?limit=1&cursor="+first["next_cursor"].(string), "")
	if second["next_cursor"] != nil || second["items"].([]any)[0].(map[string]any)["id"] != "worms:2" {
		t.Fatalf("%v", second)
	}
}

func TestSuitablePhotosComeFirst(t *testing.T) {
	e := setup(t)
	e.exec(`INSERT INTO media (taxon_id, title, sha1, uri, thumb_uri, width, height, bytes, mime, license, attribution, position, source_id) VALUES
		('worms:1', 'c.jpg', 'cc', 'https://upload.wikimedia.org/c.jpg', 'https://thumb/c', 10, 10, 1, 'image/jpeg', 'CC BY-SA 4.0', 'Ann', 1, 2),
		('worms:1', 'd.jpg', 'dd', 'https://upload.wikimedia.org/d.jpg', 'https://thumb/d', 10, 10, 1, 'image/jpeg', 'CC BY-SA 4.0', 'Ann', 2, 2)`)
	e.exec(`UPDATE media SET suitability = CASE sha1 WHEN 'aa' THEN 'cropped' WHEN 'dd' THEN 'ok' END`)
	_, out := e.call("GET", "/v1/species/worms:1", "")
	var got []any
	for _, p := range out["detail"].(map[string]any)["photos"].([]any) {
		got = append(got, p.(map[string]any)["title"], p.(map[string]any)["suitability"])
	}
	if want := []any{"d.jpg", "ok", "c.jpg", nil, "a.jpg", "cropped"}; !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	if lead := out["species"].(map[string]any)["photo"].(map[string]any); lead["title"] != "d.jpg" {
		t.Errorf("lead photo %v", lead)
	}
}

func TestSpeciesDetail(t *testing.T) {
	e := setup(t)
	code, out := e.call("GET", "/v1/species/worms:1", "")
	d := out["detail"].(map[string]any)
	if code != 200 || len(d["assertions"].([]any)) != 2 || len(d["lineage"].([]any)) != 1 || len(d["photos"].([]any)) != 1 {
		t.Fatalf("%d %v", code, out)
	}
	if d["recorded_depth"].(map[string]any)["records"] != 6.0 {
		t.Errorf("depth %v", d["recorded_depth"])
	}
	_, trout := e.call("GET", "/v1/species/worms:2", "")
	if trout["species"].(map[string]any)["marine"] != nil || trout["detail"].(map[string]any)["recorded_depth"] != nil {
		t.Error("unknown values must stay null")
	}
	_, occ := e.call("GET", "/v1/species/worms:1/occurrences", "")
	if len(occ["points"].([]any)) != 7 || len(occ["sources"].(map[string]any)) != 1 {
		t.Errorf("%v", occ)
	}
	for _, p := range []string{"/v1/species/nope", "/v1/species/worms:10", "/v1/species/nope/occurrences", "/v1/species/nope/assets", "/v1/jobs/x", "/v1/assets/x", "/v1/assets/x/model.glb", "/nope"} {
		if code, out := e.call("GET", p, ""); code != 404 || errCode(out) != "not_found" {
			t.Errorf("%s: %d %v", p, code, out)
		}
	}
}

func TestCreateJobChecks(t *testing.T) {
	e := setup(t)
	if code, out := e.create("worms:1", "1", "key-00001"); code != 503 || errCode(out) != "no_worker" {
		t.Fatalf("%d %v", code, out)
	}
	e.worker()
	if code, _ := e.call("POST", "/v1/species/worms:1/reconstructions", `{}`, "Authorization", "Bearer wrong"); code != 401 {
		t.Errorf("wrong token: %d", code)
	}
	if code, _ := e.call("DELETE", "/v1/jobs/x", "", "Authorization", ""); code != 401 {
		t.Errorf("cancel without token: %d", code)
	}
	if code, _ := e.create("worms:1", "1", "short"); code != 400 {
		t.Errorf("short key: %d", code)
	}
	if code, _ := e.create("worms:1", "1,2", "key-00001"); code != 400 {
		t.Errorf("two images: %d", code)
	}
	if code, out := e.create("worms:1", "2", "key-00001"); code != 422 || errCode(out) != "media_not_available" {
		t.Errorf("another species' image: %d %v", code, out)
	}
	if code, _ := e.call("POST", "/v1/species/worms:1/reconstructions", `{"media_ids":[1],"url":"http://x"}`, "Idempotency-Key", "key-00001"); code != 400 {
		t.Errorf("unknown field: %d", code)
	}
}

func TestJobLifecycleCacheAndDeletion(t *testing.T) {
	e := setup(t)
	e.worker()
	code, j := e.create("worms:1", "1", "key-00001")
	if code != 202 || j["status"] != "queued" {
		t.Fatalf("%d %v", code, j)
	}
	id := j["id"].(string)
	for _, k := range []string{"key-00001", "key-00002"} { // replay, then join the active job
		if code, again := e.create("worms:1", "1", k); code != 200 || again["id"] != id {
			t.Fatalf("%s: %d %v", k, code, again)
		}
	}
	if code, out := e.create("worms:2", "2", "key-00001"); code != 409 || errCode(out) != "idempotency_conflict" {
		t.Fatalf("%d %v", code, out)
	}
	e.complete(id)
	if code, hit := e.create("worms:1", "1", "key-00003"); code != 200 || hit["asset_id"] != "asset_1" {
		t.Fatalf("cache: %d %v", code, hit)
	}
	if code, _ := e.call("DELETE", "/v1/jobs/"+id, ""); code != 409 {
		t.Errorf("cancel finished job: %d", code)
	}
	res, err := http.Get(e.srv.URL + "/v1/assets/asset_1/model.glb")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(b) != "glTF" || res.Header.Get("Content-Type") != "model/gltf-binary" || res.Header.Get("ETag") == "" {
		t.Fatalf("%q %v", b, res.Header)
	}
	if p, err := Audit(context.Background(), e.db, e.root); err != nil || len(p) != 0 {
		t.Fatalf("audit: %v %v", p, err)
	}
	// A new model version must not reuse the old result.
	e.exec("UPDATE worker SET model_version = 'm@2'")
	if code, _ := e.create("worms:1", "1", "key-00004"); code != 202 {
		t.Errorf("new model version: %d", code)
	}

	if err := os.WriteFile(filepath.Join(e.root, "c.webp"), []byte("RIFF"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.exec("INSERT INTO cutout VALUES (1, 'c.webp', 10, 5)")
	_, sea := e.call("GET", "/v1/ocean", "")
	if l := sea["animals"].([]any); len(l) != 1 || l[0].(map[string]any)["depth_m"] != 325.0 {
		t.Fatalf("ocean: %v", sea)
	}
	if res, err := http.Get(e.srv.URL + "/v1/cutouts/1.webp"); err != nil || res.StatusCode != 200 {
		t.Fatalf("cutout: %v %v", res, err)
	}

	n, err := WithdrawMedia(context.Background(), e.db, e.root, "1")
	if err != nil || n != 1 {
		t.Fatalf("withdraw: %d %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(e.root, "m.glb")); !os.IsNotExist(err) {
		t.Error("model file still on disk")
	}
	if _, err := os.Stat(filepath.Join(e.root, "c.webp")); !os.IsNotExist(err) {
		t.Error("cutout still on disk")
	}
	if code, _ := e.call("GET", "/v1/cutouts/1.webp", ""); code != 404 {
		t.Errorf("withdrawn cutout: %d", code)
	}
	if code, _ := e.call("GET", "/v1/assets/asset_1", ""); code != 404 {
		t.Errorf("deleted asset: %d", code)
	}
	if code, _ := e.create("worms:1", "1", "key-00005"); code != 422 {
		t.Errorf("withdrawn image: %d", code)
	}
	_, q := e.call("GET", "/v1/queue", "")
	if q["queued"] != 0.0 || q["workers_online"] != 1.0 {
		t.Errorf("withdrawal must cancel queued jobs: %v", q)
	}
}

func TestConcurrentRequestsShareOneJob(t *testing.T) {
	e := setup(t)
	e.worker()
	var wg sync.WaitGroup
	ids := make([]any, 12)
	for i := range ids {
		wg.Go(func() {
			_, j := e.create("worms:1", "1", "parallel-"+rand.Text())
			ids[i] = j["id"]
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id == nil || id != ids[0] {
			t.Fatalf("got different jobs: %v", ids)
		}
	}
}

func TestEventStreamReportsChangesAndEnds(t *testing.T) {
	e := setup(t)
	e.worker()
	_, j := e.create("worms:1", "1", "key-00001")
	id := j["id"].(string)
	res, err := http.Get(e.srv.URL + "/v1/jobs/" + id + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var stages []string
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var ev job
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			t.Fatal(err)
		}
		stages = append(stages, ev.Stage)
		switch ev.Stage {
		case "queued":
			e.exec("UPDATE job SET status = 'running', stage = 'segmenting' WHERE id = $1", id)
		case "segmenting":
			if code, _ := e.call("DELETE", "/v1/jobs/"+id, ""); code != 200 {
				t.Fatal(code)
			}
		}
	}
	if got := strings.Join(stages, ","); got != "queued,segmenting,cancelled" {
		t.Fatal(got)
	}
}
