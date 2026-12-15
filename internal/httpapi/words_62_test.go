package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/tmdb"
)

// An error body the apps' routes answer where the data source is meant is a
// term of app.ErrorWords, with the status the console gives, and names no
// source and no address.
func TestTheAppsErrorBodiesAreTermsOfTheList(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		code int
		body string
	}{
		{"the source does not know it", app.ErrUnknownTitle, http.StatusNotFound, app.ErrTitleUnknown},
		{"the source names it with nothing", app.ErrTMDBNoName, http.StatusNotFound, app.ErrTitleNoName},
		{"the source is off", app.ErrTMDBOff, http.StatusServiceUnavailable, app.ErrSourceOff},
		{"the source answers an HTTP error", &tmdb.HTTPError{Status: 500}, http.StatusBadGateway, app.ErrSourceDown},
		{"the source does not answer", fmt.Errorf("dial: %w", errors.New("connection refused")), http.StatusBadGateway, app.ErrSourceDown},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			appsError(rec, c.err, "movie", 45745)
			body := strings.TrimSpace(rec.Body.String())
			if rec.Code != c.code || body != c.body {
				t.Errorf("%d %q, want %d %q", rec.Code, body, c.code, c.body)
			}
			if !slices.Contains(app.ErrorWords, body) {
				t.Errorf("%q is not in the list", body)
			}
		})
	}
}

// The same through the routes, where a database is there: the source away,
// and a title it names with nothing to show.
func TestTheAppsRoutesAnswerTermsWhereTheSourceIsAway(t *testing.T) {
	tm := tmdb.New("test-key", "en-US")
	tm.BaseURL, tm.ImageBase = "http://127.0.0.1:1", "http://127.0.0.1:1/t/p/"
	e := newAppsRigOver(t, tm)
	for _, target := range []string{"/api/apps/find?q=sintel", "/api/apps/discover/trending", "/api/apps/titles/movie/45745",
		app.AppsPictures + "sintel.png"} {
		rec := e.do(userA, http.MethodGet, target, "")
		if body := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusBadGateway || body != app.ErrSourceDown {
			t.Errorf("GET %s: %d %q", target, rec.Code, body)
		}
	}
	for _, target := range []string{"/api/apps/titles/movie/0", "/api/apps/titles/movie/x"} {
		rec := e.do(userA, http.MethodGet, target, "")
		if body := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusBadRequest || body != app.ErrNotATitle {
			t.Errorf("GET %s: %d %q", target, rec.Code, body)
		}
	}
	for _, target := range []string{"/api/apps/requests", "/api/apps/requests/withdraw"} {
		rec := e.do(userA, http.MethodPost, target, `{"kind":"movie"}`)
		if body := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusBadRequest || body != app.ErrNotATitle {
			t.Errorf("POST %s: %d %q", target, rec.Code, body)
		}
	}
}

// The withdraw question is the list's attribute and the title; the requests
// page declares no empty line (laedeli/acquire#62): every app writes its own
// heading, and the portal takes a list with none.
func TestTheWithdrawQuestionIsATermAndTheRequestsPageHasNoEmptyLine(t *testing.T) {
	var asked, found bool
	for _, c := range appsSectionDoc().Contributions {
		for _, a := range c.Show.Actions {
			if a.Key != "withdraw" {
				continue
			}
			asked = true
			if a.Confirm == nil || a.Confirm.Text != app.WithdrawQuestion || app.WithdrawQuestion != "request: {title}" {
				t.Errorf("the withdraw question: %+v", a.Confirm)
			}
		}
		if c.Key == "requests" {
			found = true
			if c.Show.Empty != "" {
				t.Errorf("the requests page declares an empty line, the apps write their own: %q", c.Show.Empty)
			}
		}
	}
	if !asked || !found {
		t.Fatalf("the withdraw action (%v) or the requests page (%v) is missing", asked, found)
	}
}
