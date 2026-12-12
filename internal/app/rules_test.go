package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// The tests of #32: requests approved by a rule, without waiting for an
// admin. The titles are invented.

// ruleMovie puts a movie TMDB knows into the rig's TMDB.
func ruleMovie(r *followRig, id int64, title string) {
	r.tmdb.set(func(f *fakeTMDB) {
		f.movies[id] = map[string]any{"id": id, "title": title, "status": "Released", "release_date": dateOf(day(-60))}
	})
}

// putRules stores the rules, failing the test where they are refused.
func putRules(t *testing.T, r *followRig, autoApprove bool, rules ...RequestRule) RequestSettings {
	t.Helper()
	cur := r.svc.RequestSettings(context.Background())
	out, err := r.svc.PutRequestSettings(context.Background(), RequestSettings{AutoApprove: autoApprove, Rules: rules}, cur.Revision, "admin")
	if err != nil {
		t.Fatalf("the rules: %v", err)
	}
	return out
}

func everybodys(name string, kinds ...string) RequestRule {
	return RequestRule{Name: name, Enabled: true, Who: RuleEverybody, Kinds: kinds, PerWeek: 5}
}

func ask(t *testing.T, r *followRig, id int64, kind string, by Requester) store.Wanted {
	t.Helper()
	w, _, err := r.svc.Request(context.Background(), store.Wanted{TMDBID: id, MediaType: kind, Title: "typed words"}, by)
	if err != nil {
		t.Fatalf("ask for %s %d: %v", kind, id, err)
	}
	return w
}

// history are the entries the history holds of a request, as "kind: reason".
func historyOf(t *testing.T, r *followRig, id string) []string {
	t.Helper()
	rows, err := r.svc.st.RecentHistory(context.Background(), 500)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range rows {
		if h["subject"] == id {
			out = append(out, fmt.Sprintf("%s: %s", h["kind"], h["reason"]))
		}
	}
	return out
}

// No rule — the default, and what an upgrade leaves —: a request from
// someone who is not an admin awaits an admin, as before; an install with
// autoApprove on approves one made in the console at once, as before, and
// one from the apps awaits.
func TestRule32NoRuleIsTodaysBehaviour(t *testing.T) {
	r := newFollowRig(t)
	ctx := context.Background()
	ruleMovie(r, 993201, "Example Lighthouse")
	ruleMovie(r, 993202, "Example Orchard")
	ruleMovie(r, 993203, "Example Quarry")
	if set := r.svc.RequestSettings(ctx); set.AutoApprove || len(set.Rules) != 0 {
		t.Fatalf("the default: %+v", set)
	}
	if w := ask(t, r, 993201, "movie", Requester{Sub: "user-1"}); w.Approval != store.ApprovalAwaiting || w.WaitReason != "" {
		t.Errorf("no rule: %+v", w)
	}
	// The settings as an install from before keeps them: autoApprove alone.
	sqlExec(t, `INSERT INTO acquire_settings (key, value) VALUES ('requests', '{"autoApprove": true}')
	            ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, revision = acquire_settings.revision + 1`)
	if set := r.svc.RequestSettings(ctx); !set.AutoApprove || set.Rules == nil || len(set.Rules) != 0 {
		t.Fatalf("an install's settings from before: %+v", set)
	}
	if w := ask(t, r, 993202, "movie", Requester{Sub: "user-1"}); w.Approval != store.ApprovalApproved || w.DecidedBy != decidedByAutoApprove {
		t.Errorf("autoApprove, in the console: %+v", w)
	}
	if w := ask(t, r, 993203, "movie", Requester{Sub: "user-1", Apps: true}); w.Approval != store.ApprovalAwaiting {
		t.Errorf("autoApprove, in the apps: %+v", w)
	}
}

