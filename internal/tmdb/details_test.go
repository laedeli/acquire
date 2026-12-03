package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// detailsServer answers a movie's and a series' details as TMDB does, the
// parts the page asks for appended, and 404 for anything else.
func detailsServer(t *testing.T, bodies map[string]map[string]any, wantAppend map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := bodies[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status_code":34,"status_message":"The resource you requested could not be found."}`))
			return
		}
		if got := r.URL.Query().Get("append_to_response"); got != wantAppend[r.URL.Path] {
			t.Errorf("%s: append_to_response = %q, want %q", r.URL.Path, got, wantAppend[r.URL.Path])
		}
		if got := r.URL.Query().Get("include_video_language"); got != "en,null" {
			t.Errorf("%s: include_video_language = %q", r.URL.Path, got)
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func castList(n int) []map[string]any {
	out := []map[string]any{}
	for i := 0; i < n; i++ {
		out = append(out, map[string]any{"name": fmt.Sprintf("Player %02d", i+1), "character": fmt.Sprintf("Role %02d", i+1),
			"profile_path": fmt.Sprintf("/p%02d.jpg", i+1), "order": i})
	}
	return out
}

// A movie's page is one call: its facts, the top of its cast, its director,
// its trailer and its certification where the client's language is spoken.
func TestMovieDetailsInOneCall(t *testing.T) {
	srv := detailsServer(t, map[string]map[string]any{
		"/movie/990200": {
			"id": 990200, "title": "Example Lantern Film", "original_title": "Exemple de film", "overview": "A keeper of lanterns walks.",
			"tagline": "Light travels.", "runtime": 118, "release_date": "2025-03-14", "status": "Released",
			"poster_path": "/poster.jpg", "backdrop_path": "/backdrop.jpg", "vote_average": 7.4, "vote_count": 812,
			"genres": []map[string]any{{"id": 18, "name": "Drama"}, {"id": 14, "name": "Fantasy"}, {"id": 18, "name": "Drama"}},
			"credits": map[string]any{"cast": castList(14), "crew": []map[string]any{
				{"name": "Ida Director", "job": "Director"}, {"name": "Otto Writer", "job": "Screenplay"}, {"name": "Ida Director", "job": "Director"},
			}},
			"videos": map[string]any{"results": []map[string]any{
				{"site": "YouTube", "type": "Teaser", "key": "teaserKey01", "official": true},
				{"site": "Vimeo", "type": "Trailer", "key": "vimeo123456", "official": true},
				{"site": "YouTube", "type": "Trailer", "key": "fanTrailer1", "official": false},
				{"site": "YouTube", "type": "Trailer", "key": "officialKey", "official": true},
				{"site": "YouTube", "type": "Trailer", "key": "bad key?&x=", "official": true},
			}},
			"release_dates": map[string]any{"results": []map[string]any{
				{"iso_3166_1": "DE", "release_dates": []map[string]any{{"type": 3, "certification": "12"}}},
				{"iso_3166_1": "US", "release_dates": []map[string]any{
					{"type": 1, "certification": ""}, {"type": 4, "certification": "NR"}, {"type": 3, "certification": "PG-13"},
				}},
			}},
		},
	}, map[string]string{"/movie/990200": "credits,videos,release_dates"})
	c := testClient(srv)
	d, err := c.MovieDetails(context.Background(), 990200)
	if err != nil {
		t.Fatal(err)
	}
	if d.TMDBID != 990200 || d.MediaType != "movie" || d.Title != "Example Lantern Film" || d.OriginalTitle != "Exemple de film" ||
		d.Year != 2025 || d.ReleaseDate != "2025-03-14" || d.Runtime != 118 || d.Status != "Released" || d.Tagline != "Light travels." {
		t.Errorf("facts = %+v", d)
	}
	if strings.Join(d.Genres, ",") != "Drama,Fantasy" {
		t.Errorf("genres = %v", d.Genres)
	}
	if d.PosterURL != "https://image.tmdb.org/t/p/w342/poster.jpg" || d.BackdropURL != "https://image.tmdb.org/t/p/w1280/backdrop.jpg" {
		t.Errorf("images = %q %q", d.PosterURL, d.BackdropURL)
	}
	if len(d.Cast) != CastSize || d.Cast[0].Name != "Player 01" || d.Cast[0].Character != "Role 01" ||
		d.Cast[0].ProfileURL != "https://image.tmdb.org/t/p/w185/p01.jpg" {
		t.Errorf("cast = %+v", d.Cast)
	}
	if strings.Join(d.Directors, ",") != "Ida Director" || len(d.Creators) != 0 {
		t.Errorf("directors = %v, creators = %v", d.Directors, d.Creators)
	}
	if d.TrailerKey != "officialKey" {
		t.Errorf("trailer = %q, want the official trailer", d.TrailerKey)
	}
	if d.Certification != "PG-13" {
		t.Errorf("certification = %q, want the theatrical one in the US", d.Certification)
	}
	if d.VoteAverage != 7.4 || d.VoteCount != 812 || len(d.Seasons) != 0 {
		t.Errorf("votes %v %v, seasons %v", d.VoteAverage, d.VoteCount, d.Seasons)
	}

	// German asks for German videos too, and the German certification.
	de := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("include_video_language"); got != "de,en,null" {
			t.Errorf("include_video_language = %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 990200, "title": "Beispielfilm", "release_dates": map[string]any{"results": []map[string]any{
			{"iso_3166_1": "DE", "release_dates": []map[string]any{{"type": 3, "certification": "12"}}},
			{"iso_3166_1": "US", "release_dates": []map[string]any{{"type": 3, "certification": "PG-13"}}},
		}}})
	}))
	defer de.Close()
	c = testClient(de)
	c.Language = "de-DE"
	if d, err := c.MovieDetails(context.Background(), 990200); err != nil || d.Certification != "12" || d.TrailerKey != "" || d.Cast == nil {
		t.Errorf("in German: %+v %v", d, err)
	}
}

