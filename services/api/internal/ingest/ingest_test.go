package ingest

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func TestMediaLicense(t *testing.T) {
	for in, want := range map[string]string{
		"CC BY 4.0": "CC BY 4.0", "CC BY-SA 3.0": "CC BY-SA 3.0", "CC BY-SA 2.5 dk": "CC BY-SA 2.5",
		"CC0": "CC0 1.0", "Public domain": "Public domain",
		"CC BY-NC 4.0": "", "CC BY-NC-SA 2.0": "", "CC BY-ND 2.0": "", "GFDL": "", "": "", "Copyrighted free use?": "",
	} {
		got, ok := MediaLicense(in)
		if got != want || ok != (want != "") {
			t.Errorf("MediaLicense(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestDatasetLicense(t *testing.T) {
	for in, want := range map[string]string{
		"This work is licensed under a  Creative Commons Attribution (CC-BY) 4.0 License":                   "CC BY 4.0",
		"To the extent possible under law, the publisher has waived all rights ... Public Domain (CC0 1.0)": "CC0 1.0",
		"This work is licensed under a Creative Commons Attribution Non Commercial (CC-BY-NC) 4.0 License":  "",
		"CC BY-SA 4.0": "", "Please contact the owner": "", "": "",
	} {
		if got, ok := DatasetLicense(in); got != want || ok != (want != "") {
			t.Errorf("DatasetLicense(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testClient(dir string, f transport) *Client {
	return &Client{HTTP: &http.Client{Transport: f}, CacheDir: dir, Backoff: time.Millisecond,
		limits: map[string]*rate.Limiter{"api.obis.org": rate.NewLimiter(rate.Inf, 1)}}
}

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestClientRetriesThenResumesFromCache(t *testing.T) {
	calls := 0
	c := testClient(t.TempDir(), func(*http.Request) (*http.Response, error) {
		calls++
		switch calls {
		case 1:
			return nil, errors.New("connection reset")
		case 2:
			return response(503, "busy"), nil
		case 3:
			return response(200, "<html>throttled</html>"), nil
		}
		return response(200, `{"n":7}`), nil
	})
	for range 2 {
		var out struct{ N int }
		if _, err := c.GetJSON(context.Background(), "https://api.obis.org/x", nil, &out); err != nil || out.N != 7 {
			t.Fatalf("got %+v, %v", out, err)
		}
	}
	if calls != 4 {
		t.Fatalf("made %d requests, want 4: the second read must come from the cache", calls)
	}
}

func TestClientDoesNotRetryOrCacheClientErrors(t *testing.T) {
	calls := 0
	c := testClient(t.TempDir(), func(*http.Request) (*http.Response, error) { calls++; return response(404, "{}"), nil })
	for range 2 {
		if _, err := c.GetJSON(context.Background(), "https://api.obis.org/x", nil, nil); err == nil {
			t.Fatal("want an error")
		}
	}
	if calls != 2 {
		t.Fatalf("made %d requests, want 2", calls)
	}
}

func TestClientRefusesUnknownHosts(t *testing.T) {
	c := testClient(t.TempDir(), func(*http.Request) (*http.Response, error) { t.Fatal("must not request"); return nil, nil })
	if _, err := c.GetJSON(context.Background(), "https://example.org/x", nil, nil); err == nil {
		t.Fatal("want an error")
	}
}

func TestAttributeClaims(t *testing.T) {
	unit := []attribute{{Type: "Unit", Value: "cm", Children: []attribute{{Type: "Type", Value: "maximum"}, {Type: "Sex", Value: "male"}}}}
	got := attributeClaims([]attribute{
		{Type: "Body size", Value: "541", Inherited: 1, Reference: "Randall 1987", Children: unit},
		{Type: "Body size", Value: "594", Inherited: 1, Children: unit}, // disagreement is kept
		{Type: "Body size", Value: "9", Inherited: 2, Children: unit},   // from a parent taxon
		{Type: "Body size", Value: "9", Inherited: 1},                   // no unit
		{Type: "Species importance to society", Value: "CITES", Inherited: 1},
		{Type: "Species importance to society", Value: "IUCN Red List", Inherited: 1, Children: []attribute{
			{Type: "IUCN Red List Category", Value: "Vulnerable", Children: []attribute{{Type: "Year Assessed", Value: "2018"}}}}},
	}, 1)
	if len(got) != 3 {
		t.Fatalf("got %d claims: %+v", len(got), got)
	}
	if got[0].value != "541" || got[0].unit != "cm" || got[0].qualifiers["sex"] != "male" || got[0].qualifiers["reference"] != "Randall 1987" {
		t.Errorf("body size: %+v", got[0])
	}
	if got[2].predicate != "iucn_category" || got[2].value != "Vulnerable" || got[2].qualifiers["year"] != "2018" {
		t.Errorf("iucn: %+v", got[2])
	}
}

func TestGBIFSpeciesKeepsUnknownHabitatsUnknown(t *testing.T) {
	parents := map[int]aphiaRecord{}
	s := gbifTaxon{Key: 7, Name: "Ambystoma mexicanum", Habitats: []string{"FRESHWATER"}, Kingdom: "Animalia", KingdomKey: 1,
		Genus: "Ambystoma", GenusKey: 3}.species("Amphibians", parents)
	if !yes(s.rec.Freshwater) || s.rec.Marine != nil || s.rec.Brackish != nil {
		t.Errorf("habitats: %+v", s.rec)
	}
	if s.rec.taxonID(s.id) != "gbif:7" || len(s.lineage) != 2 || parents[3].Rank != "Genus" {
		t.Errorf("lineage %v, parents %v", s.lineage, parents)
	}
	if (aphiaRecord{}).taxonID(7) != "worms:7" {
		t.Error("WoRMS ids must not change")
	}
}

func TestThumbnailAvoidsOriginals(t *testing.T) {
	const orig = "https://upload.wikimedia.org/wikipedia/commons/8/88/A_b.jpg"
	for width, want := range map[int]string{
		800: "https://upload.wikimedia.org/wikipedia/commons/thumb/8/88/A_b.jpg/500px-A_b.jpg",
		400: "https://upload.wikimedia.org/wikipedia/commons/thumb/8/88/A_b.jpg/330px-A_b.jpg",
		300: orig,
	} {
		if got := thumbnail(orig, orig, "image/jpeg", width); got != want {
			t.Errorf("%d: %s", width, got)
		}
	}
	if got := thumbnail(orig, "https://thumb.example/960px", "image/jpeg", 2000); got != "https://thumb.example/960px" {
		t.Error("a real thumbnail must be kept:", got)
	}
}
