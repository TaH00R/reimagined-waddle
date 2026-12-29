package ingest

import (
	"cmp"
	"context"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	worms = "https://www.marinespecies.org/rest/"
	obis  = "https://api.obis.org/v3/"
)

// ---- WoRMS (CC BY 4.0) ----

type aphiaRecord struct {
	AphiaID     int    `json:"AphiaID"`
	URL         string `json:"url"`
	Name        string `json:"scientificname"`
	Authority   string `json:"authority"`
	Status      string `json:"status"`
	Rank        string `json:"rank"`
	ValidID     int    `json:"valid_AphiaID"`
	Kingdom     string `json:"kingdom"`
	Citation    string `json:"citation"`
	Marine      *int   `json:"isMarine"`
	Brackish    *int   `json:"isBrackish"`
	Freshwater  *int   `json:"isFreshwater"`
	Terrestrial *int   `json:"isTerrestrial"`
	Extinct     *int   `json:"isExtinct"`
	retrieved   time.Time
	provider    string // empty for WoRMS
}

// taxonID is the catalogue ID of a record with this provider's numbering.
func (r aphiaRecord) taxonID(id int) string {
	if r.provider == gbifProvider {
		return "gbif:" + strconv.Itoa(id)
	}
	return "worms:" + strconv.Itoa(id)
}

type vernacular struct {
	Name string `json:"vernacular"`
	Lang string `json:"language_code"`
}

type attribute struct {
	Type      string      `json:"measurementType"`
	Value     string      `json:"measurementValue"`
	Reference string      `json:"reference"`
	Quality   string      `json:"qualitystatus"`
	Inherited int         `json:"AphiaID_Inherited"`
	Children  []attribute `json:"children"`
}

// find returns the first value of the given type in the attribute's subtree.
func (a attribute) find(typ string) string {
	for _, c := range a.Children {
		if c.Type == typ {
			return c.Value
		}
		if v := c.find(typ); v != "" {
			return v
		}
	}
	return ""
}

func (c *Client) aphiaRecords(ctx context.Context, ids []int) (map[int]aphiaRecord, error) {
	out := map[int]aphiaRecord{}
	for chunk := range slices.Chunk(ids, 50) {
		q := url.Values{}
		for _, id := range chunk {
			q.Add("aphiaids[]", strconv.Itoa(id))
		}
		var recs []*aphiaRecord
		at, err := c.GetJSON(ctx, worms+"AphiaRecordsByAphiaIDs?"+q.Encode(), nil, &recs)
		if err != nil {
			return nil, err
		}
		for _, r := range recs {
			if r != nil {
				r.retrieved = at
				out[r.AphiaID] = *r
			}
		}
	}
	return out, nil
}

func (c *Client) synonyms(ctx context.Context, id int) ([]string, error) {
	var names []string
	for offset := 1; ; offset += 50 {
		var recs []aphiaRecord
		if _, err := c.GetJSON(ctx, fmt.Sprintf("%sAphiaSynonymsByAphiaID/%d?offset=%d", worms, id, offset), nil, &recs); err != nil {
			return nil, err
		}
		for _, r := range recs {
			names = append(names, r.Name)
		}
		if len(recs) < 50 {
			return names, nil
		}
	}
}

func (c *Client) vernaculars(ctx context.Context, id int) (out []vernacular, err error) {
	_, err = c.GetJSON(ctx, fmt.Sprintf("%sAphiaVernacularsByAphiaID/%d", worms, id), nil, &out)
	return
}

func (c *Client) attributes(ctx context.Context, id int) (out []attribute, at time.Time, err error) {
	at, err = c.GetJSON(ctx, fmt.Sprintf("%sAphiaAttributesByAphiaID/%d", worms, id), nil, &out)
	return
}

// ---- OBIS (licence per dataset) ----

type obisTaxon struct {
	ID       int    `json:"taxonID"`
	Rank     string `json:"taxonRank"`
	Status   string `json:"taxonomicStatus"`
	KingdomI int    `json:"kingdomid"`
	PhylumI  int    `json:"phylumid"`
	ClassI   int    `json:"classid"`
	OrderI   int    `json:"orderid"`
	FamilyI  int    `json:"familyid"`
	GenusI   int    `json:"genusid"`
}

func (t obisTaxon) lineage() []int {
	return slices.DeleteFunc([]int{t.KingdomI, t.PhylumI, t.ClassI, t.OrderI, t.FamilyI, t.GenusI}, func(i int) bool { return i == 0 })
}

type obisOccurrence struct {
	ID          string   `json:"id"`
	Lon         *float64 `json:"decimalLongitude"`
	Lat         *float64 `json:"decimalLatitude"`
	Uncertainty *float64 `json:"coordinateUncertaintyInMeters"`
	Depth       *float64 `json:"depth"`
	Date        string   `json:"eventDate"`
	Dataset     string   `json:"dataset_id"`
	Basis       string   `json:"basisOfRecord"`
}