// A series' page is one call too: its seasons — specials among them, for the
// caller to keep or leave —, its creators and networks, an episode's runtime
// (the last episode's when TMDB lists none) and its content rating.
func TestSeriesDetailsInOneCall(t *testing.T) {
	srv := detailsServer(t, map[string]map[string]any{
		"/tv/990300": {
			"id": 990300, "name": "Example Harbour Show", "original_name": "Example Harbour Show", "overview": "Boats, mostly.",
			"first_air_date": "2023-09-01", "last_air_date": "2026-11-20", "status": "Returning Series",
			"episode_run_time": []int{}, "last_episode_to_air": map[string]any{"runtime": 47},
			"number_of_seasons": 3, "number_of_episodes": 26, "poster_path": "/s.jpg", "backdrop_path": "",
			"genres":     []map[string]any{{"id": 18, "name": "Drama"}},
			"created_by": []map[string]any{{"name": "Mara Maker"}, {"name": "Tom Maker"}},
			"networks":   []map[string]any{{"name": "Example Network"}},
			"seasons": []map[string]any{
				{"season_number": 0, "name": "Specials", "episode_count": 2, "air_date": "2024-12-24", "poster_path": nil},
				{"season_number": 1, "name": "Season 1", "episode_count": 10, "air_date": "2023-09-01", "poster_path": "/s1.jpg"},
				{"season_number": 2, "name": "Season 2", "episode_count": 8, "air_date": "2024-09-06", "poster_path": "/s2.jpg"},
				{"season_number": 3, "name": "Season 3", "episode_count": 8, "air_date": "2026-10-02", "poster_path": "/s3.jpg"},
			},
			"credits": map[string]any{"cast": castList(3)},
			"videos":  map[string]any{"results": []map[string]any{{"site": "YouTube", "type": "Teaser", "key": "teaserKey02"}}},
			"content_ratings": map[string]any{"results": []map[string]any{
				{"iso_3166_1": "GB", "rating": "15"}, {"iso_3166_1": "US", "rating": "TV-14"},
			}},
		},
	}, map[string]string{"/tv/990300": "credits,videos,content_ratings"})
	d, err := testClient(srv).SeriesDetails(context.Background(), 990300)
	if err != nil {
		t.Fatal(err)
	}
	if d.MediaType != "series" || d.Title != "Example Harbour Show" || d.OriginalTitle != "" || d.Year != 2023 ||
		d.FirstAirDate != "2023-09-01" || d.LastAirDate != "2026-11-20" || d.Status != "Returning Series" ||
		d.SeasonCount != 3 || d.EpisodeCount != 26 || d.Runtime != 47 || d.BackdropURL != "" {
		t.Errorf("facts = %+v", d)
	}
	if strings.Join(d.Creators, ",") != "Mara Maker,Tom Maker" || strings.Join(d.Networks, ",") != "Example Network" || len(d.Directors) != 0 {
		t.Errorf("creators %v, networks %v, directors %v", d.Creators, d.Networks, d.Directors)
	}
	if d.Certification != "TV-14" || d.TrailerKey != "teaserKey02" || len(d.Cast) != 3 {
		t.Errorf("certification %q, trailer %q, cast %d", d.Certification, d.TrailerKey, len(d.Cast))
	}
	if len(d.Seasons) != 4 || d.Seasons[0].Number != 0 || d.Seasons[0].PosterURL != "" ||
		d.Seasons[1] != (SeasonInfo{Number: 1, Name: "Season 1", EpisodeCount: 10, AirDate: "2023-09-01", PosterURL: "https://image.tmdb.org/t/p/w185/s1.jpg"}) {
		t.Errorf("seasons = %+v", d.Seasons)
	}
}

// A title TMDB does not know is told from TMDB not answering, and nothing is
// asked without a key.
func TestDetailsOfAnUnknownTitle(t *testing.T) {
	srv := detailsServer(t, nil, nil)
	_, err := testClient(srv).MovieDetails(context.Background(), 1)
	var he *HTTPError
	if !errors.As(err, &he) || !he.NotFound() {
		t.Errorf("unknown movie: %v", err)
	}
	if _, err := New("", "").SeriesDetails(context.Background(), 1); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("without a key: %v", err)
	}
}
