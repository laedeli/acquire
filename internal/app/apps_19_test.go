package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// Every text acquire gives the apps and a notice is plain text, cut as
// portal-api cuts it (19.3.3, 19.C6): whitespace run together, control and
// bidirectional formatting characters left out, a character of the text's
// own that shows nothing by itself kept.
func TestApps19PlainText(t *testing.T) {
	for _, tc := range []struct {
		in   string
		most int
		want string
	}{
		{"Sintel", 80, "Sintel"},
		{"  Big\tBuck\nBunny \r\n", 80, "Big Buck Bunny"},
		{"A\u202EB\nC", 80, "AB C"},
		{"\u2066Example\u2069 \u200EFilm\u200F\u061C", 80, "Example Film"},
		{"Line\u2028Para\u2029End\u0085!", 80, "Line Para End !"},
		{"Bell\x07 and \x00null", 80, "Bell and null"},
		{"Ro\u200Dse, soft\u00ADhyphen", 80, "Ro\u200Dse, soft\u00ADhyphen"},
		{"Example Film Title", 10, "Example F…"},
		{"Example Film", 8, "Example…"},
		{"Example", 7, "Example"},
		{"Example", 0, "Example"},
		{"\u202E\n\t", 80, ""},
	} {
		got := plainText(tc.in, tc.most)
		if got != tc.want {
			t.Errorf("plainText(%q, %d) = %q, want %q", tc.in, tc.most, got, tc.want)
		}
		if tc.most > 0 && utf8.RuneCountInString(got) > tc.most {
			t.Errorf("plainText(%q, %d) has %d characters", tc.in, tc.most, utf8.RuneCountInString(got))
		}
	}
	if got := plainList([]string{"Example Genre One", "Example\u202E Two", "", "Example Genre Three"}, 40); strings.Join(got, ", ") != "Example Genre One, Example Two" {
		t.Errorf("plainList: %q", got)
	}
}

// The apps' search hands acquire the words typed, 200 characters at the
// most (19.3.3); acquire asks TMDB for no more, whatever it is sent.
func TestApps19ASearchAsksForTwoHundredCharactersAtTheMost(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Query().Get("query"))
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
	}))
	t.Cleanup(srv.Close)
	tm := tmdb.New("test-key", "en-US")
	tm.HTTP, tm.BaseURL = srv.Client(), srv.URL
	s := New(config.Config{}, nil, nil, nil, tm, nil, nil)
	for _, words := range []string{strings.Repeat("ab", 150), " " + strings.Repeat("é", 250) + " ", "si"} {
		if _, err := s.AppsFind(context.Background(), words); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 3 || utf8.RuneCountInString(asked[0]) != 200 || asked[1] != strings.Repeat("é", 200) || asked[2] != "si" {
		t.Errorf("TMDB was asked for %d searches: %q", len(asked), asked)
	}
}

// shortened sets a wait for a test, and answers what puts it back.
func shortened(v *time.Duration, d time.Duration) func() {
	was := *v
	*v = d
	return func() { *v = was }
}

// slowTMDB answers every call with Sintel after wait, unless the call is
// given up on first.
func slowTMDB(t *testing.T, wait time.Duration) *tmdb.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(wait):
		case <-r.Context().Done():
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 45745, "title": "Sintel", "release_date": "2010-09-27"})
	}))
	t.Cleanup(srv.Close)
	c := tmdb.New("test-key", "en-US")
	c.HTTP, c.BaseURL = srv.Client(), srv.URL
	return c
}

// The words, year and poster a caller asks with, and the TMDB the tests of
// what a title is called read: Sintel known, 990556 named with nothing to
// show, 990555 not known.
const (
	writersWords  = "Example words chosen by person A"
	writersPoster = "https://image.tmdb.org/t/p/w342/chosenByA.jpg"
)

func wordsTMDB(t *testing.T) (up, down *tmdb.Client) {
	t.Helper()
	f := newFakeTMDB()
	f.movies[45745] = map[string]any{"id": 45745, "title": "Sintel", "release_date": "2010-09-27", "poster_path": "/sintel.jpg"}
	f.movies[990556] = map[string]any{"id": 990556, "title": "\u2067\u2069 \u200E", "release_date": "2010-09-27"}
	broken := newFakeTMDB()
	broken.down = true
	return f.client(t), broken.client(t)
}