// A rule for everybody's movies approves a person's movie request at once,
// saying so — which rule, in the list, in its history —, and the movie is
// followed; their series request, which the rule is not for, awaits an
// admin, as without a rule. An admin's request is an admin's, never a
// rule's; one an admin hands over on someone's behalf neither.
func TestRule32ApprovesWhatItIsFor(t *testing.T) {
	r := newFollowRig(t)
	ctx := context.Background()
	ruleMovie(r, 993211, "Example Lighthouse")
	r.tmdb.set(func(f *fakeTMDB) { f.series[993212] = sevenHarbours() })
	ruleMovie(r, 993213, "Example Orchard")
	putRules(t, r, false, everybodys("films for everyone", "movie"))
	rule := r.svc.RequestSettings(ctx).Rules[0]
	if !ruleIDPattern.MatchString(rule.ID) {
		t.Fatalf("a new rule's id: %+v", rule)
	}

	w := ask(t, r, 993211, "movie", Requester{Sub: "user-1"})
	if w.Approval != store.ApprovalApproved || w.DecidedBy != "rule:"+rule.ID || w.RuleName != "films for everyone" || w.DecidedAt == nil || !w.ByRule() {
		t.Fatalf("a movie, by the rule: %+v", w)
	}
	if title, _ := r.svc.st.TitleByID(ctx, w.TitleID); !title.Followed() || !title.Approved {
		t.Errorf("the movie a rule approved: %+v", title)
	}
	if v := r.view(t, w.ID); !strings.HasPrefix(v.Detail, "approved by a rule: films for everyone · ") {
		t.Errorf("in the list: %s %q", v.Status, v.Detail)
	}
	if h := historyOf(t, r, w.ID); len(h) != 1 || h[0] != "approved by a rule: films for everyone" {
		t.Errorf("its history: %v", h)
	}

	if s := ask(t, r, 993212, "series", Requester{Sub: "user-1"}); s.Approval != store.ApprovalAwaiting || s.WaitReason != "" {
		t.Errorf("a series, which the rule is not for: %+v", s)
	}
	if a := ask(t, r, 993213, "movie", Requester{Sub: "admin-1", Admin: true, For: &OnBehalf{Name: "Ada Example"}}); a.Approval != store.ApprovalApproved ||
		a.DecidedBy != "admin-1" || a.ByRule() {
		t.Errorf("an admin's, on someone's behalf: %+v", a)
	}
	if n, _ := r.svc.st.RuleApprovalsOf(ctx, "admin-1"); n != 0 {
		t.Errorf("approvals counted for an admin: %d", n)
	}
}

// A rule for the people it names approves their requests, and nobody
// else's: another person's request waits, as without a rule — and is
// approved once a person the rule names asks for the same title. A person
// taken off the rule is not approved by it any more.
func TestRule32OnlyThePeopleNamed(t *testing.T) {
	r := newFollowRig(t)
	ctx := context.Background()
	for i := int64(0); i < 4; i++ {
		ruleMovie(r, 993221+i, fmt.Sprintf("Example Film %d", i))
	}
	rule := RequestRule{Name: "family", Enabled: true, Who: RulePeople, People: []string{"user-ada", "user-ben", "user-ada"}, Kinds: []string{"movie"}, PerWeek: 5}
	set := putRules(t, r, false, rule)
	if got := set.Rules[0].People; len(got) != 2 {
		t.Fatalf("the people kept: %v", got)
	}
	if w := ask(t, r, 993221, "movie", Requester{Sub: "user-ada"}); !w.ByRule() {
		t.Errorf("a person named: %+v", w)
	}
	other := ask(t, r, 993222, "movie", Requester{Sub: "user-eve", Name: "user-ada"})
	if other.Approval != store.ApprovalAwaiting {
		t.Errorf("someone not named, whose token calls them by a named one's subject: %+v", other)
	}
	if again := ask(t, r, 993222, "movie", Requester{Sub: "user-ben"}); again.ID != other.ID || !again.ByRule() {
		t.Errorf("asked for again by a person named: %+v", again)
	}
	if n, _ := r.svc.st.RuleApprovalsOf(ctx, "user-ben"); n != 1 {
		t.Errorf("approvals counted for the person who asked again: %d", n)
	}
	set.Rules[0].People = []string{"user-ben"}
	putRules(t, r, false, set.Rules...)
	if w := ask(t, r, 993223, "movie", Requester{Sub: "user-ada"}); w.Approval != store.ApprovalAwaiting {
		t.Errorf("a person taken off the rule: %+v", w)
	}
}

