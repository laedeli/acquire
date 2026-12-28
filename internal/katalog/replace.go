package katalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Giving a title another file: katalog-manager's GraphQL replaceSource. The
// title keeps its id and everything kept by it — its metadata, artwork,
// subtitles, everyone's progress and ratings —; what described the old file
// goes, and the title is encoded again from the new one. With the library's
// v2 layout the catalog deletes no file then: the old original asked to go is
// superseded, kept where it lies until the title's new version is complete
// and verified, when the catalog's retire job moves it into the library's
// trash.

// replaceTimeout bounds one replaceSource call. It does more than an ingest:
// it reads the new file's quick hash, takes it into the arrivals, and sends
// the re-encode, on a busy network share.
const replaceTimeout = 3 * time.Minute

// The codes of a replaceSource refusal (its GraphQL error's extensions.code).
const (
	// ReplaceNotFound: the catalog has no such title.
	ReplaceNotFound = "NOT_FOUND"
	// ReplaceConflict: the file is another title's, an extra's or an original
	// the library keeps (itemId, extraId), or the arrivals hold a file of its
	// name already.
	ReplaceConflict = "SOURCE_CONFLICT"
	// ReplaceCovered: the title is an episode another episode's file covers,
	// which has no file of its own (itemId names the holder).
	ReplaceCovered = "SOURCE_COVERED"
	// ReplaceCovers: the title's file covers other episodes too (a file of
	// several episodes, itemId naming the title), which the catalog gives no
	// other file.
	ReplaceCovers = "SOURCE_COVERS"
	// ReplaceRefused: anything else the catalog does not take: a path outside
	// its roots, a link, a file a scan takes for no title's, a series, a title
	// of two files.
	ReplaceRefused = "SOURCE_REFUSED"
	// ReplaceBusy: the catalog gives the title no file now, and may later —
	// asked only while the title is idle (ifIdle), a step that reads its
	// original runs or waits for its worker; its original is being retired;
	// its version is placed and its handover not recorded; a file or its
	// settings could not be read; a migration is not in place.
	ReplaceBusy = "SOURCE_BUSY"
	// ReplaceForbidden: acquire's account may not replace a title's file:
	// the catalog's library.replace.clients does not name its client (yet).
	ReplaceForbidden = "FORBIDDEN"
	// ReplaceStorageOther: the title is kept on another storage than the file
	// lies on (its sentence names the folder, StorageOther).
	ReplaceStorageOther = "STORAGE_OTHER"
)

// ReplaceRequest is one replaceSource: the title by its catalog id, the new
// file by its path as the catalog sees it, whether the old file goes once the
// title has the new one, whether the title is encoded again from it, whether
// it is asked only while the title is idle (no step that reads its original
// running, or waiting for its worker), and its key: one asked again with it
// changes nothing and answers what it did (acquire's grab id).
type ReplaceRequest struct {
	ItemID        string
	Path          string
	DeleteOldFile bool
	Reencode      bool
	IfIdle        bool
	Key           string
	// Name is the file at Path by its storage's name, volume:/path: given in
	// Path's place to a catalog that takes names, "" for a file that has none.
	Name string
}

// Reencode is what encoding the title again from its new file did, as the
// catalog's reencodeItem answers.
type Reencode struct {
	Titles    int    `json:"titles"`
	Reencoded int    `json:"reencoded"`
	Busy      int    `json:"busy"`
	NotSent   int    `json:"notSent"`
	Message   string `json:"message"`
}

// ReplaceResult is what a replaceSource did: the title, the file it had and
// the one it has now (the same, and Replaced false, when the path was its
// file already), whether the old file was deleted (the legacy layout) or is
// superseded (the v2 layout: kept until the title's new version is verified,
// then retired through the library's trash), whether it was asked with a key
// a replace was asked with already (Repeated: nothing changed, the answer is
// what that one did, and FileState what became of its file since), and the
// re-encode.
type ReplaceResult struct {
	ItemID            string `json:"itemId"`
	OldPath           string `json:"oldPath"`
	Path              string `json:"path"`
	Replaced          bool   `json:"replaced"`
	OldFileDeleted    bool   `json:"oldFileDeleted"`
	OldFileSuperseded bool   `json:"oldFileSuperseded"`
	Repeated          bool   `json:"repeated"`
	// FileState is, of a repeated answer, what became of the file the
	// replace gave the title since: present (at Path), superseded (another
	// file took its place, kept at Path until it is retired), retiring,
	// deleted (retired through the library's trash; Path is empty) or
	// removed. "" for an answer that is not repeated.
	FileState   string    `json:"fileState"`
	OldSidecars int       `json:"oldSidecars"`
	Reencode    *Reencode `json:"reencode"`
	Message     string    `json:"message"`
}