// Review of the apps' contributions, second look, M1: a request that names a
// TMDB id keeps TMDB's name, year and poster of its title, read as it is
// made — from the console too —, never the caller's. Where TMDB can't say
// then, the caller's words are kept, as theirs; a caller can't say its words
// are TMDB's.
func TestApps19ARequestKeepsTMDBsNameOfItsTitle(t *testing.T) {
	defer shortened(&requestTMDBWait, 300*time.Millisecond)()
	up, down := wordsTMDB(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		tm     *tmdb.Client
		id     int64
		byTMDB bool
	}{
		{"TMDB names it", up, 45745, true},
		{"TMDB does not know it", up, 990555, false},
		{"TMDB names it with nothing to show", up, 990556, false},
		{"TMDB fails", down, 45745, false},
		{"TMDB is slow", slowTMDB(t, 2*time.Second), 45745, false},
		{"TMDB is off", nil, 45745, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := testStore(t)
			s := New(config.Config{}, st, nil, nil, tc.tm, nil, nil)
			w, _, err := s.Request(ctx, store.Wanted{TMDBID: tc.id, MediaType: "movie", Title: writersWords, Year: 1999,
				PosterURL: writersPoster, TitleSource: store.TitleSourceTMDB}, Requester{Sub: "sub-a"})
			if err != nil {
				t.Fatal(err)
			}
			got, err := st.GetWanted(ctx, w.ID)
			switch {
			case err != nil:
				t.Fatal(err)
			case tc.byTMDB && (got.Title != "Sintel" || got.Year != 2010 || !strings.HasSuffix(got.PosterURL, "/sintel.jpg") ||
				got.TitleSource != store.TitleSourceTMDB):
				t.Errorf("kept: %q %d %q %q", got.Title, got.Year, got.PosterURL, got.TitleSource)
			case !tc.byTMDB && (got.Title != writersWords || got.Year != 1999 || got.PosterURL != writersPoster ||
				got.TitleSource != store.TitleSourceWriter):
				t.Errorf("kept: %q %d %q %q", got.Title, got.Year, got.PosterURL, got.TitleSource)
			}
		})
	}
}

// Review of the apps' contributions, second look, M1: where TMDB has no name
// of a request's title — failing, slow, off, not knowing the id, naming it
// with nothing to show —, the words the request was made with are its
// writer's: the writer reads them on the requests page, with their year and
// poster; a person who asked for the title after, and an admin, read neutral
// words, with no year and no poster.
func TestApps19ARowShowsAWritersWordsToTheWriterAlone(t *testing.T) {
	defer shortened(&requestTMDBWait, 300*time.Millisecond)()
	defer shortened(&appsTMDBWait, 300*time.Millisecond)()
	up, down := wordsTMDB(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		tm   *tmdb.Client
		id   int64
	}{
		{"TMDB fails", down, 45745},
		{"TMDB is slow", slowTMDB(t, 2*time.Second), 45745},
		{"TMDB is off", nil, 45745},
		{"TMDB does not know it", up, 990555},
		{"TMDB names it with nothing to show", up, 990556},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := New(config.Config{}, testStore(t), nil, nil, tc.tm, nil, nil)
			for _, by := range []Requester{{Sub: "sub-a"}, {Sub: "sub-b"}} {
				if _, _, err := s.Request(ctx, store.Wanted{TMDBID: tc.id, MediaType: "movie", Title: writersWords, Year: 1999,
					PosterURL: writersPoster}, by); err != nil {
					t.Fatal(err)
				}
			}
			for _, c := range []struct {
				by    Requester
				title string
				year  int
			}{
				{Requester{Sub: "sub-a"}, writersWords, 1999},
				{Requester{Sub: "sub-b"}, neutralTitleYours, 0},
				{Requester{Sub: "admin-1", Admin: true}, neutralTitleTheirs, 0},
			} {
				rows, err := s.AppsRequests(ctx, c.by)
				if err != nil || len(rows) != 1 {
					t.Fatalf("%s's rows: %+v %v", c.by.Sub, rows, err)
				}
				r := rows[0]
				poster := ""
				if c.year != 0 {
					poster = AppsPictures + "chosenByA.jpg"
				}
				if r.Title != c.title || r.Year != c.year || r.Poster != poster || r.Line != lineOf("movie", c.year) {
					t.Errorf("%s's row: %+v", c.by.Sub, r)
				}
			}
		})
	}
}

