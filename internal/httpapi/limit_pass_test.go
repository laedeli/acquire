package httpapi

// What the pass of a call of the apps says of its person's limit, and what is
// kept of it for the notices, beside what their own token says at the console.

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	oidc "github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/katalog"
)

// replica is one more acquire on the rig's database, with a memory of its
// own, which takes the passes of p.
func (r *limitRig) replica(p *portal) http.Handler {
	cfg := detailsCfg
	cfg.OIDCIssuer, cfg.PortalAPIURL = limitIssuer, p.srv.URL
	s := NewServer(cfg, app.New(cfg, r.st, nil, nil, nil, nil, nil), r.st, r.br)
	s.ver.ver, s.ver.ready = oidc.NewVerifier(limitIssuer, trustingKeys{}, &oidc.Config{SkipClientIDCheck: true}), true
	return s.Handler()
}

// byPass calls one of the apps' routes for sub with a pass made ago ago.
func byPass(t *testing.T, h http.Handler, p *portal, sub string, ago time.Duration, says map[string]any) {
	t.Helper()
	claims := map[string]any{"sub": sub}
	for k, v := range says {
		claims[k] = v
	}
	// nil is a claim that is null here, not one left out
	all := claimsAt(time.Now().Add(-ago), nil)
	for k, v := range claims {
		all[k] = v
	}
	rec := passCall(t, h, passOf(t, p.keys[0], kid(p.keys[0]), jose.ES256, all))
	if rec.Code != http.StatusOK {
		t.Fatalf("a call of the apps: %d %s", rec.Code, rec.Body)
	}
}

// byToken calls the console for sub with a token of their own issued ago ago.
func byToken(t *testing.T, h http.Handler, sub string, ago time.Duration, says map[string]any) {
	t.Helper()
	claims := map[string]any{"iat": time.Now().Add(-ago).Unix()}
	for k, v := range says {
		claims[k] = v
	}
	if w, _ := call(t, h, http.MethodGet, "/api/profiles", "", "Authorization", bearer(sub, "acquire-user", claims)); w.Code != http.StatusOK {
		t.Fatalf("a call of the console: %d %s", w.Code, w.Body)
	}
}

// knownOf is the limit known of sub in d from now, as JSON; "" for not known.
func (r *limitRig) knownOf(sub string, d time.Duration) string {
	r.t.Helper()
	var l *katalog.Limit
	known, err := r.st.KeptLimit(context.Background(), sub, time.Now().Add(d), &l)
	r.check(err)
	if !known {
		return ""
	}
	b, _ := json.Marshal(l)
	return string(b)
}

const (
	limitNone      = `null`
	limitKids      = `{"libraries":["kids"]}`
	limitStrictest = `{"libraries":[],"maxRating":0}`
)

