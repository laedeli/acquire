package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/store"
)

// facts is what an item says apart; its line is checked in the tests above.
type facts struct {
	status, trouble, retry, source, other, queue, search string
	failures                                             int
	wait                                                 int // 0: absent
}

func factsOf(it SubtitleItem) facts {
	f := facts{status: it.Status, trouble: it.Trouble, retry: it.Retry, source: it.Source, other: it.OtherScript, queue: it.Queue, search: it.Search,
		failures: it.Failures}
	if it.QueueWaitDays != nil {
		f.wait = *it.QueueWaitDays
	}
	return f
}

// Every state of the list says each of its facts apart, from the fixed lists.
func TestEveryStateSaysItsFactsApart(t *testing.T) {
	in3h, in9d := time.Now().Add(3*time.Hour), time.Now().Add(9*24*time.Hour)
	key := store.SubtitleKey{ItemID: "i", Language: "de"}
	cases := []struct {
		name   string
		budget int // the daily budget
		left   int
		auto   bool
		pos    int // the place in line; -1: not in line
		want   store.SubtitleWant
		note   string // what the title can't take
		facts  facts
	}{
		{name: "has: its own", want: store.SubtitleWant{State: store.SubtitleHas, HasKind: "own"},
			facts: facts{status: SubStatusHas, source: SubSourceFile}},
		{name: "has: added by acquire", want: store.SubtitleWant{State: store.SubtitleHas, HasKind: "attached", SubtitleID: "a1"},
			facts: facts{status: SubStatusHas, source: SubSourceAcquire}},
		{name: "has: added separately", want: store.SubtitleWant{State: store.SubtitleHas, HasKind: "attached"},
			facts: facts{status: SubStatusHas, source: SubSourceSeparately}},
		{name: "has: traditional with the file", want: store.SubtitleWant{State: store.SubtitleHas, HasKind: "traditional"},
			facts: facts{status: SubStatusHas, source: SubSourceFile}},
		{name: "has: traditional by acquire", want: store.SubtitleWant{State: store.SubtitleHas, HasKind: "traditional", SubtitleID: "a1"},
			facts: facts{status: SubStatusHas, source: SubSourceAcquire}},
		{name: "has: made by AI", want: store.SubtitleWant{State: store.SubtitleHas, HasKind: "ai"},
			facts: facts{status: SubStatusHas, source: SubSourceAI}},
		{name: "has: machine-translated by acquire", want: store.SubtitleWant{State: store.SubtitleHas, HasKind: "ai", SubtitleID: "a1"},
			facts: facts{status: SubStatusHas, source: SubSourceAcquire}},
		{name: "has: no other script is said", want: store.SubtitleWant{State: store.SubtitleHas, HasKind: "own", OtherScript: "hant"},
			facts: facts{status: SubStatusHas, source: SubSourceFile}},

		{name: "found: in today's downloads", budget: 3, left: 2, auto: true, pos: 1, want: store.SubtitleWant{State: store.SubtitleFound},
			facts: facts{status: SubStatusWay, queue: SubQueueToday}},
		{name: "found: asked for, automatic downloads off", budget: 3, left: 2, auto: false, pos: 0,
			want:  store.SubtitleWant{State: store.SubtitleFound, AskedAt: &in3h},
			facts: facts{status: SubStatusWay, queue: SubQueueToday}},
		{name: "found: not queued", budget: 3, left: 2, auto: true, pos: -1, want: store.SubtitleWant{State: store.SubtitleFound},
			note: "the title takes none now", facts: facts{status: SubStatusWaiting, queue: SubQueueNotAttachable}},
		{name: "found: automatic downloads off", budget: 3, left: 2, auto: false, pos: 0, want: store.SubtitleWant{State: store.SubtitleFound},
			facts: facts{status: SubStatusWaiting, queue: SubQueueDownloadsOff}},
		{name: "found: a budget of zero", budget: 0, left: 0, auto: true, pos: 0, want: store.SubtitleWant{State: store.SubtitleFound},
			facts: facts{status: SubStatusWaiting, queue: SubQueueDownloadsOff}},
		{name: "found: waiting for the daily limit", budget: 3, left: 2, auto: true, pos: 7, want: store.SubtitleWant{State: store.SubtitleFound},
			facts: facts{status: SubStatusWaiting, queue: SubQueueDailyLimit, wait: 2}},
		{name: "found: the next day", budget: 3, left: 2, auto: true, pos: 2, want: store.SubtitleWant{State: store.SubtitleFound},
			facts: facts{status: SubStatusWaiting, queue: SubQueueDailyLimit, wait: 1}},

		{name: "wanted: asked", want: store.SubtitleWant{State: store.SubtitleWanted, AskedAt: &in3h}, facts: facts{status: SubStatusWay, search: SubSearchAsked}},
		{name: "wanted: with trouble", want: store.SubtitleWant{State: store.SubtitleWanted, Trouble: TroubleSearchFailed, NextAt: &in3h},
			facts: facts{status: SubStatusWaiting, trouble: TroubleSearchFailed}},
		{name: "wanted: plain", want: store.SubtitleWant{State: store.SubtitleWanted}, facts: facts{status: SubStatusWaiting, search: SubSearchNotSearched}},

		{name: "not found", want: store.SubtitleWant{State: store.SubtitleNotFound, Trouble: TroubleNothingFound, NextAt: &in9d},
			facts: facts{status: SubStatusNotFound, trouble: TroubleNothingFound}},
		{name: "not found: no trouble stored", want: store.SubtitleWant{State: store.SubtitleNotFound, NextAt: &in9d},
			facts: facts{status: SubStatusNotFound, trouble: TroubleNothingFound}},
		{name: "not found: only machine translations", want: store.SubtitleWant{State: store.SubtitleNotFound, Trouble: TroubleOnlyMachine, NextAt: &in9d},
			facts: facts{status: SubStatusNotFound, trouble: TroubleOnlyMachine}},
		{name: "not found: the title has the other script", want: store.SubtitleWant{State: store.SubtitleNotFound, Trouble: TroubleNothingFound,
			NextAt: &in9d, OtherScript: "hant"}, facts: facts{status: SubStatusNotFound, trouble: TroubleNothingFound, other: SubScriptHant}},
		{name: "wanted: the title has the other script", want: store.SubtitleWant{State: store.SubtitleWanted, OtherScript: "hans"},
			facts: facts{status: SubStatusWaiting, search: SubSearchNotSearched, other: SubScriptHans}},

		{name: "failed: another version", want: store.SubtitleWant{State: store.SubtitleFailed, Trouble: TroubleCatalogRefused,
			Retry: store.SubtitleRetryAnother, NextAt: &in3h, Failures: 1},
			facts: facts{status: SubStatusAttention, trouble: TroubleCatalogRefused, retry: SubRetryAnother, failures: 1}},
		{name: "failed: none yet", want: store.SubtitleWant{State: store.SubtitleFailed, Trouble: TroubleSourceRefused,
			Retry: store.SubtitleRetryNone, NextAt: &in9d, Failures: 2},
			facts: facts{status: SubStatusAttention, trouble: TroubleSourceRefused, retry: SubRetryNone, failures: 2}},
		{name: "failed: the same version", want: store.SubtitleWant{State: store.SubtitleFailed, Trouble: TroubleNotListed,
			Retry: store.SubtitleRetrySame, NextAt: &in3h, Failures: 3},
			facts: facts{status: SubStatusAttention, trouble: TroubleNotListed, retry: SubRetrySame, failures: 3}},
		{name: "failed: nothing is tried again", want: store.SubtitleWant{State: store.SubtitleFailed, Trouble: TroubleFileUnreadable,
			Retry: store.SubtitleRetryAnother, Failures: 5},
			facts: facts{status: SubStatusAttention, trouble: TroubleFileUnreadable, failures: 5}},
		{name: "failed: no trouble stored", want: store.SubtitleWant{State: store.SubtitleFailed, Retry: store.SubtitleRetrySame, NextAt: &in3h},
			facts: facts{status: SubStatusAttention, trouble: TroubleFailed, retry: SubRetrySame}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &Service{cfg: config.Config{SubtitleDailyBudget: c.budget}}
			c.want.ItemID, c.want.Language = key.ItemID, key.Language
			rank := map[store.SubtitleKey]int{}
			if c.pos >= 0 {
				rank[key] = c.pos
			}
			row := store.SubtitleRow{Want: c.want}
			row.ItemID, row.Kind, row.NotAttachable = "i", "movie", c.note
			it := s.subtitleItem(row, rank, c.left, c.auto)
			if got := factsOf(it); got != c.facts {
				t.Errorf("facts: %+v, want %+v (line %q)", got, c.facts, it.Detail)
			}
			if it.Detail == "" {
				t.Errorf("the line is built as before, and is not empty here")
			}
		})
	}
}