// The weekly limit, at its edge: a person's last approval in the week is
// approved, the next waits, saying why — counted over every rule, so two
// rules do not add up to twice the limit, and counting the requests taken
// back or declined since. Another person has their own week.
func TestRule32TheWeeklyLimit(t *testing.T) {
	r := newFollowRig(t)
	ctx := context.Background()
	for i := int64(0); i < 6; i++ {
		ruleMovie(r, 993231+i, fmt.Sprintf("Example Film %d", i))
	}
	films := everybodys("films", "movie")
	films.PerWeek = 2
	other := everybodys("films again", "movie")
	other.PerWeek = 2
	putRules(t, r, false, films, other)
	first := ask(t, r, 993231, "movie", Requester{Sub: "user-1"})
	if !first.ByRule() {
		t.Fatalf("the first: %+v", first)
	}
	// Taken back, and declined: they still count.
	if _, err := r.svc.Withdraw(ctx, first.ID, Requester{Sub: "user-1"}); err != nil {
		t.Fatal(err)
	}
	second := ask(t, r, 993232, "movie", Requester{Sub: "user-1"})
	if !second.ByRule() {
		t.Fatalf("the second, at the limit: %+v", second)
	}
	if _, err := r.svc.DecideRequest(ctx, second.ID, false, store.ApprovalApproved, "admin"); err != nil {
		t.Fatal(err)
	}
	third := ask(t, r, 993233, "movie", Requester{Sub: "user-1"})
	if third.Approval != store.ApprovalAwaiting || third.WaitReason != "over a rule's limit of 2 a week for one person" {
		t.Fatalf("the third, over the limit, by either rule: %+v", third)
	}
	if v := r.view(t, third.ID); !strings.HasPrefix(v.Detail, "waiting for an admin's approval (over a rule's limit of 2 a week for one person): ") {
		t.Errorf("why it waits, in the list: %q", v.Detail)
	}
	if w := ask(t, r, 993234, "movie", Requester{Sub: "user-2"}); !w.ByRule() {
		t.Errorf("another person's week: %+v", w)
	}
	// A week on, the person's approvals of last week no longer count.
	sqlExec(t, `UPDATE rule_approvals SET at = at - interval '7 days 1 minute' WHERE sub = 'user-1'`)
	if w := ask(t, r, 993235, "movie", Requester{Sub: "user-1"}); !w.ByRule() {
		t.Errorf("a week on: %+v", w)
	}
	// An admin approving the one that waited clears why it waited.
	ok, err := r.svc.ApproveRequest(ctx, third.ID, "admin")
	if err != nil || ok.WaitReason != "" || ok.DecidedBy != "admin" {
		t.Errorf("approved by an admin: %+v %v", ok, err)
	}
}

