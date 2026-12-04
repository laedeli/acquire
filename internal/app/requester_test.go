package app

import (
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/store"
)

// A requester's name and where a request came from are kept as text a row
// shows: whitespace run together, other control characters and the invisible
// format characters left out — a name of nothing visible is none, and none
// turns the text around it —, trimmed, and cut to 128 and 64 characters,
// counted as characters.
func TestARequestersNameAsItIsKept(t *testing.T) {
	for in, want := range map[string]string{
		"Ada Example":                    "Ada Example",
		"  Ada \r\n\t  Example  ":        "Ada Example",
		"Ada\u0000\u0007\u007f\u0085":    "Ada",
		"\u001b[2JAda":                   "[2JAda",
		"Zoë Ünlü 李":                     "Zoë Ünlü 李",
		"\u2028Ada\u00a0Example":         "Ada Example",
		"":                               "",
		" \t\u0000 ":                     "",
		strings.Repeat("ß", 200):         strings.Repeat("ß", requesterNameMax),
		"bad \xff byte":                  "bad \ufffd byte",
		"\u202e\u200b\u200c\u200f\ufeff": "",
		"\u202eevil\u202c":               "evil",
		"\u2066Ada\u2069 Ex\u00adample":  "Ada Example",
	} {
		if got := CleanName(in); got != want {
			t.Errorf("CleanName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := CleanVia(strings.Repeat("v", 63) + " w"); got != strings.Repeat("v", 63) {
		t.Errorf("CleanVia cut after a space = %q", got)
	}
	if got := CleanVia(" another request app\n"); got != "another request app" {
		t.Errorf("CleanVia = %q", got)
	}
}

// Only an admin asks on someone's behalf, and only naming someone.
func TestOnlyAnAdminAsksOnSomeonesBehalf(t *testing.T) {
	f := &OnBehalf{Name: " Cleo\tExample ", Via: "an admin script\n"}
	if got := (Requester{Sub: "u", Name: "Uma", For: f}).onBehalf(); got != nil {
		t.Errorf("a user on someone's behalf: %+v", got)
	}
	if got := (Requester{Sub: "a", Admin: true}).onBehalf(); got != nil {
		t.Errorf("an admin for themselves: %+v", got)
	}
	if got := (Requester{Sub: "a", Admin: true, For: &OnBehalf{Name: "\u0000 ", Via: "x"}}).onBehalf(); got != nil {
		t.Errorf("an admin naming nobody: %+v", got)
	}
	if got := (Requester{Sub: "a", Admin: true, For: f}).onBehalf(); got == nil || *got != (OnBehalf{Name: "Cleo Example", Via: "an admin script"}) {
		t.Errorf("an admin on someone's behalf: %+v", got)
	}
}

// An admin sees who asked for every request; nobody else sees it, not on a
// request of their own subject either: an admin may name another person on
// it.
func TestWhoSeesWhoAskedForARequest(t *testing.T) {
	v := RequestView{Wanted: store.Wanted{ID: "w1", RequestedBy: "sub-uma", RequestedByName: "Uma User", RequestedVia: "another request app"}}
	for _, c := range []struct {
		by   Requester
		sees bool
	}{
		{Requester{Sub: "sub-admin", Admin: true}, true},
		{Requester{Admin: true}, true},
		{Requester{Sub: "sub-uma"}, false},
		{Requester{Sub: "sub-vic"}, false},
		{Requester{}, false},
	} {
		got := v.SeenBy(c.by)
		if sees := got.RequestedByName == "Uma User" && got.RequestedVia == "another request app"; sees != c.sees ||
			(!c.sees && (got.RequestedByName != "" || got.RequestedVia != "")) || got.ID != "w1" || got.RequestedBy != "sub-uma" {
			t.Errorf("%+v sees %q %q", c.by, got.RequestedByName, got.RequestedVia)
		}
	}
	if v.RequestedByName != "Uma User" {
		t.Error("SeenBy changed the request it was given")
	}
	nobody := RequestView{Wanted: store.Wanted{ID: "w2", RequestedByName: "Dev"}}
	if got := nobody.SeenBy(Requester{}); got.RequestedByName != "" {
		t.Errorf("a request without a subject, seen without one: %q", got.RequestedByName)
	}
}
