package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"strings"

	"github.com/laedeli/acquire/internal/release"
	"github.com/laedeli/acquire/internal/store"
)

// Requests approved by a rule.
//
// An admin sets rules in the request settings: whose requests a rule
// approves (everybody who can make one, or the people named), for what
// (movies, series or both), and the limits that keep it safe — how many
// requests a person may have approved by a rule in seven days, counted over
// every rule; of a series, how many seasons at the most; and how large a
// release, and of what picture quality, an automatic grab may take for it.
// No rule — the default — approves nothing: every request from someone who
// is not an admin awaits an admin, as before rules were.
//
// A request is always made as it was before (awaiting an admin, unless an
// admin made it or requests.autoApprove approved it), and the rules are
// asked after, in one place (Service.Request), whatever made it: the
// console, the apps, a person asking for a title someone asked for before.
// The approval itself is one transaction (store.ApproveByRule): one
// person's approvals one at a time, against the weekly limit, under the
// rules as they were read — a rule switched off or a person taken off it
// meanwhile reads the rules again — and only of a request that still
// awaits. What is over a limit waits for an admin, saying why.
//
// A rule's approval holds what it approved: a series that grows past the
// rule's seasons, and a request whose automatic grab finds only releases
// over the rule's size or picture quality, await an admin again, saying
// why. An admin's approval is never taken back so; an admin may decline a
// request a rule approved, which stops it, as any decline does.

// Who a rule approves the requests of.
const (
	RuleEverybody = "everybody"
	RulePeople    = "people"
)

// RequestRule is one rule, as the request settings keep it.
type RequestRule struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	// Who is RuleEverybody or RulePeople; People are the subjects of the
	// people it names.
	Who    string   `json:"who"`
	People []string `json:"people"`
	// Kinds are "movie" and "series", or one of them.
	Kinds []string `json:"kinds"`
	// PerWeek is how many requests a person may have approved by a rule —
	// by any rule — in seven days for this one to approve another.
	PerWeek int `json:"perWeek"`
	// MaxSeasons is how many seasons a series it approves may have; 0: any.
	MaxSeasons int `json:"maxSeasons"`
	// MaxSizeGB is the largest release an automatic grab takes for it, in
	// GB (1000 MB); 0: any. MaxResolution the highest picture quality
	// (2160p, 1080p, 720p, 480p); "": any.
	MaxSizeGB     float64 `json:"maxSizeGb"`
	MaxResolution string  `json:"maxResolution"`
}

// The bounds of the rules.
const (
	rulesMax       = 20
	ruleNameMax    = 40
	rulePeopleMax  = 500
	ruleSubMax     = 255
	rulePerWeekMax = 100
	ruleSeasonsMax = 100
	ruleSizeMaxGB  = 1000
)

var ruleIDPattern = regexp.MustCompile(`^r_[0-9a-f]{12}$`)

func newRuleID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "r_" + hex.EncodeToString(b[:])
}

// covers reports whether the rule, switched on, speaks for sub's request
// for a title of kind.
func (r RequestRule) covers(sub, kind string) bool {
	if !r.Enabled || sub == "" {
		return false
	}
	ofKind := false
	for _, k := range r.Kinds {
		ofKind = ofKind || k == kind
	}
	if !ofKind {
		return false
	}
	switch r.Who {
	case RuleEverybody:
		return true
	case RulePeople:
		for _, p := range r.People {
			if p == sub {
				return true
			}
		}
	}
	return false
}

// limits are what an approval by the rule allows.
func (r RequestRule) limits() store.RuleLimits {
	return store.RuleLimits{MaxSeasons: r.MaxSeasons, MaxSizeMb: int64(math.Round(r.MaxSizeGB * 1000)), MaxResolution: r.MaxResolution}
}