// ReplaceError is a replaceSource that did not happen: refused with a code,
// a GraphQL error without one, or an answer that is no GraphQL answer
// (Status, its HTTP status). Nothing changed in the catalog for any of them —
// it refuses before it changes anything, and a failure inside its
// transaction undoes it.
type ReplaceError struct {
	Code    string
	Message string
	ItemID  string // SOURCE_CONFLICT: the title in the way
	ExtraID string // SOURCE_CONFLICT: the extra in the way
	Status  int    // the HTTP status of an answer that is no GraphQL answer; 0 otherwise
}

func (e *ReplaceError) Error() string {
	switch {
	case e.Status != 0:
		return fmt.Sprintf("replaceSource %d: %s", e.Status, e.Message)
	case e.Code != "":
		return e.Code + ": " + e.Message
	}
	return e.Message
}

// Refused reports whether the catalog turned this replace down for good: no
// such title, an episode with no file of its own, a file of several episodes,
// a file in the way or one it does not take. Asking again with the same file
// changes nothing.
func (e *ReplaceError) Refused() bool {
	switch e.Code {
	case ReplaceNotFound, ReplaceConflict, ReplaceCovered, ReplaceCovers, ReplaceRefused:
		return true
	}
	return false
}

// Waits reports whether the replace may be taken later as it is: the title
// is busy, acquire's account may not replace files yet, or the catalog does
// not know replaceSource as acquire asks it (a GraphQL validation error, a
// route it does not have, a sign-in it refuses) — a catalog from before
// acquire's account could ask it.
func (e *ReplaceError) Waits() bool {
	switch {
	case e.Code == ReplaceBusy, e.Code == ReplaceForbidden:
		return true
	case e.Status == http.StatusUnauthorized, e.Status == http.StatusForbidden, e.Status == http.StatusNotFound,
		e.Status == http.StatusMethodNotAllowed:
		return true
	case e.Code == "" && e.Status == 0:
		m := strings.ToLower(e.Message)
		return strings.Contains(m, "unknown argument") || strings.Contains(m, "cannot query field") ||
			strings.Contains(m, "feature not configured")
	}
	return false
}

const replaceMutation = `mutation($item: ID!, $path: String!, $delete: Boolean, $reencode: Boolean, $idle: Boolean, $key: String) {
  replaceSource(itemId: $item, path: $path, deleteOldFile: $delete, reencode: $reencode, ifIdle: $idle, key: $key) {
    itemId oldPath path replaced oldFileDeleted oldFileSuperseded repeated fileState oldSidecars
    reencode { titles reencoded busy notSent message }
    message
  }
}`

const replaceDoneQuery = `query($item: ID!, $key: String!) {
  replaceSourceDone(itemId: $item, key: $key) {
    itemId oldPath path replaced oldFileDeleted oldFileSuperseded repeated fileState oldSidecars
    message
  }
}`

// ReplaceSource gives the catalog's item another file (katalog-manager's
// GraphQL replaceSource, at /query), with acquire's service account. A
// refusal, and any answer that says the replace did not happen, is a
// *ReplaceError; an error of any other kind (the catalog out of reach, the
// connection lost before its answer) says nothing of whether it happened. The
// file is given by its name to a catalog that takes names, and its answer
// then names the files; by its path to any other.
func (c *Client) ReplaceSource(ctx context.Context, in ReplaceRequest) (ReplaceResult, error) {
	res, err := c.replaceSource(ctx, in)
	if err != nil {
		return ReplaceResult{}, err
	}
	if res == nil {
		return ReplaceResult{}, fmt.Errorf("replaceSource answered neither a result nor an error")
	}
	return *res, nil
}