// Only acquire's own words go out as a trouble: the source's, the catalog's and
// the file system's words are in the want's detail, which is `why`.
func TestATroubleIsOnlyAcquiresOwn(t *testing.T) {
	foreign := []string{"open /data/x.srt: permission denied", "the download was refused: HTTP 404", "the catalog refused it: HTTP 422",
		strings.Repeat("x", 121)}
	for _, f := range foreign {
		for _, state := range []string{store.SubtitleWanted, store.SubtitleNotFound, store.SubtitleFailed} {
			s := &Service{}
			next := time.Now().Add(time.Hour)
			it := s.subtitleItem(store.SubtitleRow{Want: store.SubtitleWant{State: state, Trouble: f, Detail: f, NextAt: &next}}, nil, 0, true)
			if it.Trouble != "" {
				t.Errorf("%s: %q went out as %q", state, f, it.Trouble)
			}
		}
	}
	for tr := range troubles {
		if n := len([]rune(tr)); n == 0 || n > maxTrouble || troubleWords(tr) != tr {
			t.Errorf("%q: %d characters", tr, n)
		}
	}
	if len(troubles) != 12 {
		t.Errorf("the list of troubles changed: %d", len(troubles))
	}
}

// Each sentence a trouble was stored as maps to its term, and each term to itself.
func TestEveryOldTroubleMapsToItsTerm(t *testing.T) {
	want := map[string]string{
		"nothing found": "nothing found", "only machine translations": "machine translations only",
		"nothing usable found": "nothing usable", "the search failed": "search failed",
		"the last result couldn't be read": "result unreadable", "the source refused the file": "refused by source",
		"the file can't be used": "file unusable", "the file's link didn't work": "link failed",
		"can't read the file": "file unreadable", "the catalog refused it": "refused by catalog",
		"the catalog doesn't list it": "not in catalog", "it failed": "failed",
	}
	if len(oldTroubles) != len(want) || len(TroubleWords) != len(want) {
		t.Fatalf("%d old texts, %d terms, want %d", len(oldTroubles), len(TroubleWords), len(want))
	}
	for old, term := range want {
		if got := troubleTerm(old); got != term {
			t.Errorf("%q: %q, want %q", old, got, term)
		}
		if got := troubleTerm(term); got != term {
			t.Errorf("the term %q: %q", term, got)
		}
		if !troubles[term] || !slices.Contains(TroubleWords, term) {
			t.Errorf("%q is not in the list", term)
		}
	}
	if got := troubleTerm("removed"); got != "removed" {
		t.Errorf("an unknown text: %q", got)
	}
}

