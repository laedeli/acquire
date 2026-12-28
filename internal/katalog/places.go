package katalog

// Where a file is to be kept: a catalog that keeps titles on several storages
// (the platform's ADR-0028) is asked with katalog-manager's GraphQL takePlace
// before the file is put anywhere. A catalog from before has no takePlace
// (ErrNoTakePlace), and a file goes where it always did.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// The values of takePlace's arguments and answer, as the catalog's words
// write them; GraphQL names them in capitals, as an enum.
const (
	// The kind of a file of a title the catalog does not hold yet.
	PlaceMovie   = "movie"
	PlaceEpisode = "episode"
	// What the file is for.
	PlaceNew     = "new"
	PlaceReplace = "replace"
	// Why a file waits.
	WaitNoRoom = "no-room"
	WaitAway   = "storage-away"
)

// PlaceNotFound is the code of takePlace for an item, or a place to renew,
// the catalog does not have.
const PlaceNotFound = "NOT_FOUND"

// ErrNoTakePlace: the catalog has no takePlace.
var ErrNoTakePlace = errors.New("the catalog has no takePlace")

// PlaceRequest is one takePlace: what the file is — the Kind of a new title,
// or the catalog's ItemID of a title it holds —, what it is for, how large it
// is, and, with Renew, the id of a place taken before.
type PlaceRequest struct {
	Kind   string
	ItemID string
	Use    string
	Bytes  int64
	Renew  string
	// Names asks a catalog that takes names for the folder's name too.
	Names bool
}

// Place is takePlace's answer: the place's id, the storage's name and the
// folder the file goes to; or Waits, WaitNoRoom or WaitAway. Folder is the
// folder as the catalog sees it; FolderName, asked for and where it lies on a
// volume, is its name, volume:/path.
type Place struct {
	ID         string
	Storage    string
	Folder     string
	FolderName string
	Waits      string
}

// errNoFolderName: the catalog has a takePlace that names no folder.
var errNoFolderName = errors.New("the catalog has no folderName")

// PlaceError is a takePlace the catalog answered with an error, or an answer
// that is none (Status, its HTTP status).
type PlaceError struct {
	Code    string
	Message string
	Status  int
}

func (e *PlaceError) Error() string {
	switch {
	case e.Status != 0:
		return fmt.Sprintf("takePlace %d: %s", e.Status, e.Message)
	case e.Code != "":
		return "takePlace: " + e.Code + ": " + e.Message
	}
	return "takePlace: " + e.Message
}

// mutation is the request. Its arguments are written into it, so that it
// names no type of the catalog's schema. bytes is a Float there, written with
// a point: a whole number over 2147483647 is none to GraphQL. named asks for
// the folder's name beside the folder.
func (r PlaceRequest) mutation(named bool) string {
	quoted := func(v string) string { b, _ := json.Marshal(v); return string(b) }
	enum := func(v string) string { return strings.ToUpper(strings.ReplaceAll(v, "-", "_")) }
	var args []string
	if r.ItemID != "" {
		args = append(args, "itemId: "+quoted(r.ItemID))
	} else if r.Kind != "" {
		args = append(args, "kind: "+enum(r.Kind))
	}
	args = append(args, "use: "+enum(r.Use), fmt.Sprintf("bytes: %d.0", r.Bytes))
	if r.Renew != "" {
		args = append(args, "renew: "+quoted(r.Renew))
	}
	fields := "id storage folder waits"
	if named {
		fields = "id storage folder folderName waits"
	}
	return "mutation { takePlace(" + strings.Join(args, ", ") + ") { " + fields + " } }"
}

