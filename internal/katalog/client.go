// Package katalog is acquire's client for the neutral catalog seams: create an
// item from a staged file via katalog-manager's POST /api/ingest (which emits
// discovered → the pipeline) — an episode by its series' identity, a movie with
// its own —, what the library holds of a title by identity via katalog-api's
// holdings, and a best-effort in-library check by title.
package katalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Tokener yields a bearer for service-to-service calls (client-credentials).
type Tokener interface {
	Token(ctx context.Context) (string, error)
	Enabled() bool
}

type Client struct {
	ManagerURL string // katalog-manager (write: /api/ingest)
	KatalogURL string // katalog-api (read: in-library)
	Tokens     Tokener
	HTTP       *http.Client
}

func New(managerURL, katalogURL string, tokens Tokener) *Client {
	return &Client{
		ManagerURL: strings.TrimRight(managerURL, "/"),
		KatalogURL: strings.TrimRight(katalogURL, "/"),
		Tokens:     tokens,
		HTTP:       &http.Client{Timeout: 20 * time.Second},
	}
}

// Identity names a title by the identities it has outside any one library.
// One is enough. The catalog tries them in the order tmdb, tvdb, imdb, and
// the first that finds a title decides (of a series held twice, the one made
// first); a series none finds it makes from them and the title given (ingest
// by identity, ADR-0012). Every id is a string in its source's form: TMDB and
// TVDB ids digits, an IMDb id tt and digits.
type Identity struct {
	TMDB string `json:"tmdb,omitempty"`
	TVDB string `json:"tvdb,omitempty"`
	IMDB string `json:"imdb,omitempty"`
}

// MaxCovered is the most episodes one file may cover in a row: an ingest
// whose episodeEnd reaches further is refused.
const MaxCovered = 10

var (
	digitsRE = regexp.MustCompile(`^[0-9]{1,20}$`)
	imdbRE   = regexp.MustCompile(`^tt[0-9]{1,20}$`)
)

// NewIdentity is the identity of the ids given that are in their source's
// form — an IMDb id with or without its tt — leaving out the others, which
// the catalog would refuse the whole hand-over for. nil when none is.
func NewIdentity(tmdb, tvdb int64, imdb string) *Identity {
	var id Identity
	if tmdb > 0 {
		id.TMDB = strconv.FormatInt(tmdb, 10)
	}
	if tvdb > 0 {
		id.TVDB = strconv.FormatInt(tvdb, 10)
	}
	id.IMDB = IMDbID(imdb)
	if id == (Identity{}) {
		return nil
	}
	return &id
}

// IMDbID is an IMDb title id in the form the catalog takes it (tt and digits,
// lower case), or "" when it is none.
func IMDbID(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if digitsRE.MatchString(v) {
		v = "tt" + v
	}
	if !imdbRE.MatchString(v) {
		return ""
	}
	return v
}

// IngestRequest mirrors katalog-manager's POST /api/ingest body.
type IngestRequest struct {
	Path        string  `json:"path"`
	Type        string  `json:"type"`
	Title       string  `json:"title"`
	Year        *int32  `json:"year,omitempty"`
	Description *string `json:"description,omitempty"`

	// Episode coordinates. katalog REJECTS type=episode without them, and
	// that rejection is deliberate: an episode with a NULL parent becomes a
	// playable, metadata-less orphan named after the show, with no error
	// anywhere in the pipeline. Series names the series by identity, which is
	// what acquire holds; ParentID is the catalog's own id, which acquire
	// never holds. EpisodeEnd is the last episode of one file that covers
	// several in a row.
	Series        *Identity `json:"series,omitempty"`
	ParentID      *string   `json:"parentId,omitempty"`
	SeasonNumber  *int32    `json:"seasonNumber,omitempty"`
	EpisodeNumber *int32    `json:"episodeNumber,omitempty"`
	EpisodeEnd    *int32    `json:"episodeEnd,omitempty"`

	// Identity names a movie, so it arrives matched rather than by title.
	Identity *Identity `json:"identity,omitempty"`

	// Name is the file at Path by its storage's name, volume:/path: given in
	// Path's place to a catalog that takes names, "" for a file that has none.
	Name string `json:"-"`
}