// Somebody who only uses the apps: what the pass names is kept, or that they
// have none. A pass that leaves limited out says nothing, whatever else it
// names, and one that does not fit together is the strictest.
func TestAPassTeachesThePersonsLimit(t *testing.T) {
	r := newLimitRig(t)
	p := newPortal(t)
	h := r.replica(p)
	for name, c := range map[string]struct {
		says map[string]any
		want string
	}{
		"no limit":             {map[string]any{"limited": false}, limitNone},
		"libraries":            {map[string]any{"limited": true, "libraries": []string{"kids"}}, limitKids},
		"in one order":         {map[string]any{"limited": true, "libraries": []string{"kids", "films", "kids"}}, `{"libraries":["films","kids"]}`},
		"no library":           {map[string]any{"limited": true, "libraries": []string{}}, `{"libraries":[]}`},
		"an age":               {map[string]any{"limited": true, "max_rating": 12}, `{"libraries":null,"maxRating":12}`},
		"both":                 {map[string]any{"limited": true, "libraries": []string{"kids"}, "max_rating": 12}, `{"libraries":["kids"],"maxRating":12}`},
		"an admin of theirs":   {map[string]any{"role": "admin", "limited": true, "max_rating": 12}, `{"libraries":null,"maxRating":12}`},
		"an admin without one": {map[string]any{"role": "admin", "limited": false}, limitNone},

		"an older portal":               {map[string]any{}, ""},
		"an older portal, an admin":     {map[string]any{"role": "admin"}, ""},
		"limits without the word":       {map[string]any{"libraries": []string{"kids"}}, ""},
		"a name in other letters":       {map[string]any{"Limited": false}, ""},
		"a pass that has no time":       {map[string]any{"limited": false, "iat": nil}, ""},
		"libraries that are no list":    {map[string]any{"limited": true, "libraries": "kids"}, `{"libraries":[]}`},
		"libraries that are null":       {map[string]any{"limited": true, "libraries": nil}, `{"libraries":[]}`},
		"a library that is none":        {map[string]any{"limited": true, "libraries": []string{"kids", "Films"}}, `{"libraries":[]}`},
		"an age in words":               {map[string]any{"limited": true, "max_rating": "12"}, `{"libraries":null,"maxRating":0}`},
		"an age in halves":              {map[string]any{"limited": true, "max_rating": 12.5}, `{"libraries":null,"maxRating":0}`},
		"an age far from any":           {map[string]any{"limited": true, "max_rating": json.Number("1e999999999")}, `{"libraries":null,"maxRating":0}`},
		"limited, and to nothing named": {map[string]any{"limited": true}, limitStrictest},
		"limited in words":              {map[string]any{"limited": "false"}, limitStrictest},
		"limited as a number":           {map[string]any{"limited": 0}, limitStrictest},
		"limited as null":               {map[string]any{"limited": nil}, limitStrictest},
		"not limited, and a limit":      {map[string]any{"limited": false, "libraries": []string{"kids"}}, limitKids},
	} {
		sub := "sub of " + name
		byPass(t, h, p, sub, 0, c.says)
		if got := r.knownOf(sub, 0); got != c.want {
			t.Errorf("%s: %q kept, want %q", name, got, c.want)
		}
	}
	// One that says nothing leaves what is kept.
	byPass(t, h, p, "sub of libraries", 0, map[string]any{})
	if got := r.knownOf("sub of libraries", 0); got != limitKids {
		t.Errorf("a pass that says nothing left %q", got)
	}
}

// A limit is given, lifted and given again within a minute, on two replicas:
// each remembers what it kept, and the newest token's word stays.
func TestALimitGivenLiftedAndGivenOnTwoReplicas(t *testing.T) {
	r := newLimitRig(t)
	p := newPortal(t)
	one, two := r.replica(p), r.replica(p)
	kids := map[string]any{"libraries": []string{"kids"}}
	byToken(t, one, "sub-a", 30*time.Second, kids)
	byToken(t, two, "sub-a", 20*time.Second, nil)
	if got := r.knownOf("sub-a", 0); got != limitNone {
		t.Fatalf("lifted: %s", got)
	}
	byToken(t, one, "sub-a", 10*time.Second, kids)
	if got := r.knownOf("sub-a", 0); got != limitKids {
		t.Errorf("given again: %s", got)
	}
}

// The same limit in a newer sign-in, then an older one, used late, that says
// none; and the older one behind a pass, which is newer than what it says.
func TestAnOlderSignInUsedLateLeavesTheLimit(t *testing.T) {
	r := newLimitRig(t)
	p := newPortal(t)
	one, two := r.replica(p), r.replica(p)
	kids := map[string]any{"libraries": []string{"kids"}}
	byToken(t, one, "sub-a", 4*time.Minute, kids)
	byToken(t, one, "sub-a", 2*time.Minute, kids)
	byToken(t, two, "sub-a", 3*time.Minute, nil)
	if got := r.knownOf("sub-a", 0); got != limitKids {
		t.Errorf("an older token: %s", got)
	}
	byPass(t, two, p, "sub-a", 0, map[string]any{"limited": false})
	if got := r.knownOf("sub-a", 0); got != limitKids {
		t.Errorf("a pass from an older token: %s", got)
	}
	// a token issued a moment before the pass was made, on the other hand,
	// may say something newer
	byPass(t, one, p, "sub-b", 0, map[string]any{"limited": false})
	byToken(t, two, "sub-b", time.Second, kids)
	if got := r.knownOf("sub-b", 0); got != limitKids {
		t.Errorf("a limit beside a pass: %s", got)
	}
	// long after the limit was last said, a pass that says none lifts it
	byToken(t, one, "sub-c", 3*time.Hour, kids)
	byPass(t, one, p, "sub-c", 0, map[string]any{"limited": false})
	if got := r.knownOf("sub-c", 0); got != limitNone {
		t.Errorf("a pass three hours on: %s", got)
	}
}

