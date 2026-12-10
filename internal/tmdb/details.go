package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Details is a title as its page in the console shows it: what TMDB says of a
// movie or a series in one call, with its credits, its videos, its
// certifications and the titles TMDB recommends with it and finds alike
// appended. Images are addresses on TMDB's image CDN, at the
// sizes the page draws them, as a discovery hit's poster is.
type Details struct {
	TMDBID int64 `json:"tmdbId"`
	// MediaType is movie or series, as a discovery hit says it.
	MediaType     string   `json:"mediaType"`
	Title         string   `json:"title"`
	OriginalTitle string   `json:"originalTitle,omitempty"`
	Year          int      `json:"year"`
	Overview      string   `json:"overview"`
	Tagline       string   `json:"tagline,omitempty"`
	Genres        []string `json:"genres"`
	// Runtime is a movie's minutes, or a series' episode's.
	Runtime int `json:"runtime,omitempty"`
	// ReleaseDate is a movie's primary release; FirstAirDate and LastAirDate
	// a series' (2006-01-02).
	ReleaseDate  string `json:"releaseDate,omitempty"`
	FirstAirDate string `json:"firstAirDate,omitempty"`
	LastAirDate  string `json:"lastAirDate,omitempty"`
	// Status is TMDB's word: Released, In Production …; Returning Series,
	// Ended, Canceled ….
	Status string `json:"status,omitempty"`
	// Certification is the age rating in the country of the client's
	// language (en-US: US), else in the United States; "" when TMDB lists
	// none there.
	Certification string  `json:"certification,omitempty"`
	PosterURL     string  `json:"posterUrl"`
	BackdropURL   string  `json:"backdropUrl"`
	VoteAverage   float64 `json:"voteAverage"`
	VoteCount     int     `json:"voteCount"`
	// Cast is the top of the billing, at most CastSize.
	Cast      []CastMember `json:"cast"`
	Directors []string     `json:"directors,omitempty"`
	Creators  []string     `json:"creators,omitempty"`
	// Of a series: its networks, how many seasons and episodes TMDB lists,
	// and its seasons, specials (season 0) among them.
	Networks     []string     `json:"networks,omitempty"`
	SeasonCount  int          `json:"seasonCount,omitempty"`
	EpisodeCount int          `json:"episodeCount,omitempty"`
	Seasons      []SeasonInfo `json:"seasons,omitempty"`
	// TrailerKey is the YouTube video of its trailer (or teaser), "" when
	// TMDB lists none.
	TrailerKey string `json:"trailerKey,omitempty"`
	// Recommendations and Similar are the titles TMDB recommends to someone
	// who liked this one, and the titles it finds alike, at most RelatedSize
	// of each, in TMDB's order.
	Recommendations []RelatedTitle `json:"recommendations"`
	Similar         []RelatedTitle `json:"similar"`
}

// RelatedTitle is a title a title's page points to: what a discovery hit's
// card shows of it, and what opens its own page.
type RelatedTitle struct {
	TMDBID int64 `json:"tmdbId"`
	// MediaType is movie or series, as a discovery hit says it.
	MediaType string `json:"mediaType"`
	Title     string `json:"title"`
	Year      int    `json:"year"`
	// PosterURL is at a discovery hit's size; "" when TMDB has none.
	PosterURL string `json:"posterUrl"`
}

// RelatedSize is how many recommended and similar titles a title's details
// carry of each: TMDB's first page.
const RelatedSize = 20

// CastMember is one of a title's cast.
type CastMember struct {
	Name       string `json:"name"`
	Character  string `json:"character,omitempty"`
	ProfileURL string `json:"profileUrl,omitempty"`
}

// SeasonInfo is one season as a series' details list it.
type SeasonInfo struct {
	Number       int    `json:"number"`
	Name         string `json:"name"`
	EpisodeCount int    `json:"episodeCount"`
	AirDate      string `json:"airDate,omitempty"`
	PosterURL    string `json:"posterUrl,omitempty"`
}

// CastSize is how many of the cast a title's details carry.
const CastSize = 10

// The sizes a title's page draws TMDB's images at: posters as the discovery
// cards do, cast photos and season posters small, the backdrop no wider than
// w1280.
const (
	posterSize   = "w342"
	backdropSize = "w1280"
	profileSize  = "w185"
	seasonSize   = "w185"
)

// imageURL is an image of TMDB's at a size; "" for no image.
func imageURL(size, path string) string {
	path = strings.TrimSpace(path)
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#\\ ") {
		return ""
	}
	return imageRoot + size + path
}

// youTubeKey is what a YouTube video's id looks like: nothing else becomes a
// link.
var youTubeKey = regexp.MustCompile(`^[A-Za-z0-9_-]{6,20}$`)