// cleanRules are the rules as they are kept: names plain, people without
// repeats, kinds in order, a new rule given an id. Their fault, field by
// field, otherwise.
func cleanRules(in []RequestRule) ([]RequestRule, []FieldError) {
	var fe []FieldError
	add := func(i int, field, msg string) {
		fe = append(fe, FieldError{Entity: "settings", ID: "requests", Field: fmt.Sprintf("rules[%d].%s", i, field), Message: msg})
	}
	if len(in) > rulesMax {
		fe = append(fe, FieldError{Entity: "settings", ID: "requests", Field: "rules", Message: fmt.Sprintf("at most %d rules", rulesMax)})
		return nil, fe
	}
	out := make([]RequestRule, 0, len(in))
	ids := map[string]bool{}
	for i, r := range in {
		switch {
		case r.ID == "":
			r.ID = newRuleID()
		case !ruleIDPattern.MatchString(r.ID):
			add(i, "id", "is not a rule's id: leave it out for a new rule")
		case ids[r.ID]:
			add(i, "id", "names another rule's id")
		}
		ids[r.ID] = true
		if r.Name = CleanName(r.Name); r.Name == "" {
			add(i, "name", "a rule needs a name")
		} else if len([]rune(r.Name)) > ruleNameMax {
			add(i, "name", fmt.Sprintf("at most %d characters", ruleNameMax))
		}
		people := []string{}
		seen := map[string]bool{}
		for _, p := range r.People {
			p = strings.TrimSpace(p)
			if p == "" || seen[p] {
				continue
			}
			if len(p) > ruleSubMax {
				add(i, "people", "names someone acquire does not know")
				continue
			}
			seen[p] = true
			people = append(people, p)
		}
		r.People = people
		switch r.Who {
		case RuleEverybody:
			r.People = []string{}
		case RulePeople:
			if len(r.People) == 0 {
				add(i, "people", "name at least one person, or make the rule everybody's")
			} else if len(r.People) > rulePeopleMax {
				add(i, "people", fmt.Sprintf("at most %d people", rulePeopleMax))
			}
		default:
			add(i, "who", fmt.Sprintf("must be %q or %q", RuleEverybody, RulePeople))
		}
		var kinds []string
		for _, k := range []string{"movie", "series"} {
			for _, have := range r.Kinds {
				if have == k {
					kinds = append(kinds, k)
					break
				}
			}
		}
		for _, have := range r.Kinds {
			if have != "movie" && have != "series" {
				add(i, "kinds", `must be "movie", "series" or both`)
			}
		}
		if len(kinds) == 0 {
			add(i, "kinds", "a rule approves movies, series or both")
		}
		r.Kinds = kinds
		if r.PerWeek < 1 || r.PerWeek > rulePerWeekMax {
			add(i, "perWeek", fmt.Sprintf("must be between 1 and %d", rulePerWeekMax))
		}
		if r.MaxSeasons < 0 || r.MaxSeasons > ruleSeasonsMax {
			add(i, "maxSeasons", fmt.Sprintf("must be between 0 and %d", ruleSeasonsMax))
		}
		switch {
		case math.IsNaN(r.MaxSizeGB) || r.MaxSizeGB < 0 || r.MaxSizeGB > ruleSizeMaxGB:
			add(i, "maxSizeGb", fmt.Sprintf("must be between 0 and %d", ruleSizeMaxGB))
		case r.MaxSizeGB > 0 && r.limits().MaxSizeMb < 1:
			// Kept in MB: a limit below one would read as none.
			add(i, "maxSizeGb", "is less than 1 MB, which no release fits: set at least 0.001 GB, or 0 for any size")
		}
		switch r.MaxResolution {
		case "", "2160p", "1080p", "720p", "480p":
		default:
			add(i, "maxResolution", `must be "2160p", "1080p", "720p", "480p" or none`)
		}
		out = append(out, r)
	}
	return out, fe
}

// ruleWords are a rule's words for the request it approved: "approved by a
// rule: " and its name, most characters at the most — the name cut, or left
// out where nothing of it fits.
func ruleWords(name string, most int) string {
	const head = "approved by a rule"
	name = plainText(name, 0)
	if name == "" || most < len(head)+3 {
		return head
	}
	return head + ": " + cutText(name, most-len(head)-2)
}

// seasonsOf is how many seasons TMDB lists of a series, its specials not
// counted.
func seasonsOf(numbers []int, count int) int {
	n := 0
	for _, s := range numbers {
		if s > 0 {
			n++
		}
	}
	return max(n, count)
}

// seasonsFor is how many seasons TMDB lists of the series a request asks
// for, read as the request is made; ok false where TMDB can't say.
func (s *Service) seasonsFor(ctx context.Context, tmdbID int64) (int, bool) {
	ctx, cancel := context.WithTimeout(ctx, requestTMDBWait)
	defer cancel()
	d, err := s.tmdbDetails(ctx, "series", tmdbID)
	if err != nil {
		return 0, false
	}
	var numbers []int
	for _, season := range d.Seasons {
		numbers = append(numbers, season.Number)
	}
	n := seasonsOf(numbers, d.SeasonCount)
	return n, n > 0
}

// ruleAttempts is how often the rules are read again for one request, as
// they change while it is approved by them.
const ruleAttempts = 3