// A row stored with an old text is sent as the term, in `trouble` and in the
// line; a row with a term is the same; an unknown text is not sent as a
// trouble, as before, and stays in the line.
func TestAStoredOldTroubleIsSentAsItsTerm(t *testing.T) {
	s := &Service{}
	next := time.Now().Add(3 * time.Hour)
	for _, c := range []struct{ state, stored, term string }{
		{store.SubtitleWanted, "the search failed", TroubleSearchFailed},
		{store.SubtitleNotFound, "only machine translations", TroubleOnlyMachine},
		{store.SubtitleFailed, "the catalog refused it", TroubleCatalogRefused},
		{store.SubtitleFailed, "the file's link didn't work", TroubleLinkFailed},
		{store.SubtitleFailed, "it failed", TroubleFailed},
		{store.SubtitleFailed, TroubleNotListed, TroubleNotListed},
	} {
		it := s.subtitleItem(store.SubtitleRow{Want: store.SubtitleWant{State: c.state, Trouble: c.stored, NextAt: &next,
			Retry: store.SubtitleRetrySame}}, nil, 0, true)
		if it.Trouble != c.term || !strings.HasPrefix(it.Detail, c.term+" · ") {
			t.Errorf("%s %q: trouble %q, line %q", c.state, c.stored, it.Trouble, it.Detail)
		}
	}
	it := s.subtitleItem(store.SubtitleRow{Want: store.SubtitleWant{State: store.SubtitleNotFound, Trouble: "removed", NextAt: &next}}, nil, 0, true)
	if it.Trouble != "" || !strings.HasPrefix(it.Detail, "removed · ") {
		t.Errorf("an unknown text: trouble %q, line %q", it.Trouble, it.Detail)
	}
}

// The item's JSON: a count of 0 is there, an absent wait is absent, and the
// line is still sent.
func TestTheFactsInTheJSON(t *testing.T) {
	s := &Service{}
	b, err := json.Marshal(s.subtitleItem(store.SubtitleRow{Want: store.SubtitleWant{State: store.SubtitleHas, HasKind: "attached"}}, nil, 0, true))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if v, ok := m["failures"]; !ok || v != float64(0) {
		t.Errorf("failures: %v %v", v, ok)
	}
	if m["source"] != "separately" || m["detail"] != "added separately" {
		t.Errorf("source and line: %v %v", m["source"], m["detail"])
	}
	for _, k := range []string{"trouble", "retry", "otherScript", "queue", "queueWaitDays", "search"} {
		if _, ok := m[k]; ok {
			t.Errorf("%s is sent on a row without it", k)
		}
	}
	days := 2
	b, _ = json.Marshal(SubtitleItem{Queue: SubQueueDailyLimit, QueueWaitDays: &days})
	if !strings.Contains(string(b), `"queue":"daily limit"`) || !strings.Contains(string(b), `"queueWaitDays":2`) {
		t.Errorf("the wait: %s", b)
	}
}
