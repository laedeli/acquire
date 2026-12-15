package httpapi

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/laedeli/acquire/internal/store"
)

// libraryRows builds n generated rows of the real answer type, the way a
// library of that size looks: a name of two to four words, a year, counts, a
// next air date for part of them, seasons missing for a series.
func libraryRows(n int) []store.TitleRow {
	words := []string{"Harbour", "Quiet", "Northern", "Line", "Garden", "Winter", "Signal", "Paper", "Glass", "River",
		"Night", "Station", "Last", "Silver", "Orchard", "Bridge", "Hollow", "Summer", "Iron", "Lantern", "Border", "Stone"}
	statuses := []string{"complete", "complete", "complete", "missing", "onTheWay", "upcoming", "unknown", "notMonitored"}
	rnd := rand.New(rand.NewSource(49))
	base := time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)
	rows := make([]store.TitleRow, 0, n)
	for i := 0; i < n; i++ {
		var name []string
		for w := 0; w < 2+rnd.Intn(3); w++ {
			name = append(name, words[rnd.Intn(len(words))])
		}
		kind := "movie"
		if rnd.Intn(3) == 0 {
			kind = "series"
		}
		tmdb := int64(1000 + rnd.Intn(900000))
		row := store.TitleRow{
			TitleID: fmt.Sprintf("%s:%d", kind, tmdb), Kind: kind, TMDBID: tmdb, TVDBID: int64(rnd.Intn(400000)),
			Title: strings.Join(name, " "), Year: 1950 + rnd.Intn(76), Monitored: rnd.Intn(5) > 0, Followed: rnd.Intn(2) == 0,
			Episodes: 1, Held: rnd.Intn(2), SeasonsMissing: []int{}, Status: statuses[rnd.Intn(len(statuses))],
		}
		held := base.Add(-time.Duration(rnd.Intn(90*24)) * time.Hour)
		row.HoldingsKnown, row.HoldingsAt = true, &held
		if kind == "series" {
			row.Runs = "running"
			row.Episodes = 6 + rnd.Intn(120)
			row.Held = rnd.Intn(row.Episodes + 1)
			row.Missing = rnd.Intn(8)
			row.OnTheWay = rnd.Intn(3)
			row.Upcoming = rnd.Intn(5)
			for s := 1 + rnd.Intn(9); s > 0 && row.Missing > 0; s -= 3 {
				row.SeasonsMissing = append(row.SeasonsMissing, s)
			}
			if row.Upcoming > 0 {
				next := base.Add(time.Duration(rnd.Intn(60*24)) * time.Hour)
				row.NextAirAt = &next
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// listOf answers the rows the way listTitles does.
func listOf(rows func() []store.TitleRow) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"titles": rows()})
	})
}

func get(h http.Handler, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/api/titles", nil)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func unzip(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("not gzip: %v", err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The size of the library's answer, plain and gzip, and a read answered "not
// changed", at the two library sizes of the issue. Run with -v for the table.
func TestListAnswerSizes(t *testing.T) {
	for _, n := range []int{2500, 25000} {
		rows := libraryRows(n)
		h := listRead(listOf(func() []store.TitleRow { return rows }))
		plain := get(h)
		zipped := get(h, "Accept-Encoding", "gzip")
		notChanged := get(h, "Accept-Encoding", "gzip", "If-None-Match", plain.Header().Get("ETag"))
		if zipped.Header().Get("Content-Encoding") != "gzip" || notChanged.Code != http.StatusNotModified {
			t.Fatalf("%d titles: gzip %q, repeat %d", n, zipped.Header().Get("Content-Encoding"), notChanged.Code)
		}
		if !bytes.Equal(unzip(t, zipped.Body.Bytes()), plain.Body.Bytes()) {
			t.Fatalf("%d titles: the gzip answer does not decode to the plain one", n)
		}
		if zipped.Body.Len()*4 > plain.Body.Len() {
			t.Errorf("%d titles: gzip %d bytes of %d plain: less than a fourth was expected", n, zipped.Body.Len(), plain.Body.Len())
		}
		var head int
		for k, v := range notChanged.Header() {
			head += len(k) + len(strings.Join(v, ", ")) + 4
		}
		t.Logf("SIZE titles=%d plain=%d gzip=%d not_changed_body=%d not_changed_headers=%d", n, plain.Body.Len(), zipped.Body.Len(), notChanged.Body.Len(), head)
	}
}

// A list read with Accept-Encoding: gzip answers gzip that decodes to the same
// JSON; without it, plain; either way it says what it varies by.
func TestListReadIsCompressedForAClientThatAcceptsIt(t *testing.T) {
	rows := libraryRows(300)
	h := listRead(listOf(func() []store.TitleRow { return rows }))
	plain := get(h)
	if plain.Header().Get("Content-Encoding") != "" || plain.Code != http.StatusOK {
		t.Fatalf("without the header: %d, encoding %q", plain.Code, plain.Header().Get("Content-Encoding"))
	}
	zipped := get(h, "Accept-Encoding", "gzip")
	if zipped.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("with gzip: encoding %q", zipped.Header().Get("Content-Encoding"))
	}
	if !bytes.Equal(unzip(t, zipped.Body.Bytes()), plain.Body.Bytes()) {
		t.Error("the gzip answer does not decode to the plain one")
	}
	if !strings.Contains(zipped.Header().Get("Content-Type"), "application/json") {
		t.Errorf("content type %q", zipped.Header().Get("Content-Type"))
	}
	if plain.Header().Get("ETag") != zipped.Header().Get("ETag") {
		t.Error("the tag differs between the plain and the gzip form")
	}
}