// rawCredits and rawVideos are the appended credits and videos of either kind.
type rawCredits struct {
	Cast []struct {
		Name        string `json:"name"`
		Character   string `json:"character"`
		ProfilePath string `json:"profile_path"`
		Order       int    `json:"order"`
	} `json:"cast"`
	Crew []struct {
		Name string `json:"name"`
		Job  string `json:"job"`
	} `json:"crew"`
}

type rawVideos struct {
	Results []struct {
		Site     string `json:"site"`
		Type     string `json:"type"`
		Key      string `json:"key"`
		Official bool   `json:"official"`
	} `json:"results"`
}

type rawGenre struct {
	Name string `json:"name"`
}

// rawRelated is an appended list of titles, recommendations or similar:
// movies of a movie, series of a series; media_type is there in some lists
// and not in others.
type rawRelated struct {
	Results []struct {
		ID           int64  `json:"id"`
		MediaType    string `json:"media_type"`
		Title        string `json:"title"`
		Name         string `json:"name"`
		ReleaseDate  string `json:"release_date"`
		FirstAirDate string `json:"first_air_date"`
		PosterPath   string `json:"poster_path"`
		Adult        bool   `json:"adult"`
	} `json:"results"`
}

// MovieDetails reads a movie's page: one call, with its credits, videos,
// release dates (which carry its certifications), recommendations and
// similar movies appended.
func (c *Client) MovieDetails(ctx context.Context, tmdbID int64) (Details, error) {
	var out Details
	if !c.Enabled() {
		return out, ErrNotConfigured
	}
	body, err := c.get(ctx, "/movie/"+strconv.FormatInt(tmdbID, 10), c.detailsQuery("credits,videos,release_dates,recommendations,similar"))
	if err != nil {
		return out, err
	}
	var raw struct {
		ID            int64      `json:"id"`
		Title         string     `json:"title"`
		OriginalTitle string     `json:"original_title"`
		Overview      string     `json:"overview"`
		Tagline       string     `json:"tagline"`
		Genres        []rawGenre `json:"genres"`
		Runtime       int        `json:"runtime"`
		ReleaseDate   string     `json:"release_date"`
		Status        string     `json:"status"`
		PosterPath    string     `json:"poster_path"`
		BackdropPath  string     `json:"backdrop_path"`
		VoteAverage   float64    `json:"vote_average"`
		VoteCount     int        `json:"vote_count"`
		Credits       rawCredits `json:"credits"`
		Videos        rawVideos  `json:"videos"`
		ReleaseDates  struct {
			Results []struct {
				Country string `json:"iso_3166_1"`
				Dates   []struct {
					Type          int    `json:"type"`
					Certification string `json:"certification"`
				} `json:"release_dates"`
			} `json:"results"`
		} `json:"release_dates"`
		Recommendations rawRelated `json:"recommendations"`
		Similar         rawRelated `json:"similar"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return out, fmt.Errorf("tmdb movie/%d: decode: %w", tmdbID, err)
	}
	out = Details{
		TMDBID: raw.ID, MediaType: "movie", Title: strings.TrimSpace(raw.Title), Overview: strings.TrimSpace(raw.Overview),
		Tagline: strings.TrimSpace(raw.Tagline), Runtime: max(raw.Runtime, 0), ReleaseDate: dateText(raw.ReleaseDate),
		Status: strings.TrimSpace(raw.Status), PosterURL: imageURL(posterSize, raw.PosterPath),
		BackdropURL: imageURL(backdropSize, raw.BackdropPath), VoteAverage: raw.VoteAverage, VoteCount: raw.VoteCount,
	}
	out.Year = yearOf(out.ReleaseDate)
	if o := strings.TrimSpace(raw.OriginalTitle); o != out.Title {
		out.OriginalTitle = o
	}
	out.Genres = genreNames(raw.Genres)
	out.Cast = castOf(raw.Credits)
	for _, p := range raw.Credits.Crew {
		if p.Job == "Director" {
			out.Directors = appendOnce(out.Directors, p.Name)
		}
	}
	out.TrailerKey = trailerOf(raw.Videos)
	out.Recommendations = relatedOf(raw.Recommendations, "movie", out.TMDBID)
	out.Similar = relatedOf(raw.Similar, "movie", out.TMDBID)
	// A movie's certification is its theatrical release's in the country,
	// else any of its releases' there.
	certs := map[string]string{}
	for _, r := range raw.ReleaseDates.Results {
		best := ""
		for _, d := range r.Dates {
			cert := strings.TrimSpace(d.Certification)
			if cert == "" {
				continue
			}
			if best == "" || d.Type == ReleaseTheatrical {
				best = cert
			}
		}
		if best != "" {
			certs[strings.ToUpper(r.Country)] = best
		}
	}
	out.Certification = c.certification(certs)
	return out, nil
}

// SeriesDetails reads a series' page: one call, with its credits, videos,
// content ratings, recommendations and similar series appended. Its seasons
// are the ones TMDB lists, specials (season 0) among them: which of them a
// page shows is its caller's to say.
func (c *Client) SeriesDetails(ctx context.Context, tmdbID int64) (Details, error) {
	var out Details
	if !c.Enabled() {
		return out, ErrNotConfigured
	}
	body, err := c.get(ctx, "/tv/"+strconv.FormatInt(tmdbID, 10), c.detailsQuery("credits,videos,content_ratings,recommendations,similar"))
	if err != nil {
		return out, err
	}
	var raw struct {
		ID               int64      `json:"id"`
		Name             string     `json:"name"`
		OriginalName     string     `json:"original_name"`
		Overview         string     `json:"overview"`
		Tagline          string     `json:"tagline"`
		Genres           []rawGenre `json:"genres"`
		EpisodeRunTime   []int      `json:"episode_run_time"`
		FirstAirDate     string     `json:"first_air_date"`
		LastAirDate      string     `json:"last_air_date"`
		Status           string     `json:"status"`
		PosterPath       string     `json:"poster_path"`
		BackdropPath     string     `json:"backdrop_path"`
		VoteAverage      float64    `json:"vote_average"`
		VoteCount        int        `json:"vote_count"`
		NumberOfSeasons  int        `json:"number_of_seasons"`
		NumberOfEpisodes int        `json:"number_of_episodes"`
		LastEpisode      *struct {
			Runtime int `json:"runtime"`
		} `json:"last_episode_to_air"`
		CreatedBy []struct {
			Name string `json:"name"`
		} `json:"created_by"`
		Networks []struct {
			Name string `json:"name"`
		} `json:"networks"`
		Seasons []struct {
			SeasonNumber int    `json:"season_number"`
			Name         string `json:"name"`
			EpisodeCount int    `json:"episode_count"`
			AirDate      string `json:"air_date"`
			PosterPath   string `json:"poster_path"`
		} `json:"seasons"`
		Credits        rawCredits `json:"credits"`
		Videos         rawVideos  `json:"videos"`
		ContentRatings struct {
			Results []struct {
				Country string `json:"iso_3166_1"`
				Rating  string `json:"rating"`
			} `json:"results"`
		} `json:"content_ratings"`
		Recommendations rawRelated `json:"recommendations"`
		Similar         rawRelated `json:"similar"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return out, fmt.Errorf("tmdb tv/%d: decode: %w", tmdbID, err)
	}
	out = Details{
		TMDBID: raw.ID, MediaType: "series", Title: strings.TrimSpace(raw.Name), Overview: strings.TrimSpace(raw.Overview),
		Tagline: strings.TrimSpace(raw.Tagline), FirstAirDate: dateText(raw.FirstAirDate), LastAirDate: dateText(raw.LastAirDate),
		Status: strings.TrimSpace(raw.Status), PosterURL: imageURL(posterSize, raw.PosterPath),
		BackdropURL: imageURL(backdropSize, raw.BackdropPath), VoteAverage: raw.VoteAverage, VoteCount: raw.VoteCount,
		SeasonCount: max(raw.NumberOfSeasons, 0), EpisodeCount: max(raw.NumberOfEpisodes, 0),
	}
	out.Year = yearOf(out.FirstAirDate)
	if o := strings.TrimSpace(raw.OriginalName); o != out.Title {
		out.OriginalTitle = o
	}
	out.Genres = genreNames(raw.Genres)
	// TMDB stopped filling a series' episode run time for many; the last
	// episode's says it then.
	for _, m := range raw.EpisodeRunTime {
		if m > 0 {
			out.Runtime = m
			break
		}
	}
	if out.Runtime == 0 && raw.LastEpisode != nil && raw.LastEpisode.Runtime > 0 {
		out.Runtime = raw.LastEpisode.Runtime
	}
	for _, p := range raw.CreatedBy {
		out.Creators = appendOnce(out.Creators, p.Name)
	}
	for _, n := range raw.Networks {
		out.Networks = appendOnce(out.Networks, n.Name)
	}
	for _, s := range raw.Seasons {
		if s.SeasonNumber < 0 {
			continue
		}
		out.Seasons = append(out.Seasons, SeasonInfo{Number: s.SeasonNumber, Name: strings.TrimSpace(s.Name),
			EpisodeCount: max(s.EpisodeCount, 0), AirDate: dateText(s.AirDate), PosterURL: imageURL(seasonSize, s.PosterPath)})
	}
	out.Cast = castOf(raw.Credits)
	out.TrailerKey = trailerOf(raw.Videos)
	out.Recommendations = relatedOf(raw.Recommendations, "tv", out.TMDBID)
	out.Similar = relatedOf(raw.Similar, "tv", out.TMDBID)
	certs := map[string]string{}
	for _, r := range raw.ContentRatings.Results {
		if rating := strings.TrimSpace(r.Rating); rating != "" {
			certs[strings.ToUpper(r.Country)] = rating
		}
	}
	out.Certification = c.certification(certs)
	return out, nil
}