func (c *Client) replaceSource(ctx context.Context, in ReplaceRequest) (*ReplaceResult, error) {
	vars := func(path string) map[string]any {
		return map[string]any{
			"item": in.ItemID, "path": path, "delete": in.DeleteOldFile, "reencode": in.Reencode, "idle": in.IfIdle, "key": in.Key,
		}
	}
	if in.Name != "" && c.ManagerURL != "" {
		takes, err := c.takesNames(ctx)
		var no *UnaskedError
		switch {
		case errors.As(err, &no) && no.signIn():
			return nil, &ReplaceError{Status: no.Status, Message: no.Body}
		case err != nil:
			return nil, err
		case takes:
			res, known, err := c.askReplace(ctx, "replaceSource", replaceMutation, vars(in.Name), Named)
			var re *ReplaceError
			if known || !errors.As(err, &re) || re.Status != 0 {
				return res, err
			}
			// Rolled back between the question and this: it takes no name,
			// and it changed nothing.
		}
	}
	res, _, err := c.askReplace(ctx, "replaceSource", replaceMutation, vars(in.Path))
	return res, err
}

// ReplaceSourceDone asks the catalog, changing nothing, what the replace of
// the item asked with key did (katalog-manager's GraphQL replaceSourceDone):
// its answer as replaceSource asked again with the key gives it (Repeated),
// or nil when no replace of the item was asked with it. Its errors are
// ReplaceSource's: a *ReplaceError when the catalog answered one, any other
// when it could not be asked. with may ask for the answer's files by their
// names (Named).
func (c *Client) ReplaceSourceDone(ctx context.Context, itemID, key string, with ...func(*http.Request)) (*ReplaceResult, error) {
	res, _, err := c.askReplace(ctx, "replaceSourceDone", replaceDoneQuery, map[string]any{"item": itemID, "key": key}, with...)
	return res, err
}

// askReplace asks the catalog's GraphQL field of a replace, query with vars:
// its answer, nil when it answered null. known reports whether the catalog
// that answered takes names.
func (c *Client) askReplace(ctx context.Context, field, query string, vars map[string]any,
	with ...func(*http.Request)) (res *ReplaceResult, known bool, err error) {
	if c.ManagerURL == "" {
		return nil, false, fmt.Errorf("katalog-manager URL not configured")
	}
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return nil, false, err
	}
	ctx, cancel := context.WithTimeout(ctx, replaceTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ManagerURL+"/query", bytes.NewReader(body))
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	for _, w := range with {
		w(req)
	}
	c.authHeader(ctx, req)
	hc := http.Client{Timeout: replaceTimeout}
	if c.HTTP != nil {
		hc.Transport = c.HTTP.Transport
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	known = heard(resp)
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, known, err
	}
	if resp.StatusCode != http.StatusOK {
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed:
			return nil, known, &ReplaceError{Status: resp.StatusCode, Message: clipBody(raw)}
		}
		// A gateway's 502, a 503 of a restart: whether it happened is not said.
		return nil, known, fmt.Errorf("%s %d: %s", field, resp.StatusCode, clipBody(raw))
	}
	var out struct {
		Data   map[string]*ReplaceResult `json:"data"`
		Errors []struct {
			Message    string         `json:"message"`
			Extensions map[string]any `json:"extensions"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, known, fmt.Errorf("%s: the answer is no GraphQL answer: %w", field, err)
	}
	if len(out.Errors) > 0 {
		e := out.Errors[0]
		str := func(k string) string { s, _ := e.Extensions[k].(string); return s }
		return nil, known, &ReplaceError{Code: str("code"), Message: e.Message, ItemID: str("itemId"), ExtraID: str("extraId")}
	}
	if _, ok := out.Data[field]; !ok {
		return nil, known, fmt.Errorf("%s answered neither a result nor an error: %s", field, clipBody(raw))
	}
	return out.Data[field], known, nil
}

// clipBody is an answer's body for an error, its first 300 bytes.
func clipBody(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