// ByIdentity reports whether the request carries a field of ingest by
// identity, which a catalog without that contract does not take.
func (r IngestRequest) ByIdentity() bool {
	return r.Series != nil || r.EpisodeEnd != nil || r.Identity != nil
}

// IngestResult is the catalog's ids for what it took in: the item, whether it
// made it, the series it linked an episode to, and the items of the episodes
// the file covers after its first (in episode order). NotTakenOver says what
// of the hand-over the item did not take over, and why — a title a scan made
// that keeps a name a person gave it —: the file is in the library all the
// same.
type IngestResult struct {
	ItemID       string   `json:"itemId"`
	Created      bool     `json:"created"`
	SeriesID     string   `json:"seriesId,omitempty"`
	Covered      []string `json:"covered,omitempty"`
	NotTakenOver Words    `json:"notTakenOver,omitempty"`
}

// Words is a text of the catalog's, for people to read. One in a form that is
// no text reads as its JSON: the answer it comes with counts all the same.
type Words string

func (w *Words) UnmarshalJSON(b []byte) error {
	var text *string
	switch {
	case json.Unmarshal(b, &text) != nil:
		*w = Words(b)
	case text != nil:
		*w = Words(*text)
	}
	return nil
}

// IngestError is an answer of the ingest other than 200.
type IngestError struct {
	Code int
	Body string
}

func (e *IngestError) Error() string { return fmt.Sprintf("ingest %d: %s", e.Code, e.Body) }

// Refused reports whether the catalog turned the file down (a 4xx other than
// 429), which asking again does not change; anything else is worth a retry.
func (e *IngestError) Refused() bool {
	return e.Code >= 400 && e.Code < 500 && e.Code != http.StatusTooManyRequests
}

// Holder is the item a 409 names: the library holds that episode or movie
// already, as another item, or the path is that item's. "" when the answer
// names none.
func (e *IngestError) Holder() string {
	if e.Code != http.StatusConflict {
		return ""
	}
	var body struct {
		ItemID string `json:"itemId"`
	}
	if json.Unmarshal([]byte(e.Body), &body) != nil {
		return ""
	}
	return strings.TrimSpace(body.ItemID)
}

// Message is the error the catalog's answer gives, else its body.
func (e *IngestError) Message() string {
	var body struct {
		Error string `json:"error"`
	}
	if json.Unmarshal([]byte(e.Body), &body) == nil && body.Error != "" {
		return body.Error
	}
	return strings.TrimSpace(e.Body)
}

// Unsupported reports whether the refusal is the catalog not taking ingest by
// identity at all: a 422, or the 400 of the catalog from before the contract,
// which ignores series and asks for the catalog id of the parent instead ("an
// episode requires parentId, seasonNumber and episodeNumber"). Such a catalog
// takes the file once it has the contract, so the hand-over waits instead of
// failing.
//
// Not every 400 that names the new fields is one: the catalog with the
// contract refuses a body it cannot read — an id in the wrong form, an
// episodeEnd too far — in their words, and that is a refusal.
func (e *IngestError) Unsupported() bool {
	switch e.Code {
	case http.StatusUnprocessableEntity:
		return true
	case http.StatusBadRequest:
		return strings.Contains(strings.ToLower(e.Message()), "requires parentid")
	}
	return false
}

// RefusesIdentity reports whether a 400 is about a title's own identity
// (identity), which a movie can go without: it is handed over by title then,
// as before the contract.
func (e *IngestError) RefusesIdentity() bool {
	return e.Code == http.StatusBadRequest && strings.Contains(strings.ToLower(e.Message()), "identity")
}