// Two requests of one person at once against a weekly limit only one fits
// under: one is approved by the rule, the other waits.
func TestRule32TwoAtOnceAgainstTheWeeklyLimit(t *testing.T) {
	r := newFollowRig(t)
	for round := int64(0); round < 5; round++ {
		a, b := 993240+2*round, 993241+2*round
		ruleMovie(r, a, "Example Film A")
		ruleMovie(r, b, "Example Film B")
		one := everybodys("one a week", "movie")
		one.PerWeek = 1
		putRules(t, r, false, one)
		sub := fmt.Sprintf("user-%d", round)
		var wg sync.WaitGroup
		got := make([]store.Wanted, 2)
		start := make(chan struct{})
		for i, id := range []int64{a, b} {
			wg.Add(1)
			go func(i int, id int64) {
				defer wg.Done()
				<-start
				got[i] = ask(t, r, id, "movie", Requester{Sub: sub})
			}(i, id)
		}
		close(start)
		wg.Wait()
		if got[0].ByRule() == got[1].ByRule() {
			t.Fatalf("round %d: %+v and %+v — want one approved by the rule, the other waiting", round, got[0], got[1])
		}
		if n, _ := r.svc.st.RuleApprovalsOf(context.Background(), sub); n != 1 {
			t.Errorf("round %d: %d approvals counted", round, n)
		}
	}
}

// A rule switched off while requests wait approves nothing: neither the
// ones that waited, asked for again, nor new ones. The rules changed
// between their read and the approval are read again: a rule switched off
// meanwhile approves nothing.
func TestRule32ARuleSwitchedOff(t *testing.T) {
	r := newFollowRig(t)
	ctx := context.Background()
	for i := int64(0); i < 3; i++ {
		ruleMovie(r, 993251+i, fmt.Sprintf("Example Film %d", i))
	}
	one := everybodys("one a week", "movie")
	one.PerWeek = 1
	set := putRules(t, r, false, one)
	ask(t, r, 993251, "movie", Requester{Sub: "user-1"})
	waits := ask(t, r, 993252, "movie", Requester{Sub: "user-1"})
	if waits.Approval != store.ApprovalAwaiting {
		t.Fatalf("over the limit: %+v", waits)
	}
	set.Rules[0].Enabled = false
	set.Rules[0].PerWeek = 10
	set = putRules(t, r, false, set.Rules...)
	if again := ask(t, r, 993252, "movie", Requester{Sub: "user-1"}); again.Approval != store.ApprovalAwaiting {
		t.Errorf("the one that waited, asked for again with the rule off: %+v", again)
	}
	if w := ask(t, r, 993253, "movie", Requester{Sub: "user-2"}); w.Approval != store.ApprovalAwaiting || w.WaitReason != "" {
		t.Errorf("a new one with the rule off: %+v", w)
	}
	// The approval as it was decided by rules read before a change.
	err := r.svc.st.ApproveByRule(ctx, store.RuleApproval{WantedID: waits.ID, Sub: "user-1", RuleID: set.Rules[0].ID,
		RuleName: "one a week", PerWeek: 10, Revision: set.Revision - 1})
	if !errors.Is(err, store.ErrRulesChanged) {
		t.Errorf("an approval by rules changed meanwhile: %v", err)
	}
	if w, _ := r.svc.st.GetWanted(ctx, waits.ID); w.Approval != store.ApprovalAwaiting {
		t.Errorf("after an approval by rules changed meanwhile: %+v", w)
	}
}