// approveByRule asks the rules of a request w that awaits an admin's
// approval, made or asked for again by by: the first rule switched on that
// speaks for by and the kind of title, and whose limits it is within,
// approves it (store.ApproveByRule), and what it asked for is followed. A
// request no rule could approve though one spoke for it keeps waiting,
// saying why. An admin, a request handed over on someone's behalf and one
// made without a person's token are no rule's.
func (s *Service) approveByRule(ctx context.Context, w store.Wanted, by Requester) store.Wanted {
	if s.st == nil || w.Approval != store.ApprovalAwaiting || w.TitleID == "" || by.Admin || by.Sub == "" || by.onBehalf() != nil {
		return w
	}
	// One someone asked for who may not be told the library holds it is an
	// admin's alone to approve (limit.go).
	if w.Wait != nil && w.Wait.Code == store.WaitHeldHidden {
		return w
	}
	kind := followKind(w.MediaType)
	seasons, seasonsRead := -1, false
attempts:
	for attempt := 0; attempt < ruleAttempts; attempt++ {
		set := s.RequestSettings(ctx)
		var why store.Wait
		text := ""
		for _, rule := range set.Rules {
			if !rule.covers(by.Sub, kind) {
				continue
			}
			if kind == "series" && rule.MaxSeasons > 0 {
				if !seasonsRead {
					seasons, seasonsRead = -1, true
					if n, ok := s.seasonsFor(ctx, w.TMDBID); ok {
						seasons = n
					}
				}
				if seasons < 0 {
					if text == "" {
						why, text = store.Wait{Code: store.WaitSeasonsUnknown}, "TMDB can't say yet how many seasons it has, which a rule limits"
					}
					continue
				}
				if seasons > rule.MaxSeasons {
					if text == "" {
						why = store.Wait{Code: store.WaitSeasonsOverRule, Seasons: seasons, SeasonsAllowed: rule.MaxSeasons}
						text = fmt.Sprintf("it has %s, more than a rule approves (%d)", count(seasons, "season", "seasons"), rule.MaxSeasons)
					}
					continue
				}
			}
			err := s.st.ApproveByRule(ctx, store.RuleApproval{WantedID: w.ID, Sub: by.Sub, RuleID: rule.ID, RuleName: rule.Name,
				PerWeek: rule.PerWeek, Revision: set.Revision, Limits: rule.limits()})
			var over *store.OverWeekError
			switch {
			case err == nil:
				return s.ruleApproved(ctx, w, rule)
			case errors.As(err, &over):
				if text == "" {
					why, text = store.Wait{Code: store.WaitWeeklyLimit, WeeklyLimit: over.Limit}, fmt.Sprintf("over a rule's limit of %d a week for one person", over.Limit)
				}
				continue
			case errors.Is(err, store.ErrRulesChanged):
				continue attempts
			case IsDecided(err):
				break attempts
			default:
				log.Printf("acquire: request %s, by the rules: %v", w.ID, err)
				break attempts
			}
		}
		if text != "" {
			if err := s.st.WaitsFor(ctx, w.ID, why, text); err != nil {
				log.Printf("acquire: why request %s waits: %v", w.ID, err)
			}
		}
		break
	}
	if out, err := s.st.GetWanted(ctx, w.ID); err == nil {
		return out
	}
	return w
}

// ruleApproved follows what a request a rule approved asks for, as an
// admin's approval does, and records it in the history.
//
// The approval and the follow are two steps: a follow that fails puts the
// request back to waiting for an admin, saying why, rather than leave one
// that reads approved while nothing of it is looked for.
func (s *Service) ruleApproved(ctx context.Context, w store.Wanted, rule RequestRule) store.Wanted {
	if err := s.followApproved(ctx, w.TitleID); err != nil {
		log.Printf("acquire: follow request %s, approved by the rule %s: %v", w.ID, rule.ID, err)
		s.holdRuleApproval(ctx, w, store.Wait{Code: store.WaitStartFailed}, "acquire could not start looking for it; an admin's approval tries again")
		if out, err := s.st.GetWanted(ctx, w.ID); err == nil {
			return out
		}
		return w
	}
	title, _ := titleWords(w)
	_ = s.st.RecordHistory(ctx, store.HistoryEntry{Kind: "approved by a rule", Subject: w.ID, Title: title, Reason: rule.Name})
	s.notify()
	out, err := s.st.GetWanted(ctx, w.ID)
	if err != nil {
		return w
	}
	return out
}

// holdRuleApproval takes back a rule's approval of request w: it awaits an
// admin again, saying why (the cause as a code, and its sentence), and what
// it asked for is followed no more, as when it is declined. Nothing of a
// request an admin approved.
func (s *Service) holdRuleApproval(ctx context.Context, w store.Wanted, why store.Wait, text string) {
	held, err := s.st.HoldRuleApproval(ctx, w.ID, why, text)
	if err != nil || !held {
		if err != nil {
			log.Printf("acquire: request %s back to an admin: %v", w.ID, err)
		}
		return
	}
	if err := s.st.UnfollowTitle(ctx, w.TitleID); err != nil {
		log.Printf("acquire: request %s back to an admin, its follow: %v", w.ID, err)
	}
	title, _ := titleWords(w)
	_ = s.st.RecordHistory(ctx, store.HistoryEntry{Kind: "waits for an admin", Subject: w.ID, Title: title, Reason: clip(text, 300)})
	log.Printf("acquire: request %s, approved by a rule, waits for an admin: %s", w.ID, text)
	s.notify()
}