func (c *Client) authHeader(ctx context.Context, req *http.Request) {
	if c.Tokens != nil && c.Tokens.Enabled() {
		if tok, err := c.Tokens.Token(ctx); err == nil && tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
}

// Ingest registers a staged file as a catalog item (item + primary asset +
// discovered event → pipeline). Idempotent on the path server-side. The file
// is given by its name to a catalog that takes names, by its path to any other.
func (c *Client) Ingest(ctx context.Context, in IngestRequest) (IngestResult, error) {
	if c.ManagerURL == "" {
		return IngestResult{}, fmt.Errorf("katalog-manager URL not configured")
	}
	if in.Name != "" {
		takes, err := c.takesNames(ctx)
		var no *UnaskedError
		switch {
		case errors.As(err, &no) && no.signIn():
			return IngestResult{}, &IngestError{Code: no.Status, Body: no.Body}
		case err != nil:
			return IngestResult{}, err
		case takes:
			named := in
			named.Path = in.Name
			res, known, err := c.ingest(ctx, named, Named)
			var ie *IngestError
			if known || !errors.As(err, &ie) || !turnedDown(ie.Code) {
				return res, err
			}
			// Rolled back between the question and this: it takes no name.
		}
	}
	res, _, err := c.ingest(ctx, in)
	return res, err
}

// ingest is one POST /api/ingest. known reports whether the catalog that
// answered takes names.
func (c *Client) ingest(ctx context.Context, in IngestRequest, with ...func(*http.Request)) (res IngestResult, known bool, err error) {
	body, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ManagerURL+"/api/ingest", bytes.NewReader(body))
	if err != nil {
		return IngestResult{}, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	for _, w := range with {
		w(req)
	}
	c.authHeader(ctx, req)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return IngestResult{}, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return IngestResult{}, heard(resp), &IngestError{Code: resp.StatusCode, Body: string(b)}
	}
	var out IngestResult
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return IngestResult{}, heard(resp), err
	}
	return out, heard(resp), nil
}

// Availability is what a library check can honestly report. "I could not tell"
// is a THIRD state, distinct from yes and no: collapsing it into "not in
// library" is why a katalog-api that had been returning HTTP 500 for weeks was
// invisible — the discovery UI simply never flagged anything as owned, which
// looks exactly like an empty library.
type Availability int

const (
	NotInLibrary Availability = iota
	InLibraryYes
	AvailabilityUnknown
)

func (a Availability) String() string {
	switch a {
	case InLibraryYes:
		return "in-library"
	case AvailabilityUnknown:
		return "unknown"
	}
	return "not-in-library"
}

// InLibrary reports whether katalog already holds a title. It answers Unknown
// (with a reason) rather than guessing when the catalog cannot be reached or
// refuses the query, so a broken dependency surfaces instead of silently
// degrading into "you own nothing".
func (c *Client) InLibrary(ctx context.Context, title string) (Availability, error) {
	return c.InLibraryFor(ctx, title, nil)
}

// InLibraryFor is InLibrary as a person with the limit l may be told it
// (limit.go): a title of another library, or over their cap, is not in it.
func (c *Client) InLibraryFor(ctx context.Context, title string, l *Limit) (Availability, error) {
	if l.nothing() {
		return NotInLibrary, nil
	}
	if c.KatalogURL == "" {
		return AvailabilityUnknown, errors.New("katalog url not configured")
	}
	if strings.TrimSpace(title) == "" {
		return NotInLibrary, nil
	}
	q := url.Values{"q": {title}, "limit": {"5"}}
	l.params(q)
	u := c.KatalogURL + "/api/v1/items?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return AvailabilityUnknown, err
	}
	c.authHeader(ctx, req)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return AvailabilityUnknown, fmt.Errorf("katalog search: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return AvailabilityUnknown, fmt.Errorf("katalog search: http %d: %s",
			resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := l.heldTo(resp); err != nil {
		return AvailabilityUnknown, fmt.Errorf("katalog search: %w", err)
	}
	var raw struct {
		Items []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return AvailabilityUnknown, fmt.Errorf("katalog search: decode: %w", err)
	}
	var found []string
	for _, it := range raw.Items {
		if strings.EqualFold(strings.TrimSpace(it.Title), strings.TrimSpace(title)) {
			found = append(found, it.ID)
		}
	}
	switch {
	case len(found) == 0:
		return NotInLibrary, nil
	case l == nil || l.Libraries != nil:
		return InLibraryYes, nil
	}
	// A search held to an age alone says nothing of whether the catalog knew
	// the parameter: what it found is asked about again, of the route that is
	// only there where it does. Without its answer the title reads as one the
	// search did not find, as any other would.
	shown, err := c.Visible(ctx, found, l)
	if err != nil {
		log.Printf("acquire: whether a capped person may be told what a title search found is not known: %v", err)
		return NotInLibrary, nil
	}
	if len(shown) == 0 {
		return NotInLibrary, nil
	}
	return InLibraryYes, nil
}