// Review of the apps' contributions, second look, M1: a request TMDB named
// as it was made is called by that name on the requests page, to everyone,
// TMDB down or not, with TMDB's year and poster.
func TestApps19ARowShowsTheNameTMDBGaveAsItWasAskedFor(t *testing.T) {
	defer shortened(&appsTMDBWait, 300*time.Millisecond)()
	ctx := context.Background()
	f := newFakeTMDB()
	f.movies[45745] = map[string]any{"id": 45745, "title": "Sintel", "release_date": "2010-09-27", "poster_path": "/sintel.jpg"}
	s := New(config.Config{}, testStore(t), nil, nil, f.client(t), nil, nil)
	for _, by := range []Requester{{Sub: "sub-a"}, {Sub: "sub-b"}} {
		if _, _, err := s.Request(ctx, store.Wanted{TMDBID: 45745, MediaType: "movie", Title: writersWords, Year: 1999,
			PosterURL: writersPoster}, by); err != nil {
			t.Fatal(err)
		}
	}
	f.set(func(f *fakeTMDB) { f.down = true })
	s.details = detailsCache{}
	for _, by := range []Requester{{Sub: "sub-a"}, {Sub: "sub-b"}, {Sub: "admin-1", Admin: true}} {
		rows, err := s.AppsRequests(ctx, by)
		if err != nil || len(rows) != 1 || rows[0].Title != "Sintel" || rows[0].Year != 2010 || rows[0].Poster != AppsPictures+"sintel.jpg" {
			t.Errorf("%s's rows: %+v %v", by.Sub, rows, err)
		}
	}
	if calls := f.called(); len(calls) != 1 {
		t.Errorf("TMDB asked for the page: %v", calls)
	}
}

// Review of the apps' contributions, second look, M1: a request from before
// acquire kept where its words came from shows them to its writer and to an
// admin, as the console does; a person who asked for it after reads neutral
// words. Once TMDB names it, everyone reads TMDB's name.
func TestApps19ARequestFromBeforeShowsItsWordsToItsWriterAndTheAdmins(t *testing.T) {
	defer shortened(&appsTMDBWait, 300*time.Millisecond)()
	ctx := context.Background()
	st := testStore(t)
	f := newFakeTMDB()
	f.down = true
	s := New(config.Config{}, st, nil, nil, f.client(t), nil, nil)
	if err := st.CreateWanted(ctx, store.Wanted{ID: "w_before", TMDBID: 990557, MediaType: "movie", Title: writersWords, Year: 1999,
		RequestedBy: "sub-a"}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddAsker(ctx, "w_before", "sub-b", ""); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"sub-a": writersWords, "admin-1": writersWords, "sub-b": neutralTitleYours}
	for sub, title := range want {
		rows, err := s.AppsRequests(ctx, Requester{Sub: sub, Admin: sub == "admin-1"})
		if err != nil || len(rows) != 1 || rows[0].Title != title {
			t.Errorf("%s's rows: %+v %v", sub, rows, err)
		}
	}
	f.set(func(f *fakeTMDB) {
		f.down = false
		f.movies[990557] = map[string]any{"id": 990557, "title": "Example Named Film", "release_date": "2003-01-01"}
	})
	for sub := range want {
		rows, err := s.AppsRequests(ctx, Requester{Sub: sub, Admin: sub == "admin-1"})
		if err != nil || len(rows) != 1 || rows[0].Title != "Example Named Film" || rows[0].Year != 2003 {
			t.Errorf("%s's rows, TMDB naming it: %+v %v", sub, rows, err)
		}
	}
}

// Review of the apps' contributions, second look, 8: the requests page waits
// for TMDB appsTMDBWait at the most, and then answers without it.
func TestApps19ARequestsPageWaitsForTMDBAWhileAtTheMost(t *testing.T) {
	defer shortened(&requestTMDBWait, 100*time.Millisecond)()
	defer shortened(&appsTMDBWait, 300*time.Millisecond)()
	ctx := context.Background()
	s := New(config.Config{}, testStore(t), nil, nil, slowTMDB(t, 5*time.Second), nil, nil)
	if _, _, err := s.Request(ctx, store.Wanted{TMDBID: 45745, MediaType: "movie", Title: writersWords}, Requester{Sub: "sub-a"}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	rows, err := s.AppsRequests(ctx, Requester{Sub: "sub-a"})
	if took := time.Since(start); err != nil || len(rows) != 1 || rows[0].Title != writersWords || took > appsTMDBWait+time.Second {
		t.Errorf("after %v: %+v %v", took, rows, err)
	}
}
