package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// The words a request was made with, where TMDB never named its title, are
// its writer's and an admin's to see in the console, as in the apps: on the
// list (GET /api/wanted), on what asking again answers (POST /api/wanted),
// and nowhere a title acquire tracks for the request is shown — the series,
// missing and calendar views.
func TestTheConsoleShowsARequestsOwnWordsToItsWriterAndAdminsAlone(t *testing.T) {
	_, st := testServer(t)
	s := detailsServer(newFakeTMDB(t), fakeV4, "", st)
	admin, user := []string{detailsCfg.AdminRole}, []string{detailsCfg.UserRole}
	ctx := context.Background()
	const words = "Uma Own Words"

	// TMDB does not know 990777: the request keeps Uma's words, year and
	// poster as hers.
	w := asPerson(s.createWanted, http.MethodPost, "/api/wanted",
		`{"tmdbId":990777,"mediaType":"movie","title":"`+words+`","year":2001,"posterUrl":"https://example.org/uma.jpg"}`,
		"sub-uma", "Uma User", user)
	if own := object(t, w); w.Code != http.StatusCreated || own["title"] != words || own["year"] != float64(2001) ||
		own["posterUrl"] != "https://example.org/uma.jpg" {
		t.Fatalf("Uma's request -> %d %s", w.Code, w.Body.String())
	}
	// One TMDB names is called by TMDB's name, for everyone.
	if w := asPerson(s.createWanted, http.MethodPost, "/api/wanted", `{"tmdbId":990200,"mediaType":"movie","title":"Anything"}`,
		"sub-uma", "Uma User", user); w.Code != http.StatusCreated {
		t.Fatalf("a request TMDB names -> %d %s", w.Code, w.Body.String())
	}
	// An admin's request for a series TMDB does not know is followed at once.
	if w := asPerson(s.createWanted, http.MethodPost, "/api/wanted", `{"tmdbId":990778,"mediaType":"series","title":"Ada Own Show"}`,
		"sub-admin", "Ada Admin", admin); w.Code != http.StatusCreated {
		t.Fatalf("an admin's request -> %d %s", w.Code, w.Body.String())
	}

	// Vic asks for it again: the answer is the request there is, in the
	// apps' neutral words for one who asked, with no year and no poster.
	w = asPerson(s.createWanted, http.MethodPost, "/api/wanted", `{"tmdbId":990777,"mediaType":"movie","title":"Vic Words"}`,
		"sub-vic", "Vic User", user)
	if again := object(t, w); w.Code != http.StatusOK || again["title"] != "A title you asked for" || again["year"] != float64(0) ||
		again["posterUrl"] != "" || strings.Contains(w.Body.String(), "uma.jpg") {
		t.Errorf("Vic asking again -> %d %s", w.Code, w.Body.String())
	}

	type row struct {
		Title  string `json:"title"`
		Year   int    `json:"year"`
		Poster string `json:"posterUrl"`
		TMDB   int64  `json:"tmdbId"`
	}
	list := func(sub, name string, roles []string) (map[int64]row, string) {
		w := asPerson(s.listWanted, http.MethodGet, "/api/wanted", "", sub, name, roles)
		var rows []row
		if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || w.Code != http.StatusOK {
			t.Fatalf("GET /api/wanted as %s -> %d %s", sub, w.Code, w.Body.String())
		}
		out := map[int64]row{}
		for _, r := range rows {
			out[r.TMDB] = r
		}
		return out, w.Body.String()
	}
	mine := row{Title: words, Year: 2001, Poster: "https://example.org/uma.jpg", TMDB: 990777}
	for _, c := range []struct {
		who, sub   string
		roles      []string
		uma, ada   row
		hidesWords bool
	}{
		{"its writer", "sub-uma", user, mine, row{Title: "A title someone asked for", TMDB: 990778}, false},
		{"an admin", "sub-other-admin", admin, mine, row{Title: "Ada Own Show", TMDB: 990778}, false},
		{"one who asked too", "sub-vic", user, row{Title: "A title you asked for", TMDB: 990777}, row{Title: "A title someone asked for", TMDB: 990778}, true},
		{"anyone else", "sub-wes", user, row{Title: "A title someone asked for", TMDB: 990777}, row{Title: "A title someone asked for", TMDB: 990778}, true},
		{"no role at all", "sub-xan", nil, row{Title: "A title someone asked for", TMDB: 990777}, row{Title: "A title someone asked for", TMDB: 990778}, true},
	} {
		got, body := list(c.sub, "", c.roles)
		if got[990777] != c.uma {
			t.Errorf("%s reads Uma's request as %+v, want %+v", c.who, got[990777], c.uma)
		}
		if got[990778] != c.ada {
			t.Errorf("%s reads the admin's request as %+v, want %+v", c.who, got[990778], c.ada)
		}
		if got[990200].Title != "Example Lantern Film" {
			t.Errorf("%s reads the request TMDB names as %+v", c.who, got[990200])
		}
		if c.hidesWords && (strings.Contains(body, words) || strings.Contains(body, "uma.jpg") || strings.Contains(body, "Ada Own Show")) {
			t.Errorf("%s is shown someone's words: %s", c.who, body)
		}
	}

	// The titles the requests made are not called by their words either:
	// the series, missing and calendar views show them to everyone signed in.
	for _, c := range []struct {
		kind string
		id   int64
	}{{"movie", 990777}, {"series", 990778}} {
		title, err := st.TitleByIdentity(ctx, c.kind, c.id, 0, "")
		if err != nil {
			t.Fatalf("the %s the request made: %v", c.kind, err)
		}
		if title.Title != "A title someone asked for" || title.Year != 0 {
			t.Errorf("the %s the request made is called %q (%d)", c.kind, title.Title, title.Year)
		}
	}
	w = asPerson(s.listSeries, http.MethodGet, "/api/series", "", "sub-wes", "", user)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "Ada Own Show") {
		t.Errorf("the series view -> %d %s", w.Code, w.Body.String())
	}
}
