package app

import (
	"testing"

	"github.com/laedeli/acquire/internal/store"
)

func count1(n int) *int { return &n }

// Another system's own text of a target is an admin's alone: a request's movie,
// the missing list's rows and the answer of the status route give anyone else
// the code and its values, and the sentence (detail) up to that text.
func TestTheOtherSystemsTextOfATargetsCauseIsAnAdminsAlone(t *testing.T) {
	cause := &store.TargetCause{Code: store.CauseDownloadFailed, Text: "not enough space", Failures: count1(2)}
	v := RequestView{Wanted: store.Wanted{ID: "w", Detail: "download failed: not enough space"}, Progress: &store.Progress{
		Kind: "movie", Movie: &store.Target{ID: "m", State: store.TargetFailed, Detail: "download failed: not enough space", Cause: cause},
	}}
	user := v.SeenBy(Requester{Sub: "u"})
	got := user.Progress.Movie
	if got.Cause == nil || got.Cause.Code != store.CauseDownloadFailed || got.Cause.Text != "" || *got.Cause.Failures != 2 ||
		got.Detail != "download failed" || user.Detail != "download failed" {
		t.Errorf("a user: %+v / %+v", got, got.Cause)
	}
	if c := user.DetailCause(); c == nil || c.Code != store.CauseDownloadFailed || c.Text != "" {
		t.Errorf("the status route's cause for a user: %+v", c)
	}
	admin := v.SeenBy(Requester{Sub: "a", Admin: true})
	if admin.Detail != "download failed: not enough space" || admin.Progress.Movie.Detail != admin.Detail ||
		admin.Progress.Movie.Cause.Text != "not enough space" || admin.DetailCause().Text != "not enough space" {
		t.Errorf("an admin: %+v", admin.Progress.Movie.Cause)
	}
	if v.Progress.Movie.Cause.Text == "" {
		t.Error("the request itself was changed")
	}
	// a detail that is not the movie's own text has no cause
	other := v
	other.Detail = "TMDB dates no release of it yet"
	if c := other.DetailCause(); c != nil {
		t.Errorf("a detail that is not the target's: %+v", c)
	}

	rows := []store.MissingRow{{TargetID: "t1", Detail: "search failed: x", Cause: &store.TargetCause{Code: store.CauseSearchFailed, Text: "x"}}, {TargetID: "t2"}}
	for _, c := range []struct {
		by           Requester
		text, detail string
	}{{Requester{Sub: "u"}, "", "search failed"}, {Requester{Sub: "a", Admin: true}, "x", "search failed: x"}} {
		got := MissingSeenBy(rows, c.by)
		if got[0].Cause.Text != c.text || got[0].Cause.Code != store.CauseSearchFailed || got[0].Detail != c.detail || got[1].Cause != nil {
			t.Errorf("missing rows for %+v: %+v", c.by, got)
		}
	}
	if rows[0].Cause.Text != "x" {
		t.Error("MissingSeenBy changed the rows it was given")
	}
}