type obisDataset struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	Citation  string `json:"citation"`
	Rights    string `json:"intellectualrights"`
	provider  string // empty for OBIS
	retrieved time.Time
}

func (c *Client) checklist(ctx context.Context, clade Clade) ([]obisTaxon, error) {
	var r struct{ Results []obisTaxon }
	q := url.Values{"scientificname": {clade.Name}, "size": {"1500"}}
	if clade.AphiaID != 0 {
		q = url.Values{"taxonid": {strconv.Itoa(clade.AphiaID)}, "size": {"1500"}}
	}
	if _, err := c.GetJSON(ctx, obis+"checklist?"+q.Encode(), nil, &r); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(r.Results, func(t obisTaxon) bool {
		return t.Rank != "Species" || t.Status != "accepted" || t.KingdomI != 2
	}), nil
}

func (c *Client) occurrences(ctx context.Context, id int) ([]obisOccurrence, error) {
	var r struct{ Results []obisOccurrence }
	_, err := c.GetJSON(ctx, fmt.Sprintf("%soccurrence?taxonid=%d&size=300&fields=id,decimalLongitude,decimalLatitude,coordinateUncertaintyInMeters,depth,eventDate,dataset_id,basisOfRecord", obis, id), nil, &r)
	return r.Results, err
}

func (c *Client) dataset(ctx context.Context, id string) (obisDataset, error) {
	var r struct{ Results []obisDataset }
	at, err := c.GetJSON(ctx, obis+"dataset/"+url.PathEscape(id), nil, &r)
	if err != nil || len(r.Results) == 0 {
		return obisDataset{ID: id}, err
	}
	d := r.Results[0]
	d.retrieved = at
	return d, nil
}

// ---- Wikidata (CC0) ----

type wikiItem struct {
	QID       string
	Sitelinks int
	Images    []string // Commons file names
	GBIF      string
	Article   string // English Wikipedia title
	retrieved time.Time
}

// wikidata finds items by an identifier property: P850 (WoRMS) or P846 (GBIF).
func (c *Client) wikidata(ctx context.Context, property string, ids []int) (map[int]*wikiItem, error) {
	out := map[int]*wikiItem{}
	for chunk := range slices.Chunk(ids, 400) {
		var vals strings.Builder
		for _, id := range chunk {
			fmt.Fprintf(&vals, "%q ", strconv.Itoa(id))
		}
		query := `SELECT ?w ?item ?links ?img ?gbif ?article WHERE { VALUES ?w { ` + vals.String() + `}
 ?item wdt:` + property + ` ?w; wikibase:sitelinks ?links; wdt:P18 ?img.
 OPTIONAL { ?item wdt:P846 ?gbif }
 OPTIONAL { ?article schema:about ?item; schema:isPartOf <https://en.wikipedia.org/> } }`
		var r struct {
			Results struct {
				Bindings []map[string]struct{ Value string }
			}
		}
		at, err := c.GetJSON(ctx, "https://query.wikidata.org/sparql", url.Values{"query": {query}}, &r)
		if err != nil {
			return nil, err
		}
		for _, b := range r.Results.Bindings {
			id, _ := strconv.Atoi(b["w"].Value)
			links, _ := strconv.Atoi(b["links"].Value)
			qid := lastSegment(b["item"].Value)
			it := out[id]
			// Two items can claim one AphiaID: keep the better covered one.
			if it == nil || (it.QID != qid && links > it.Sitelinks) {
				it = &wikiItem{QID: qid, Sitelinks: links, retrieved: at}
				out[id] = it
			}
			if it.QID != qid {
				continue
			}
			it.GBIF = cmp.Or(it.GBIF, b["gbif"].Value)
			it.Article = cmp.Or(it.Article, strings.ReplaceAll(lastSegment(b["article"].Value), "_", " "))
			if f := lastSegment(b["img"].Value); f != "" && !slices.Contains(it.Images, f) {
				it.Images = append(it.Images, f)
			}
		}
	}
	return out, nil
}

func lastSegment(u string) string {
	s, err := url.PathUnescape(u[strings.LastIndexByte(u, '/')+1:])
	if err != nil {
		return ""
	}
	return s
}

// ---- Wikimedia Commons (licence per file) ----

type commonsFile struct {
	Title, SHA1, URL, Thumb, Page, Mime string
	License, Attribution                string
	Width, Height                       int
	Bytes                               int64
	OK                                  bool // licence accepted
	retrieved                           time.Time
}