// errOverRule: an automatic grab found only releases over the limits of
// the rule that approved the request: the request waits for an admin.
var errOverRule = because(errors.New("the releases found are over the limits of the rule that approved its request: it waits for an admin"),
	store.TargetCause{Code: store.CauseOverRuleLimit})

// errNotWantedNow: an automatic grab of a title acquire no longer watches,
// since its pass began.
var errNotWantedNow = because(errors.New("acquire no longer watches it: nothing of it is grabbed on its own"),
	store.TargetCause{Code: store.CauseNotMonitored})

// withinRule are the ranked releases an automatic grab may take of a title
// a rule's approval alone has wanted: none larger than the rule's size, nor
// of a higher picture quality — a release whose size or quality is not
// known is over a limit set for it. Where none is, the request goes back to
// an admin (errOverRule). A grab an admin asks for takes any.
//
// The title is read again first: a pass works on a copy read before it
// began, and a request a rule stopped approving in it — an earlier episode
// of the same pass held it — or a title nobody follows any more is grabbed
// nothing of on its own (errNotWantedNow).
func (s *Service) withinRule(ctx context.Context, title store.Title, ranked []Candidate, via string) ([]Candidate, error) {
	if s.st == nil || (via != "rss" && via != "sweep") {
		return ranked, nil
	}
	gate, err := s.st.GrabGateOf(ctx, title.ID)
	if err != nil {
		return nil, err
	}
	if gate.Held {
		return nil, errAwaitsApproval
	}
	if !gate.Monitored {
		return nil, errNotWantedNow
	}
	l := gate.Limits
	if gate.WantedID == "" || (l.MaxSizeMb <= 0 && l.MaxResolution == "") {
		return ranked, nil
	}
	var out []Candidate
	for _, c := range ranked {
		if l.MaxSizeMb > 0 && (c.Size <= 0 || c.Size > l.MaxSizeMb*1_000_000) {
			continue
		}
		if l.MaxResolution != "" {
			res := c.Resolution
			if res == "" {
				res = release.Parse(c.Title).Resolution
			}
			if r := release.ResolutionRank(res); r == 0 || r > release.ResolutionRank(l.MaxResolution) {
				continue
			}
		}
		out = append(out, c)
	}
	if len(out) > 0 || len(ranked) == 0 {
		return out, nil
	}
	// The hold's own write takes back a rule's approval alone: read now,
	// the request is only what it names.
	w, err := s.st.GetWanted(ctx, gate.WantedID)
	if err != nil {
		return nil, err
	}
	s.holdRuleApproval(ctx, w, store.Wait{Code: store.WaitReleasesOverRule, SizeAllowedMb: max(l.MaxSizeMb, 0), QualityAllowed: l.MaxResolution},
		"the releases found are over what its rule approves ("+limitWords(l)+")")
	return nil, errOverRule
}

// limitWords are a rule's size and picture quality, as a reason names them.
func limitWords(l store.RuleLimits) string {
	var parts []string
	if l.MaxSizeMb > 0 {
		parts = append(parts, fmt.Sprintf("%s GB", strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.1f", float64(l.MaxSizeMb)/1000), "0"), ".")))
	}
	if l.MaxResolution != "" {
		parts = append(parts, l.MaxResolution)
	}
	return strings.Join(parts, ", ") + " at the most"
}

// outgrewRule takes back a rule's approval of the series t where TMDB now
// lists more seasons of it than the rule approved, and reports whether it
// did.
func (s *Service) outgrewRule(ctx context.Context, t store.Title, seasons int) bool {
	if s.st == nil {
		return false
	}
	w, ok, err := s.st.RuleLimitsOf(ctx, t.ID)
	if err != nil || !ok || w.RuleLimits.MaxSeasons <= 0 || seasons <= w.RuleLimits.MaxSeasons {
		return false
	}
	s.holdRuleApproval(ctx, w, store.Wait{Code: store.WaitSeasonsOverRule, Seasons: seasons, SeasonsAllowed: w.RuleLimits.MaxSeasons},
		fmt.Sprintf("it has %s now, more than its rule approves (%d)", count(seasons, "season", "seasons"), w.RuleLimits.MaxSeasons))
	return true
}

// PeopleWhoAsked are the people acquire saw ask for a request, by subject
// and the name last seen, for the rules' people.
func (s *Service) PeopleWhoAsked(ctx context.Context) ([]store.Person, error) {
	if s.st == nil {
		return []store.Person{}, nil
	}
	return s.st.PeopleWhoAsked(ctx, rulePeopleMax)
}