// ErrNotConfigured: acquire has no TMDB key.
var ErrNotConfigured = errors.New("tmdb not configured")

// detailsQuery asks for a title's details with the parts named appended, and
// for its videos in the client's language, in English and in none (most
// trailers are listed in one of those).
func (c *Client) detailsQuery(appendParts string) url.Values {
	langs := []string{}
	if l, _, _ := strings.Cut(c.Language, "-"); l != "" && !strings.EqualFold(l, "en") {
		langs = append(langs, strings.ToLower(l))
	}
	langs = append(langs, "en", "null")
	return url.Values{"append_to_response": {appendParts}, "include_video_language": {strings.Join(langs, ",")}}
}

// certification is the rating of the client's language's country (en-US: US),
// else the United States'; "" when neither has one.
func (c *Client) certification(byCountry map[string]string) string {
	if _, region, ok := strings.Cut(c.Language, "-"); ok {
		if cert := byCountry[strings.ToUpper(region)]; cert != "" {
			return cert
		}
	}
	return byCountry["US"]
}

func castOf(cr rawCredits) []CastMember {
	out := []CastMember{}
	for _, p := range cr.Cast {
		if len(out) == CastSize {
			break
		}
		name := strings.TrimSpace(p.Name)
		if name == "" {
			continue
		}
		out = append(out, CastMember{Name: name, Character: strings.TrimSpace(p.Character), ProfileURL: imageURL(profileSize, p.ProfilePath)})
	}
	return out
}

