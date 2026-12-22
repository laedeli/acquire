package katalog

// What a person may be told of the catalog. A person may be limited to some
// of its libraries (their token's claim libraries) and capped at an age
// (max_rating); katalog-api decides which titles those are, as it does for
// the player: by the parameters libraries and max_rating on a search, and on
// GET /api/v1/visible for items named by id.
//
// A katalog-api from before the libraries takes no notice of the parameter
// and would answer with every library. One that holds an answer to them says
// so in the header heldToHeader, and an answer to a request that names
// libraries is taken only with it: behind an older katalog-api a limited
// person is told nothing, never everything.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Limit is what a person may be told of. A nil *Limit is a person who may be
// told of all of it.
type Limit struct {
	// Libraries are the ids of the libraries the person sees: nil for every
	// library, empty for none.
	Libraries []string `json:"libraries"`
	// MaxRating is the person's rating cap, an age; nil for none.
	MaxRating *int `json:"maxRating,omitempty"`
}

const (
	heldToHeader    = "X-Katalog-Held-To"
	heldToLibraries = "libraries"
	// visibleBatch is the most ids one request of /api/v1/visible names.
	visibleBatch = 500
)

// errNotHeld: an answer to a request that names libraries which does not say
// it was held to them.
var errNotHeld = errors.New("the answer does not say it was held to the person's libraries: " +
	"this katalog-api is from before the libraries")

// nothing reports whether the limit leaves no title at all, which is known
// without asking.
func (l *Limit) nothing() bool { return l != nil && l.Libraries != nil && len(l.Libraries) == 0 }

func (l *Limit) params(q url.Values) {
	if l == nil {
		return
	}
	if l.Libraries != nil {
		q.Set("libraries", strings.Join(l.Libraries, ","))
	}
	if l.MaxRating != nil {
		q.Set("max_rating", strconv.Itoa(*l.MaxRating))
	}
}

// heldTo reports whether an answer may be taken for the limit.
func (l *Limit) heldTo(resp *http.Response) error {
	if l != nil && l.Libraries != nil && resp.Header.Get(heldToHeader) != heldToLibraries {
		return errNotHeld
	}
	return nil
}

// namesTimeout is how long the catalog has to name the libraries of titles.
const namesTimeout = 5 * time.Second

// LibrariesBatch is the most items one question for libraries names.
const LibrariesBatch = 50

// LibraryNames are the names of the libraries the items are in, by item, as
// katalog-manager gives them (GraphQL item.inLibrary, at /query). Only an
// admin may ask it, so it is asked with token, the admin's own, never with
// acquire's service account. At most LibrariesBatch items; one the catalog
// has no library for is left out.
func (c *Client) LibraryNames(ctx context.Context, token string, items []string) (map[string]string, error) {
	if c.ManagerURL == "" {
		return nil, errors.New("katalog-manager URL not configured")
	}
	items = items[:min(len(items), LibrariesBatch)]
	var params, fields []string
	vars := map[string]any{}
	for i, id := range items {
		n := strconv.Itoa(i)
		params = append(params, "$i"+n+": ID!")
		fields = append(fields, "i"+n+": item(id: $i"+n+") { inLibrary { name } }")
		vars["i"+n] = id
	}
	body, err := json.Marshal(map[string]any{
		"query": "query(" + strings.Join(params, ", ") + ") { " + strings.Join(fields, " ") + " }", "variables": vars,
	})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, namesTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ManagerURL+"/query", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("katalog libraries: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("katalog libraries: http %d", resp.StatusCode)
	}
	var out struct {
		Data map[string]*struct {
			InLibrary *struct {
				Name string `json:"name"`
			} `json:"inLibrary"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("katalog libraries: %w", err)
	}
	// A title gone meanwhile answers an error of its own; the others stand.
	if len(out.Data) == 0 && len(out.Errors) > 0 {
		return nil, fmt.Errorf("katalog libraries: %s", out.Errors[0].Message)
	}
	names := map[string]string{}
	for i, id := range items {
		if item := out.Data["i"+strconv.Itoa(i)]; item != nil && item.InLibrary != nil {
			names[id] = item.InLibrary.Name
		}
	}
	return names, nil
}

// Visible are the items among ids the person may be told of. An error leaves
// it unknown which: none of them may be named then.
func (c *Client) Visible(ctx context.Context, ids []string, l *Limit) (map[string]bool, error) {
	out := map[string]bool{}
	if l.nothing() || len(ids) == 0 {
		return out, nil
	}
	if l == nil {
		for _, id := range ids {
			out[id] = true
		}
		return out, nil
	}
	if c.KatalogURL == "" {
		return nil, errors.New("katalog url not configured")
	}
	for len(ids) > 0 {
		batch := ids[:min(len(ids), visibleBatch)]
		ids = ids[len(batch):]
		q := url.Values{"ids": {strings.Join(batch, ",")}}
		l.params(q)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.KatalogURL+"/api/v1/visible?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return nil, fmt.Errorf("katalog visible: %w", err)
		}
		var answer struct {
			IDs []string `json:"ids"`
		}
		switch {
		case resp.StatusCode != http.StatusOK:
			err = fmt.Errorf("katalog visible: http %d", resp.StatusCode)
		default:
			if err = l.heldTo(resp); err == nil {
				err = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&answer)
			}
		}
		_ = resp.Body.Close()
		if err != nil {
			return nil, err
		}
		for _, id := range answer.IDs {
			out[id] = true
		}
	}
	return out, nil
}
