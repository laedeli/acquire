package tmdb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// listsServer answers a search and the three lists as TMDB does, and posters
// under /t/p/: a PNG, a GIF, a page of HTML and one too large; 404 for any
// other.
func listsServer(t *testing.T) *httptest.Server {
	t.Helper()
	var poster bytes.Buffer
	if err := png.Encode(&poster, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		results := func(rs ...map[string]any) {
			if r.URL.Query().Get("page") != "1" && r.URL.Path != "/search/multi" {
				t.Errorf("%s asked for page %q", r.URL.Path, r.URL.Query().Get("page"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"page": 1, "results": rs})
		}
		switch r.URL.Path {
		case "/search/multi":
			results(map[string]any{"id": 45745, "media_type": "movie", "title": "Sintel", "release_date": "2010-09-27", "poster_path": "/sintel.jpg"},
				map[string]any{"id": 33050, "media_type": "tv", "name": "Pioneer One", "first_air_date": "2010-06-16"},
				map[string]any{"id": 7, "media_type": "person", "name": "Someone"})
		case "/trending/all/week":
			results(map[string]any{"id": 45745, "media_type": "movie", "title": "Sintel", "release_date": "2010-09-27", "poster_path": "/sintel.jpg"},
				map[string]any{"id": 33050, "media_type": "tv", "name": "Pioneer One", "first_air_date": "2010-06-16"},
				map[string]any{"id": 8, "media_type": "person", "name": "Someone Else"},
				map[string]any{"id": 9, "media_type": "movie", "title": "An Adult Title", "adult": true})
		case "/movie/now_playing":
			results(map[string]any{"id": 615324, "title": "HERO", "release_date": "2018-04-16"})
		case "/movie/upcoming":
			results(map[string]any{"id": 990200, "title": "Example Lantern Film", "release_date": "2099-01-01"},
				map[string]any{"id": 990201, "title": "Example Quiet Film"})
		case "/t/p/w342/sintel.png":
			_, _ = w.Write(poster.Bytes())
		case "/t/p/w342/sintel.jpg":
			_, _ = w.Write([]byte("GIF89a not a poster of the kinds acquire passes on"))
		case "/t/p/w342/page.png":
			_, _ = w.Write([]byte("<html><body>a page</body></html>"))
		case "/t/p/w342/large.png":
			_, _ = w.Write(append(poster.Bytes(), make([]byte, MaxPicture)...))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A search asks the address the client is given, as every other read does,
// and keeps movies and series alone.
func TestSearchAsksTheGivenAddress(t *testing.T) {
	c := testClient(listsServer(t))
	got, err := c.Search(context.Background(), "si")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Title != "Sintel" || got[0].MediaType != "movie" || got[0].Year != 2010 ||
		got[0].PosterURL != "https://image.tmdb.org/t/p/w342/sintel.jpg" || got[1].MediaType != "series" || got[1].PosterURL != "" {
		t.Errorf("search: %+v", got)
	}
}

// The three lists of the discover page: the first page of each, movies and
// series as they are named — a list of movies names none —, nobody else,
// nothing for adults, each with its day.
func TestTheListsOfTheDiscoverPage(t *testing.T) {
	c := testClient(listsServer(t))
	ctx := context.Background()
	trending, err := c.Trending(ctx)
	if err != nil || len(trending) != 2 || trending[0].MediaType != "movie" || trending[0].Date != "2010-09-27" ||
		trending[1].MediaType != "series" || trending[1].Title != "Pioneer One" || trending[1].Date != "2010-06-16" {
		t.Errorf("trending: %+v %v", trending, err)
	}
	if now, err := c.NowPlaying(ctx); err != nil || len(now) != 1 || now[0].MediaType != "movie" || now[0].Title != "HERO" {
		t.Errorf("now playing: %+v %v", now, err)
	}
	soon, err := c.Upcoming(ctx)
	if err != nil || len(soon) != 2 || soon[0].Date != "2099-01-01" || soon[1].Date != "" {
		t.Errorf("upcoming: %+v %v", soon, err)
	}
	if off, err := New("", "en-US").Trending(ctx); off != nil || err != nil {
		t.Errorf("without a key: %v %v", off, err)
	}
}

// A poster is read by its name alone — nothing that reaches anywhere else —,
// from the image address the client is given, and passed on only as a JPEG,
// PNG or WebP of MaxPicture bytes at the most.
func TestAPictureIsAPosterAndNothingElse(t *testing.T) {
	srv := listsServer(t)
	c := testClient(srv)
	c.ImageBase = srv.URL + "/t/p"
	body, kind, err := c.Picture(context.Background(), "sintel.png")
	if err != nil || kind != "image/png" || len(body) == 0 {
		t.Fatalf("a poster: %q %v", kind, err)
	}
	for _, name := range []string{"sintel.jpg", "page.png", "large.png", "another.png", "../sintel.png", "sintel.gif", "a/b.png",
		"https:", "%2e%2e.png", strings.Repeat("a", 65) + ".png", ""} {
		if _, _, err := c.Picture(context.Background(), name); !errors.Is(err, ErrNoPicture) {
			t.Errorf("the picture %q: %v", name, err)
		}
	}
	for address, want := range map[string]string{
		"https://image.tmdb.org/t/p/w342/sintel.jpg":     "sintel.jpg",
		"https://image.tmdb.org/t/p/w342/a_B-9.webp":     "a_B-9.webp",
		"https://image.tmdb.org/t/p/original/sintel.jpg": "",
		"https://image.tmdb.org/t/p/w342/../x.jpg":       "",
		"https://elsewhere.example.org/w342/sintel.jpg":  "",
		"https://image.tmdb.org/t/p/w342/sintel.svg":     "",
		"": "",
	} {
		if got := PosterName(address); got != want {
			t.Errorf("PosterName(%q) = %q, want %q", address, got, want)
		}
	}
}