type wikiQuery struct {
	Continue map[string]any `json:"continue"`
	Query    struct {
		Normalized []struct{ From, To string }
		Redirects  []struct{ From, To string }
		Pages      []struct {
			Title     string
			Missing   bool
			Extract   string
			Revisions []struct{ RevID int64 }
			ImageInfo []struct {
				Width, Height                             int
				Size                                      int64
				SHA1, URL, ThumbURL, DescriptionURL, Mime string
				ExtMetadata                               map[string]struct{ Value any }
			}
		}
	}
}

var tags = regexp.MustCompile(`<[^>]*>`)

func plain(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(tags.ReplaceAllString(s, " "))), " ")
}

func stripQuery(u string) string {
	u, _, _ = strings.Cut(u, "?")
	return u
}

// thumbnail returns a scaled copy even for photos narrower than thumbWidth.
// Commons offers the original for those, and refuses scripts that fetch originals.
func thumbnail(original, thumb, mime string, width int) string {
	dir, file, ok := strings.Cut(original, "/wikipedia/commons/")
	if thumb != original || !ok || (mime != "image/jpeg" && mime != "image/png") {
		return thumb
	}
	for _, w := range []int{500, 330} { // sizes Wikimedia serves
		if width > w {
			return fmt.Sprintf("%s/wikipedia/commons/thumb/%s/%dpx-%s", dir, file, w, file[strings.LastIndex(file, "/")+1:])
		}
	}
	return thumb
}

func (c *Client) commons(ctx context.Context, files []string) (map[string]commonsFile, error) {
	out := map[string]commonsFile{}
	for chunk := range slices.Chunk(files, 40) {
		titles := make([]string, len(chunk))
		for i, f := range chunk {
			titles[i] = "File:" + f
		}
		form := url.Values{"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "prop": {"imageinfo"},
			"iiprop": {"url|size|sha1|mime|extmetadata"}, "iiurlwidth": {strconv.Itoa(thumbWidth)}, "titles": {strings.Join(titles, "|")},
			"iiextmetadatafilter": {"LicenseShortName|Artist|Credit"}, "iiextmetadatalanguage": {"en"}}
		var r wikiQuery
		at, err := c.GetJSON(ctx, "https://commons.wikimedia.org/w/api.php", form, &r)
		if err != nil {
			return nil, err
		}
		for _, p := range r.Query.Pages {
			if len(p.ImageInfo) == 0 {
				continue
			}
			i := p.ImageInfo[0]
			meta := func(k string) string { s, _ := i.ExtMetadata[k].Value.(string); return plain(s) }
			lic, ok := MediaLicense(meta("LicenseShortName"))
			who := cmp.Or(meta("Artist"), meta("Credit"))
			if r := []rune(who); len(r) > 300 {
				who = string(r[:300]) + "…"
			}
			// Attribution licences need someone to credit.
			if who == "" {
				who = "Unknown author"
				ok = ok && !strings.HasPrefix(lic, "CC BY")
			}
			name := strings.TrimPrefix(p.Title, "File:")
			out[name] = commonsFile{Title: name, SHA1: i.SHA1, URL: stripQuery(i.URL), Thumb: thumbnail(stripQuery(i.URL), stripQuery(i.ThumbURL), i.Mime, i.Width),
				Page: i.DescriptionURL, Mime: i.Mime, License: lic, Attribution: who, Width: i.Width, Height: i.Height,
				Bytes: i.Size, OK: ok, retrieved: at}
		}
	}
	return out, nil
}

// ---- English Wikipedia (CC BY-SA 4.0) ----

type article struct {
	Title, Text string
	Revision    int64
	retrieved   time.Time
}

func (c *Client) articles(ctx context.Context, titles []string) (map[string]article, error) {
	out := map[string]article{}
	for chunk := range slices.Chunk(titles, 20) {
		form := url.Values{"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "prop": {"extracts|revisions"},
			"rvprop": {"ids"}, "exintro": {"1"}, "explaintext": {"1"}, "exlimit": {"20"}, "redirects": {"1"},
			"titles": {strings.Join(chunk, "|")}}
		var r wikiQuery
		at, err := c.GetJSON(ctx, "https://en.wikipedia.org/w/api.php", form, &r)
		if err != nil {
			return nil, err
		}
		alias := map[string]string{}
		for _, m := range append(r.Query.Normalized, r.Query.Redirects...) {
			alias[m.From] = m.To
		}
		got := map[string]article{}
		for _, p := range r.Query.Pages {
			if p.Extract != "" && len(p.Revisions) > 0 {
				got[p.Title] = article{p.Title, strings.TrimSpace(p.Extract), p.Revisions[0].RevID, at}
			}
		}
		for _, t := range chunk {
			end := t
			for range 3 {
				if to, ok := alias[end]; ok {
					end = to
				}
			}
			if a, ok := got[end]; ok {
				out[t] = a
			}
		}
	}
	return out, nil
}