// A rule's seasons, at the edge: a series of as many seasons as the rule
// approves is approved, one of more waits, saying why. A series a rule
// approved that grows past its seasons awaits an admin again, followed no
// more; one an admin approved is never taken back so.
func TestRule32TheSeasonsOfASeries(t *testing.T) {
	r := newFollowRig(t)
	ctx := context.Background()
	two := func() *tmdbSeries {
		s := sevenHarbours()
		s.seasons[2] = []tmdbEpisode{{title: "Next", air: day(30)}}
		return s
	}
	r.tmdb.set(func(f *fakeTMDB) {
		f.series[993261] = sevenHarbours()
		f.series[993262] = two()
		f.series[993263] = sevenHarbours()
	})
	shows := everybodys("one season", "series")
	shows.MaxSeasons = 1
	putRules(t, r, false, shows)
	one := ask(t, r, 993261, "series", Requester{Sub: "user-1"})
	if !one.ByRule() || one.RuleLimits.MaxSeasons != 1 {
		t.Fatalf("one season, the rule's: %+v", one)
	}
	if w := ask(t, r, 993262, "series", Requester{Sub: "user-1"}); w.Approval != store.ApprovalAwaiting ||
		w.WaitReason != "it has 2 seasons, more than a rule approves (1)" {
		t.Errorf("two seasons: %+v", w)
	}
	admins := ask(t, r, 993263, "series", Requester{Sub: "user-2"})
	if !admins.ByRule() {
		t.Fatalf("the third: %+v", admins)
	}
	r.settle(t, false)
	if title, _ := r.svc.st.TitleByID(ctx, one.TitleID); !title.Followed() {
		t.Fatalf("followed: %+v", title)
	}
	// An admin approves the third anew — declined, then approved —: it is
	// the admin's now.
	if _, err := r.svc.DecideRequest(ctx, admins.ID, false, store.ApprovalApproved, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.DecideRequest(ctx, admins.ID, true, store.ApprovalDeclined, "admin"); err != nil {
		t.Fatal(err)
	}
	// Both grow a season.
	r.tmdb.set(func(f *fakeTMDB) {
		f.series[993261].seasons[2] = []tmdbEpisode{{title: "Next", air: day(30)}}
		f.series[993263].seasons[2] = []tmdbEpisode{{title: "Next", air: day(30)}}
	})
	sqlExec(t, `UPDATE titles SET inventory_at = now() - interval '6 hours' WHERE id IN ('series:993261', 'series:993263')`)
	r.settle(t, true)
	grew, _ := r.svc.st.GetWanted(ctx, one.ID)
	if grew.Approval != store.ApprovalAwaiting || grew.WaitReason != "it has 2 seasons now, more than its rule approves (1)" {
		t.Errorf("a series grown past its rule: %+v", grew)
	}
	if title, _ := r.svc.st.TitleByID(ctx, one.TitleID); title.Followed() || title.Monitored {
		t.Errorf("a series grown past its rule, its title: %+v", title)
	}
	if h := historyOf(t, r, one.ID); len(h) != 2 || h[0] != "waits for an admin: it has 2 seasons now, more than its rule approves (1)" {
		t.Errorf("its history: %v", h)
	}
	if w, _ := r.svc.st.GetWanted(ctx, admins.ID); w.Approval != store.ApprovalApproved || w.DecidedBy != "admin" {
		t.Errorf("an admin's approval, grown: %+v", w)
	}
}

// An automatic grab for a request a rule approved takes no release over
// the rule's picture quality or size; where it finds only such releases,
// the request awaits an admin again, saying why. Within them, it grabs.
func TestRule32TheSizeAndPictureQualityOfAGrab(t *testing.T) {
	for _, tc := range []struct {
		name    string
		rule    func(*RequestRule)
		release string
		grabbed bool
		why     string
	}{
		{"over the picture quality", func(r *RequestRule) { r.MaxResolution = "720p" }, "Example.Saga.Seven.Harbours.S01E07.1080p.WEB.h264-GRP", false,
			"the releases found are over what its rule approves (720p at the most)"},
		{"at the picture quality", func(r *RequestRule) { r.MaxResolution = "1080p" }, "Example.Saga.Seven.Harbours.S01E07.1080p.WEB.h264-GRP", true, ""},
		{"of a picture quality not known", func(r *RequestRule) { r.MaxResolution = "2160p" }, "Example.Saga.Seven.Harbours.S01E07.WEB.h264-GRP", false,
			"the releases found are over what its rule approves (2160p at the most)"},
		{"over the size", func(r *RequestRule) { r.MaxSizeGB = 2 }, "Example.Saga.Seven.Harbours.S01E07.1080p.WEB.h264-GRP", false,
			"the releases found are over what its rule approves (2 GB at the most)"},
		{"within the size", func(r *RequestRule) { r.MaxSizeGB = 2.2 }, "Example.Saga.Seven.Harbours.S01E07.1080p.WEB.h264-GRP", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newFollowRig(t)
			ctx := context.Background()
			r.tmdb.set(func(f *fakeTMDB) { f.series[993271] = sevenHarbours() })
			rule := everybodys("shows", "series")
			tc.rule(&rule)
			putRules(t, r, false, rule)
			w := ask(t, r, 993271, "series", Requester{Sub: "user-1"})
			if !w.ByRule() {
				t.Fatalf("by the rule: %+v", w)
			}
			r.settle(t, false)
			addFeed(t, r.svc, "feed", newFeedSource(t, true, tv(tc.release, ago(time.Hour))))
			if _, err := r.svc.SaveSearchSettings(ctx, SearchSettings{PreferProtocol: "usenet", MaxConcurrentGrabs: 10, AutoGrab: true}, 0, "test"); err != nil {
				t.Fatal(err)
			}
			run, _ := r.svc.SyncRSS(ctx)
			now, _ := r.svc.st.GetWanted(ctx, w.ID)
			if tc.grabbed {
				if run.Grabbed != 1 || !now.ByRule() {
					t.Errorf("within the rule: %+v %+v", run, now)
				}
				return
			}
			if run.Grabbed != 0 || len(r.gw.added()) != 0 || now.Approval != store.ApprovalAwaiting || now.WaitReason != tc.why {
				t.Errorf("over the rule: %+v %+v", run, now)
			}
			// An admin approving it: the rule's limits are no more.
			if _, err := r.svc.ApproveRequest(ctx, w.ID, "admin"); err != nil {
				t.Fatal(err)
			}
			if _, limited, err := r.svc.st.RuleLimitsOf(ctx, w.TitleID); limited || err != nil {
				t.Errorf("approved by an admin, still limited: %v", err)
			}
		})
	}
}