// The first read carries a weak tag and the cache headers; the same read with
// If-None-Match answers 304 with no body; a change of the data changes the tag.
func TestListReadAnswersNotChanged(t *testing.T) {
	rows := libraryRows(300)
	h := listRead(listOf(func() []store.TitleRow { return rows }))
	first := get(h, "Accept-Encoding", "gzip")
	tag := first.Header().Get("ETag")
	if !strings.HasPrefix(tag, `W/"`) || !strings.HasSuffix(tag, `"`) {
		t.Fatalf("ETag %q is not a weak tag", tag)
	}
	if got := first.Header().Get("Cache-Control"); got != "private, no-cache" {
		t.Errorf("Cache-Control %q", got)
	}
	if got := strings.Join(first.Header().Values("Vary"), ", "); !strings.Contains(got, "Authorization") || !strings.Contains(got, "Accept-Encoding") {
		t.Errorf("Vary %q", got)
	}
	for _, header := range []string{tag, strings.TrimPrefix(tag, "W/"), `"other", ` + tag, "*"} {
		for _, enc := range []string{"", "gzip"} {
			w := get(h, "Accept-Encoding", enc, "If-None-Match", header)
			if w.Code != http.StatusNotModified || w.Body.Len() != 0 {
				t.Errorf("If-None-Match %q (encoding %q) -> %d with %d bytes, want 304 with none", header, enc, w.Code, w.Body.Len())
			}
			if w.Header().Get("ETag") != tag || w.Header().Get("Cache-Control") != "private, no-cache" {
				t.Errorf("the 304 for %q lacks the tag or the cache header: %v", header, w.Header())
			}
		}
	}
	if w := get(h, "If-None-Match", `W/"not-this-one"`); w.Code != http.StatusOK || w.Body.Len() == 0 {
		t.Errorf("a tag that does not match -> %d with %d bytes, want 200 with the list", w.Code, w.Body.Len())
	}

	rows = append(append([]store.TitleRow{}, rows...), store.TitleRow{TitleID: "movie:1", Kind: "movie", Title: "Added", Status: "missing"})
	changed := get(h, "If-None-Match", tag)
	if changed.Code != http.StatusOK || changed.Header().Get("ETag") == tag {
		t.Errorf("after a change: %d, tag %q (was %q), want 200 and another tag", changed.Code, changed.Header().Get("ETag"), tag)
	}
}

// What is not a 200 answer to a GET passes through as it is: no tag, no 304.
func TestListReadLeavesOtherAnswersAlone(t *testing.T) {
	h := listRead(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		http.Error(w, "the library's titles are not readable", http.StatusInternalServerError)
	}))
	w := get(h, "If-None-Match", "*")
	if w.Code != http.StatusInternalServerError || w.Header().Get("ETag") != "" || !strings.Contains(w.Body.String(), "not readable") {
		t.Errorf("an error -> %d, tag %q, body %q", w.Code, w.Header().Get("ETag"), w.Body.String())
	}
	post := httptest.NewRecorder()
	h.ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/", nil))
	if post.Code != http.StatusCreated || post.Header().Get("ETag") != "" {
		t.Errorf("a POST -> %d, tag %q", post.Code, post.Header().Get("ETag"))
	}
}

