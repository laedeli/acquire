// Package portal posts acquire's notices to the platform's portal-api: a
// notice tells one person something — a title they asked for is ready — and
// portal-api shows it to them in the portal and the apps. acquire posts as
// itself, with its service account's token (client credentials): portal-api
// takes a notice from an addon's service account alone, one that carries
// the zaentrum-addon role and names the addon, by its client id or by the
// zaentrum_addon claim.
package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Notice is one notice to one person: their subject, what it says, and the
// title it opens — the library's, by the catalog's id of it (ItemID), else a
// page of acquire's own in the apps (Open).
type Notice struct {
	Sub    string `json:"sub"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	ItemID string `json:"itemId,omitempty"`
	Open   *Open  `json:"open,omitempty"`
}

// Open is a page of acquire's own a notice opens in the apps: a page for one
// thing of its descriptor, by key, with the values it takes, each as text.
type Open struct {
	Key  string            `json:"key"`
	With map[string]string `json:"with"`
}

// Tokener is acquire's service account.
type Tokener interface {
	Token(ctx context.Context) (string, error)
	Enabled() bool
}

// Client posts notices to portal-api at URL.
type Client struct {
	URL    string
	Tokens Tokener
	HTTP   *http.Client
}

// New is a client of the portal-api at url, posting with tokens.
func New(url string, tokens Tokener) *Client {
	return &Client{URL: strings.TrimRight(url, "/"), Tokens: tokens, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// Enabled reports whether notices can be posted: portal-api's address and a
// service account.
func (c *Client) Enabled() bool {
	return c != nil && c.URL != "" && c.Tokens != nil && c.Tokens.Enabled()
}

// Refused is portal-api's answer to a notice it did not take: its status,
// how long it asks to wait before the next (a 429's Retry-After, an hour at
// the most), and what it said — the reason of a 400 —, on one line.
type Refused struct {
	Status     int
	RetryAfter time.Duration
	Said       string
}

func (e *Refused) Error() string {
	return fmt.Sprintf("portal-api answered %d: %s", e.Status, e.Said)
}

// Final reports whether the notice is never taken as it is: the body breaks
// a rule (400), or acquire was removed meanwhile (409). A refused token
// (401, 403) is the deployment's to fix, and is tried again.
func (e *Refused) Final() bool {
	return e.Status == http.StatusBadRequest || e.Status == http.StatusConflict
}

// ErrNotConfigured: no portal-api address or no service account.
var ErrNotConfigured = errors.New("notices need PORTAL_API_URL and acquire's service account")

// PostNotice posts one notice. nil when portal-api took it (201); a
// *Refused for an answer it did not take it with.
func (c *Client) PostNotice(ctx context.Context, n Notice) error {
	if !c.Enabled() {
		return ErrNotConfigured
	}
	token, err := c.Tokens.Token(ctx)
	if err != nil {
		return fmt.Errorf("acquire's service account: %w", err)
	}
	body, err := json.Marshal(n)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/api/portal/notices", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	said, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode == http.StatusCreated || resp.StatusCode == http.StatusOK {
		return nil
	}
	return &Refused{Status: resp.StatusCode, Said: oneLine(string(said)), RetryAfter: retryAfter(resp.Header.Get("Retry-After"))}
}

// RetryAfterMax is the longest wait a Retry-After is taken for.
const RetryAfterMax = time.Hour

// retryAfter is the wait a Retry-After names, in seconds: RetryAfterMax at
// the most, and none for one that is no positive whole number of seconds —
// negative, a date, anything else.
func retryAfter(v string) time.Duration {
	secs, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
	switch {
	case err != nil && errors.Is(err, strconv.ErrRange):
		return RetryAfterMax
	case err != nil, secs == 0:
		return 0
	case secs >= uint64(RetryAfterMax/time.Second):
		return RetryAfterMax
	}
	return time.Duration(secs) * time.Second
}

// oneLine is what portal-api said as a log line takes it: each control
// character a space, trimmed.
func oneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD")))
}