// An admin may decline a request a rule approved, which stops it: its
// title is followed no more.
func TestRule32AnAdminDeclinesWhatARuleApproved(t *testing.T) {
	r := newFollowRig(t)
	ctx := context.Background()
	ruleMovie(r, 993281, "Example Lighthouse")
	putRules(t, r, false, everybodys("films", "movie"))
	w := ask(t, r, 993281, "movie", Requester{Sub: "user-1"})
	if !w.ByRule() {
		t.Fatalf("by the rule: %+v", w)
	}
	out, err := r.svc.DecideRequest(ctx, w.ID, false, store.ApprovalApproved, "admin")
	if err != nil || out.Approval != store.ApprovalDeclined || out.ByRule() {
		t.Fatalf("declined: %+v %v", out, err)
	}
	if title, _ := r.svc.st.TitleByID(ctx, w.TitleID); title.Followed() || title.Monitored {
		t.Errorf("the title of a declined request: %+v", title)
	}
	if v := r.view(t, w.ID); v.Status != "declined" {
		t.Errorf("in the list: %s %q", v.Status, v.Detail)
	}
}

// In the apps: a request a rule approved goes straight to being looked for,
// and its row and its page say a rule approved it, by its name; one that
// waits says it awaits approval, as before.
func TestRule32InTheApps(t *testing.T) {
	r := newFollowRig(t)
	ctx := context.Background()
	ruleMovie(r, 993291, "Example Lighthouse")
	r.tmdb.set(func(f *fakeTMDB) { f.series[993292] = sevenHarbours() })
	putRules(t, r, false, everybodys("films for everyone", "movie"))
	by := Requester{Sub: "user-1", Name: "Ada Example"}
	asked, err := r.svc.AppsAsk(ctx, "movie", 993291, by)
	if err != nil || asked.State != StateAsked {
		t.Fatalf("asked in the apps: %+v %v", asked, err)
	}
	if waits, err := r.svc.AppsAsk(ctx, "series", 993292, by); err != nil || waits.State != StateAwaiting {
		t.Errorf("a series, which the rule is not for: %+v %v", waits, err)
	}
	rows, err := r.svc.AppsRequests(ctx, by)
	if err != nil || len(rows) != 2 {
		t.Fatalf("the requests page: %+v %v", rows, err)
	}
	for _, row := range rows {
		switch row.TMDB {
		case 993291:
			if !strings.Contains(row.Note, "approved by a rule: films for everyone") || len([]rune(row.Note)) > cardNoteMax {
				t.Errorf("the row of the movie: %+v", row)
			}
		case 993292:
			if strings.Contains(row.Note, "rule") || row.State != StateAwaiting {
				t.Errorf("the row of the series: %+v", row)
			}
		}
	}
	page, err := r.svc.AppsTitleDetail(ctx, "movie", 993291, by)
	if err != nil || page.State != StateAsked || page.HowFar != "approved by a rule: films for everyone" {
		t.Errorf("its page: %+v %v", page, err)
	}
}