// Somebody is limited later and only uses the apps: no call says so, and what
// a pass said runs out after a day, also where a token of theirs said the same
// before.
func TestWhatAPassSaidRunsOut(t *testing.T) {
	r := newLimitRig(t)
	p := newPortal(t)
	h := r.replica(p)
	byToken(t, h, "sub-both", time.Hour, nil)
	for _, sub := range []string{"sub-apps", "sub-both"} {
		byPass(t, h, p, sub, 0, map[string]any{"limited": false})
		if got := r.knownOf(sub, app.PassLimitKept-time.Minute); got != limitNone {
			t.Errorf("%s, within a day: %q", sub, got)
		}
		if got := r.knownOf(sub, app.PassLimitKept+time.Second); got != "" {
			t.Errorf("%s, after a day: %q", sub, got)
		}
	}
	if app.PassLimitKept != 24*time.Hour {
		t.Errorf("kept for %s: docs/acquire.md says 24 hours", app.PassLimitKept)
	}
}

// The clocks that date a pass and a token may differ by five seconds: a token
// that seems issued two seconds after a pass was made does not lift its limit,
// one issued ten seconds after does.
func TestTheClocksOfAPassAndATokenMayDiffer(t *testing.T) {
	r := newLimitRig(t)
	p := newPortal(t)
	h := r.replica(p)
	byPass(t, h, p, "sub-a", 20*time.Second, map[string]any{"limited": true, "libraries": []string{"kids"}})
	byToken(t, h, "sub-a", 18*time.Second, nil)
	if got := r.knownOf("sub-a", 0); got != limitKids {
		t.Errorf("two seconds after the pass: %s", got)
	}
	byToken(t, h, "sub-a", 10*time.Second, nil)
	if got := r.knownOf("sub-a", 0); got != limitNone {
		t.Errorf("ten seconds after the pass: %s", got)
	}
}

// A token dated ahead is not the newest until its date: a limit said now
// holds, before it and after it.
func TestATokenDatedAheadLiftsNoLimit(t *testing.T) {
	r := newLimitRig(t)
	h := r.replica(newPortal(t))
	kids := map[string]any{"libraries": []string{"kids"}}
	for _, ahead := range []time.Duration{time.Minute, 365 * 24 * time.Hour} {
		before, after := "before "+ahead.String(), "after "+ahead.String()
		byToken(t, h, before, -ahead, nil)
		byToken(t, h, before, 0, kids)
		byToken(t, h, after, 0, kids)
		byToken(t, h, after, -ahead, nil)
		for _, sub := range []string{before, after} {
			if got := r.knownOf(sub, 0); got != limitKids {
				t.Errorf("a limit said now, none dated ahead, %s: kept %s", sub, got)
			}
		}
	}
	// and a limit dated ahead is lifted by what is said once now has passed it
	byToken(t, h, "sub-a", -time.Hour, kids)
	var issued int64
	r.check(limitPool(t).QueryRow(context.Background(),
		`SELECT (value->>'issued')::bigint FROM acquire_settings WHERE key = 'limit:sub-a'`).Scan(&issued))
	if most := time.Now().Add(5 * time.Second).Unix(); issued > most {
		t.Errorf("kept as said %d seconds after now", issued-most+5)
	}
}

// A token that does not say when it was issued is not taken for the newest.
func TestATokenWithoutATimeLiftsNoLimit(t *testing.T) {
	r := newLimitRig(t)
	h := r.replica(newPortal(t))
	byToken(t, h, "sub-a", time.Minute, map[string]any{"libraries": []string{"kids"}})
	if w, _ := call(t, h, http.MethodGet, "/api/profiles", "", "Authorization", bearer("sub-a", "acquire-user", nil)); w.Code != http.StatusOK {
		t.Fatal(w.Code)
	}
	if got := r.knownOf("sub-a", 0); got != limitKids {
		t.Errorf("kept %s", got)
	}
}