// Through the real router, with no database: the routes of the big list reads
// carry the compress-and-tag middleware and no other route does, so nothing
// that streams, serves a file or a picture, or answers settings is compressed.
func TestOnlyTheBigListReadsAreCompressedAndTagged(t *testing.T) {
	root, ok := (&Server{}).Handler().(chi.Router)
	if !ok {
		t.Fatal("the handler is not a chi router")
	}
	listReads := map[string]bool{
		"GET /api/wanted": true, "GET /api/series": true, "GET /api/titles": true,
		"GET /api/calendar": true, "GET /api/missing": true, "GET /api/history": true,
	}
	// the signed-in routes carry the same middlewares as the settings read, a
	// list read carries one more; no other route carries more than the settings read
	counts := map[string]int{}
	_ = chi.Walk(root, func(method, route string, _ http.Handler, mws ...func(http.Handler) http.Handler) error {
		counts[method+" "+route] = len(mws)
		return nil
	})
	base, ok := counts["GET /api/settings/search"]
	if !ok {
		t.Fatal("the settings read is not routed")
	}
	for key, n := range counts {
		switch {
		case listReads[key] && n != base+1:
			t.Errorf("%s has %d middlewares, want %d: the list reads are wrapped", key, n, base+1)
		case !listReads[key] && n > base:
			t.Errorf("%s has %d middlewares, more than the settings read's %d: it is not a list read to compress", key, n, base)
		}
	}
	for key := range listReads {
		if _, ok := counts[key]; !ok {
			t.Errorf("%s is not routed", key)
		}
	}
}

// With a database (TEST_DSN; skipped without): the library's list through the
// real router is compressed and answers "not changed"; a settings read is not
// compressed; a change of the data changes the tag.
func TestLibraryListThroughTheRouter(t *testing.T) {
	s, st := testServer(t)
	h := s.Handler()
	ctx := context.Background()
	if err := st.UpsertTitle(ctx, store.Title{TMDBID: 990971, Kind: "movie", Title: "First Example", SortTitle: "first example", Year: 2020, Monitored: true}); err != nil {
		t.Fatal(err)
	}
	do := func(target string, header ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	plain := do("/api/titles")
	zipped := do("/api/titles", "Accept-Encoding", "gzip")
	if plain.Code != 200 || zipped.Header().Get("Content-Encoding") != "gzip" || plain.Header().Get("Content-Encoding") != "" {
		t.Fatalf("plain %d %q, gzip %q", plain.Code, plain.Header().Get("Content-Encoding"), zipped.Header().Get("Content-Encoding"))
	}
	if !bytes.Equal(unzip(t, zipped.Body.Bytes()), plain.Body.Bytes()) {
		t.Error("the gzip answer does not decode to the plain one")
	}
	tag := plain.Header().Get("ETag")
	if tag == "" || plain.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("tag %q, cache %q", tag, plain.Header().Get("Cache-Control"))
	}
	if again := do("/api/titles", "If-None-Match", tag); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Errorf("the same read with its tag -> %d with %d bytes", again.Code, again.Body.Len())
	}
	if err := st.UpsertTitle(ctx, store.Title{TMDBID: 990972, Kind: "movie", Title: "Second Example", SortTitle: "second example", Year: 2021, Monitored: true}); err != nil {
		t.Fatal(err)
	}
	if after := do("/api/titles", "If-None-Match", tag); after.Code != 200 || after.Header().Get("ETag") == tag {
		t.Errorf("after a change -> %d, tag %q (was %q)", after.Code, after.Header().Get("ETag"), tag)
	}
	if settings := do("/api/settings/search", "Accept-Encoding", "gzip"); settings.Header().Get("Content-Encoding") != "" || settings.Header().Get("ETag") != "" {
		t.Errorf("a settings read is compressed or tagged: %q %q", settings.Header().Get("Content-Encoding"), settings.Header().Get("ETag"))
	}
}