// relatedOf is an appended list of titles as a page's cards show them, in
// TMDB's order, RelatedSize at the most. kind (movie or tv) is the page's
// own, and an entry's where it does not name its own. An entry without an id
// or a title, one TMDB marks adult, one of any other kind, the page's own
// title and one listed twice are left out.
func relatedOf(in rawRelated, kind string, self int64) []RelatedTitle {
	out := []RelatedTitle{}
	for _, t := range listedOf(in, kind, self) {
		out = append(out, t.RelatedTitle)
	}
	return out
}

// listedOf is relatedOf with the day each title comes out or came out.
func listedOf(in rawRelated, kind string, self int64) []ListTitle {
	out := []ListTitle{}
	seen := map[string]bool{}
	for _, r := range in.Results {
		if len(out) == RelatedSize {
			break
		}
		mt := strings.ToLower(strings.TrimSpace(r.MediaType))
		if mt == "" {
			mt = kind
		}
		title, date, mediaType := r.Title, r.ReleaseDate, "movie"
		switch mt {
		case "movie":
		case "tv":
			title, date, mediaType = r.Name, r.FirstAirDate, "series"
		default:
			continue
		}
		title = strings.TrimSpace(title)
		key := mt + ":" + strconv.FormatInt(r.ID, 10)
		if r.ID <= 0 || title == "" || r.Adult || seen[key] || (mt == kind && r.ID == self) {
			continue
		}
		seen[key] = true
		out = append(out, ListTitle{RelatedTitle: RelatedTitle{TMDBID: r.ID, MediaType: mediaType, Title: title,
			Year: yearOf(dateText(date)), PosterURL: imageURL(posterSize, r.PosterPath)}, Date: dateText(date)})
	}
	return out
}

// trailerOf is the YouTube key of a title's trailer: an official trailer
// first, then any trailer, then a teaser.
func trailerOf(v rawVideos) string {
	rank := func(typ string, official bool) int {
		switch {
		case typ == "Trailer" && official:
			return 3
		case typ == "Trailer":
			return 2
		case typ == "Teaser":
			return 1
		}
		return 0
	}
	key, best := "", 0
	for _, r := range v.Results {
		if !strings.EqualFold(r.Site, "YouTube") || !youTubeKey.MatchString(r.Key) {
			continue
		}
		if n := rank(r.Type, r.Official); n > best {
			key, best = r.Key, n
		}
	}
	return key
}

func genreNames(in []rawGenre) []string {
	out := []string{}
	for _, g := range in {
		out = appendOnce(out, g.Name)
	}
	return out
}

func appendOnce(list []string, s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return list
	}
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}

// dateText is one of TMDB's dates as it is (2006-01-02), "" when it names
// none or another form.
func dateText(s string) string {
	if d := date(s); d != nil {
		return d.Format("2006-01-02")
	}
	return ""
}