// TakePlace asks the catalog where a file goes and has the room for it
// promised (katalog-manager's GraphQL takePlace, at /query).
func (c *Client) TakePlace(ctx context.Context, in PlaceRequest) (Place, error) {
	if c == nil || c.ManagerURL == "" {
		return Place{}, ErrNoTakePlace
	}
	if in.Names {
		takes, err := c.takesNames(ctx)
		if err != nil {
			return Place{}, err
		}
		if takes {
			got, err := c.takePlace(ctx, in.mutation(true))
			if !errors.Is(err, errNoFolderName) {
				return got, err
			}
		}
	}
	return c.takePlace(ctx, in.mutation(false))
}

// takePlace is one takePlace, mutation.
func (c *Client) takePlace(ctx context.Context, mutation string) (Place, error) {
	body, err := json.Marshal(map[string]any{"query": mutation})
	if err != nil {
		return Place{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ManagerURL+"/query", bytes.NewReader(body))
	if err != nil {
		return Place{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	c.authHeader(ctx, req)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Place{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		return Place{}, ErrNoTakePlace
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return Place{}, err
	}
	var out struct {
		Data struct {
			TakePlace *struct {
				ID         *string `json:"id"`
				Storage    *string `json:"storage"`
				Folder     *string `json:"folder"`
				FolderName *string `json:"folderName"`
				Waits      *string `json:"waits"`
			} `json:"takePlace"`
		} `json:"data"`
		Errors []struct {
			Message    string         `json:"message"`
			Extensions map[string]any `json:"extensions"`
		} `json:"errors"`
	}
	// A query the catalog's schema does not allow is answered with a status
	// of its own (422) and the errors all the same.
	decoded := json.Unmarshal(raw, &out) == nil
	if decoded && len(out.Errors) > 0 {
		e := out.Errors[0]
		if strings.Contains(e.Message, `Cannot query field "takePlace"`) {
			return Place{}, ErrNoTakePlace
		}
		if strings.Contains(e.Message, `Cannot query field "folderName"`) {
			return Place{}, errNoFolderName
		}
		code, _ := e.Extensions["code"].(string)
		return Place{}, &PlaceError{Code: code, Message: e.Message}
	}
	p := out.Data.TakePlace
	if resp.StatusCode != http.StatusOK || !decoded || p == nil {
		return Place{}, &PlaceError{Status: resp.StatusCode, Message: clipBody(raw)}
	}
	str := func(v *string) string {
		if v == nil {
			return ""
		}
		return strings.TrimSpace(*v)
	}
	got := Place{ID: str(p.ID), Storage: str(p.Storage), Folder: str(p.Folder),
		Waits: strings.ToLower(strings.ReplaceAll(str(p.Waits), "_", "-"))}
	if p.FolderName != nil {
		got.FolderName = *p.FolderName // as it is: a name is not trimmed
	}
	if got.Waits == "" && got.Folder == "" {
		return Place{}, &PlaceError{Message: "the answer names no folder and nothing to wait for"}
	}
	return got, nil
}

// The catalog's sentences of a file it does not take for where it lies, or
// for the storage it would go to.
var (
	storageOtherRE = regexp.MustCompile(`kept on the storage “([^”]*)”\. Put the file into its folder “([^”]+)”\.`)
	storageAwayRE  = regexp.MustCompile(`The storage “([^”]*)” is away\.`)
	storageFullRE  = regexp.MustCompile(`The storage “([^”]*)” has no room for this title\.`)
)

// StorageOther reads the catalog's sentence of STORAGE_OTHER: the title is
// kept on another storage, and the file belongs in that folder.
func StorageOther(message string) (storage, folder string, ok bool) {
	m := storageOtherRE.FindStringSubmatch(message)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// StorageWaits reads the catalog's sentence of STORAGE_AWAY or STORAGE_FULL:
// why a file waits, WaitAway or WaitNoRoom, and on which storage.
func StorageWaits(message string) (reason, storage string, ok bool) {
	if m := storageAwayRE.FindStringSubmatch(message); m != nil {
		return WaitAway, m[1], true
	}
	if m := storageFullRE.FindStringSubmatch(message); m != nil {
		return WaitNoRoom, m[1], true
	}
	return "", "", false
}
