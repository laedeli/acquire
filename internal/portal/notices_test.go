package portal

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type tokens struct{ on bool }

func (t tokens) Token(context.Context) (string, error) { return "service-token", nil }
func (t tokens) Enabled() bool                         { return t.on }

// A notice is posted to portal-api's notices with the service account's
// token, as the JSON portal-api takes: itemId, or open, never both written
// when empty. 201 is taken; anything else is a Refused, with a 429's wait,
// and 400 and 409 are final.
func TestAPosterPostsANotice(t *testing.T) {
	var got map[string]any
	status, retry := http.StatusCreated, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/portal/notices" || r.Header.Get("Authorization") != "Bearer service-token" ||
			r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "unexpected", http.StatusTeapot)
			return
		}
		got = nil
		_ = json.NewDecoder(r.Body).Decode(&got)
		if retry != "" {
			w.Header().Set("Retry-After", retry)
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	c := New(srv.URL+"/", tokens{on: true})
	ctx := context.Background()
	if err := c.PostNotice(ctx, Notice{Sub: "sub-a", Title: "Sintel is ready", Body: "In the library.", ItemID: "item-1"}); err != nil {
		t.Fatal(err)
	}
	if got["sub"] != "sub-a" || got["itemId"] != "item-1" || got["title"] != "Sintel is ready" {
		t.Errorf("posted %v", got)
	}
	if _, ok := got["open"]; ok {
		t.Errorf("an empty open was posted: %v", got)
	}
	if err := c.PostNotice(ctx, Notice{Sub: "sub-a", Title: "t", Body: "b",
		Open: &Open{Key: "title", With: map[string]string{"kind": "movie", "tmdb": "45745"}}}); err != nil {
		t.Fatal(err)
	}
	if open, _ := got["open"].(map[string]any); open["key"] != "title" || got["itemId"] != nil {
		t.Errorf("posted %v", got)
	}

	status, retry = http.StatusTooManyRequests, "7"
	var refused *Refused
	if err := c.PostNotice(ctx, Notice{Sub: "sub-a"}); !errors.As(err, &refused) || refused.RetryAfter != 7*time.Second || refused.Final() {
		t.Errorf("429: %v", err)
	}
	for _, s := range []int{http.StatusBadRequest, http.StatusConflict} {
		status, retry = s, ""
		if err := c.PostNotice(ctx, Notice{Sub: "sub-a"}); !errors.As(err, &refused) || !refused.Final() {
			t.Errorf("%d: %v", s, err)
		}
	}
	status = http.StatusForbidden
	if err := c.PostNotice(ctx, Notice{Sub: "sub-a"}); !errors.As(err, &refused) || refused.Final() {
		t.Errorf("403 is the deployment's to fix, and tried again: %v", err)
	}

	for _, off := range []*Client{New("", tokens{on: true}), New(srv.URL, tokens{}), New(srv.URL, nil)} {
		if off.Enabled() || !errors.Is(off.PostNotice(ctx, Notice{}), ErrNotConfigured) {
			t.Errorf("%+v posts", off)
		}
	}
}

// Review of the apps' contributions, L5: a 429's Retry-After is taken for an
// hour at the most — a larger one, and one past what a duration holds, is an
// hour —; one that is negative, no number or a date is no wait at all. And
// what portal-api said of a notice it refused is kept on one line.
func TestARefusalsWaitIsBoundedAndItsReasonOneLine(t *testing.T) {
	retry, said := "", ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if retry != "" {
			w.Header().Set("Retry-After", retry)
		}
		if said != "" {
			http.Error(w, said, http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := New(srv.URL, tokens{on: true})
	for header, want := range map[string]time.Duration{
		"30":                            30 * time.Second,
		" 59 ":                          59 * time.Second,
		"3600":                          time.Hour,
		"86400":                         time.Hour,
		"9999999999":                    time.Hour,
		"99999999999":                   time.Hour,
		"99999999999999999999999999":    time.Hour,
		"0":                             0,
		"-5":                            0,
		"+30":                           0,
		"1e3":                           0,
		"soon":                          0,
		"Wed, 21 Oct 2026 07:28:00 GMT": 0,
		"":                              0,
	} {
		retry = header
		var refused *Refused
		if err := c.PostNotice(context.Background(), Notice{Sub: "sub-a"}); !errors.As(err, &refused) || refused.RetryAfter != want {
			t.Errorf("Retry-After %q: %v, want %v", header, err, want)
		}
	}
	retry, said = "", "notice title is plain text:\nno control characters\u202E or line breaks"
	var refused *Refused
	if err := c.PostNotice(context.Background(), Notice{Sub: "sub-a"}); !errors.As(err, &refused) ||
		refused.Said != "notice title is plain text: no control characters  or line breaks" || !refused.Final() {
		t.Errorf("400: %q", refused.Said)
	}
}