// The rules' bounds: a rule is refused, field by field, where it names no
// one, nothing or no limit a week; a rule from before keeps its id; a new
// one is given one.
func TestRule32TheRulesBounds(t *testing.T) {
	r := newFollowRig(t)
	ctx := context.Background()
	for _, tc := range []struct {
		rule  RequestRule
		field string
	}{
		{RequestRule{Name: " ", Enabled: true, Who: RuleEverybody, Kinds: []string{"movie"}, PerWeek: 1}, "name"},
		{RequestRule{Name: "x", Enabled: true, Who: "anyone", Kinds: []string{"movie"}, PerWeek: 1}, "who"},
		{RequestRule{Name: "x", Enabled: true, Who: RulePeople, Kinds: []string{"movie"}, PerWeek: 1}, "people"},
		{RequestRule{Name: "x", Enabled: true, Who: RuleEverybody, PerWeek: 1}, "kinds"},
		{RequestRule{Name: "x", Enabled: true, Who: RuleEverybody, Kinds: []string{"episode"}, PerWeek: 1}, "kinds"},
		{RequestRule{Name: "x", Enabled: true, Who: RuleEverybody, Kinds: []string{"movie"}}, "perWeek"},
		{RequestRule{Name: "x", Enabled: true, Who: RuleEverybody, Kinds: []string{"movie"}, PerWeek: 101}, "perWeek"},
		{RequestRule{Name: "x", Enabled: true, Who: RuleEverybody, Kinds: []string{"series"}, PerWeek: 1, MaxSeasons: -1}, "maxSeasons"},
		{RequestRule{Name: "x", Enabled: true, Who: RuleEverybody, Kinds: []string{"movie"}, PerWeek: 1, MaxSizeGB: -1}, "maxSizeGb"},
		{RequestRule{Name: "x", Enabled: true, Who: RuleEverybody, Kinds: []string{"movie"}, PerWeek: 1, MaxResolution: "4k"}, "maxResolution"},
		{RequestRule{ID: "rule:mine", Name: "x", Enabled: true, Who: RuleEverybody, Kinds: []string{"movie"}, PerWeek: 1}, "id"},
	} {
		_, err := r.svc.PutRequestSettings(ctx, RequestSettings{Rules: []RequestRule{tc.rule}}, 0, "admin")
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Fields[0].Field != "rules[0]."+tc.field {
			t.Errorf("%+v: %v, want a fault of %s", tc.rule, err, tc.field)
		}
	}
	set := putRules(t, r, false, everybodys("films", "movie"))
	id := set.Rules[0].ID
	set = putRules(t, r, false, set.Rules[0], everybodys("shows", "series"))
	if len(set.Rules) != 2 || set.Rules[0].ID != id || set.Rules[1].ID == "" || set.Rules[1].ID == id {
		t.Errorf("the rules' ids: %+v", set.Rules)
	}
	if _, err := r.svc.PutRequestSettings(ctx, RequestSettings{Rules: []RequestRule{set.Rules[0], set.Rules[0]}}, 0, "admin"); err == nil {
		t.Errorf("two rules of one id were kept")
	}
}