// videoExts are the container extensions the pipeline can ingest.
var videoExts = map[string]bool{".mkv": true, ".mp4": true, ".m4v": true, ".avi": true, ".mov": true, ".ts": true, ".webm": true}

// IsVideo reports whether a path names a file the pipeline can ingest.
func IsVideo(path string) bool { return videoExts[strings.ToLower(filepath.Ext(path))] }

// ResolveVideo turns a download's reported paths into the single video file to
// ingest: if a path is a file with a video extension, use it; if it's a
// directory, pick the LARGEST video file within (skips samples/extras by size).
// Requires the media NFS mounted into acquire. Returns "" when none found. A
// path or a folder of it that is there and can't be read is an error (Unread):
// the largest file may lie in it. Only a folder of samples or extras is left
// out unread, and only beside a video that is none itself.
func ResolveVideo(paths []string) (string, error) {
	var best string
	var bestSize int64 = -1
	var unread, extras error
	consider := func(p string, size int64) {
		if videoExts[strings.ToLower(filepath.Ext(p))] && size > bestSize {
			best, bestSize = p, size
		}
	}
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			// Path not directly stat-able (e.g. reported by the client but not
			// mounted here) — fall back to extension-only match.
			switch {
			case IsVideo(p):
				if bestSize < 0 {
					best = p
				}
			case unread == nil:
				unread = Unread(err) // a folder, for all that is known
			}
			continue
		}
		if info.IsDir() {
			left, err := WalkFiles(p, consider)
			if unread == nil {
				unread = err
			}
			if extras == nil {
				extras = left
			}
			continue
		}
		consider(p, info.Size())
	}
	if unread == nil && (best == "" || IsExtra(best)) {
		unread = extras // what is looked for may lie there after all
	}
	return best, unread
}

var (
	// sampleRE finds a release's sample by its file name.
	sampleRE = regexp.MustCompile(`(?i)(^|[^a-z])sample([^a-z]|$)`)
	// extrasDirRE finds the folders samples and extras sit in. Only whole
	// folder names: words such as "trailer" are in shows' titles too.
	extrasDirRE = regexp.MustCompile(`(?i)^(samples?|extras?|featurettes?|trailers?|bonus|behind[ ._-]the[ ._-]scenes|deleted[ ._-]scenes)$`)
)

// IsExtra reports whether a video is a sample or an extra, by its name or the
// folder it is in.
func IsExtra(path string) bool {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return sampleRE.MatchString(base) || extrasDirRE.MatchString(filepath.Base(filepath.Dir(path)))
}

// WalkFiles calls each for every file under a download's folder that can be
// seen, with its size. What is there and can't be read — a folder, a file —
// does not end the walk: the first such error is the answer (Unread), and that
// of a folder of samples or extras in it, or of a file in one, apart from the
// others (extras).
func WalkFiles(root string, each func(path string, size int64)) (extras, unread error) {
	keep := func(dir string, err error) {
		of := &unread
		if dir != root && extrasDirRE.MatchString(filepath.Base(dir)) {
			of = &extras
		}
		if *of == nil {
			*of = Unread(err)
		}
	}
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		switch {
		case err != nil:
			keep(p, err)
			return nil
		case d.IsDir():
			return nil
		}
		info, err := d.Info()
		if err != nil {
			keep(filepath.Dir(p), err)
			return nil
		}
		each(p, info.Size())
		return nil
	})
	return extras, unread
}

// Unread is the error of a part of a download that could not be read; nil for
// one that is not there, which holds nothing.
func Unread(err error) error {
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("a part of the download can't be read: %w", err)
}
