package katalog

// Files named by storage and path (the platform's spec, "How a file is
// named"): a catalog that takes names is given a file as volume:/path, and
// asked for its files the same way. A catalog from before says nothing about
// it, takes full paths as ever, and is asked as before.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// namesHeader asks, with the value 1, for the files of an answer by their
// names; a catalog that takes and gives names says so in its answer by it.
const namesHeader = "Zaentrum-File-Names"

// Named asks for the files of an answer by their names.
func Named(req *http.Request) { req.Header.Set(namesHeader, "1") }

// heard reports whether an answer is of a catalog that takes names.
func heard(resp *http.Response) bool { return resp.Header.Get(namesHeader) == "1" }

// UnaskedError is the answer to whether the catalog takes names that is none:
// the catalog was given nothing, and is asked again.
type UnaskedError struct {
	Status int
	Body   string
}

func (e *UnaskedError) Error() string {
	return fmt.Sprintf("whether the catalog takes names could not be asked: %d %s", e.Status, e.Body)
}

// signIn reports whether the catalog turned the question down for who asks: the
// request that was to follow is answered the same way.
func (e *UnaskedError) signIn() bool {
	return e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden
}

// takesNames asks katalog-manager, changing nothing, whether it takes files by
// their names. It is asked each time and never remembered: a catalog that is
// rolled back takes none. Only an answer without the header — or a route that
// is not there — says no; any other says nothing, and is an error: a full path
// given to a catalog that takes names may be one it does not see.
func (c *Client) takesNames(ctx context.Context) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ManagerURL+"/query",
		strings.NewReader(`{"query":"{ __typename }"}`))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	Named(req)
	c.authHeader(ctx, req)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	switch resp.StatusCode {
	case http.StatusOK:
		return heard(resp), nil
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return false, nil
	}
	return false, &UnaskedError{Status: resp.StatusCode, Body: clipBody(raw)}
}

// turnedDown reports whether a status says that a request was not taken as it
// was written — not one of a sign-in, of a time that ran out, of too many
// requests or of a catalog out of order.
func turnedDown(status int) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusRequestTimeout, http.StatusTooManyRequests:
		return false
	}
	return status >= 400 && status < 500
}
