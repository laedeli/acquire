package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"
)

// The limit kept of a person after what their calls said, in the order they
// were written: a token says it of one second, a pass of the 100 seconds
// before it was made, and what a pass said is known for 1,000 seconds.
func TestTheLimitKeptIsTheNewestSaid(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	st := &Store{pool: pool}
	base := time.Unix(1_800_000_000, 0)
	at := func(sec int) time.Time { return base.Add(time.Duration(sec) * time.Second) }
	token := func(limit string, sec int) SaidLimit {
		return SaidLimit{Limit: json.RawMessage(limit), From: at(sec), To: at(sec)}
	}
	pass := func(limit string, sec int) SaidLimit {
		return SaidLimit{Limit: json.RawMessage(limit), From: at(sec - 100), To: at(sec), Until: at(sec + 1000)}
	}
	const (
		none     = `null`
		kids     = `{"libraries": ["kids"]}`
		films    = `{"libraries": ["films"]}`
		both     = `{"libraries": ["films", "kids"]}`
		twelve   = `{"libraries": null, "maxRating": 12}`
		six      = `{"libraries": null, "maxRating": 6}`
		notKnown = "not known"
	)
	for name, c := range map[string]struct {
		said []SaidLimit
		read int
		want string
	}{
		// one clock for tokens: when they were issued
		"a newer token":                      {[]SaidLimit{token(kids, 10), token(none, 20)}, 20, none},
		"an older token used late":           {[]SaidLimit{token(kids, 20), token(none, 10)}, 20, kids},
		"given, lifted, given":               {[]SaidLimit{token(kids, 10), token(none, 20), token(kids, 30)}, 30, kids},
		"the same again, then one between":   {[]SaidLimit{token(kids, 10), token(kids, 30), token(none, 20)}, 30, kids},
		"none again, then a limit between":   {[]SaidLimit{token(none, 10), token(none, 30), token(kids, 20)}, 30, none},
		"two tokens of one second":           {[]SaidLimit{token(kids, 10), token(none, 10)}, 10, kids},
		"two of one second, the other way":   {[]SaidLimit{token(none, 10), token(kids, 10)}, 10, kids},
		"a token's word does not run out":    {[]SaidLimit{token(none, 10)}, 1 << 30, none},
		"a limit of a token does not either": {[]SaidLimit{token(kids, 10)}, 1 << 30, kids},

		// a pass is from some time before it was made
		"a pass that says none after a limit":             {[]SaidLimit{token(kids, 10), pass(none, 50)}, 50, kids},
		"a pass made long after the limit":                {[]SaidLimit{token(kids, 10), pass(none, 111)}, 111, none},
		"passes that say none do not renew the limit":     {[]SaidLimit{token(kids, 10), pass(none, 50), pass(none, 100), pass(none, 111)}, 111, none},
		"a pass that names a limit after none":            {[]SaidLimit{token(none, 10), pass(kids, 50)}, 50, kids},
		"a pass made before the newer token":              {[]SaidLimit{token(none, 50), pass(kids, 40)}, 50, none},
		"a token issued before the pass says a limit":     {[]SaidLimit{pass(none, 50), token(kids, 40)}, 50, kids},
		"a token from long before the pass":               {[]SaidLimit{pass(none, 150), token(kids, 40)}, 150, none},
		"a token between an older token and a pass":       {[]SaidLimit{token(none, 40), pass(none, 50), token(kids, 30)}, 50, none},
		"a limit of a pass is newer than the limit alone": {[]SaidLimit{token(none, 10), pass(kids, 50), token(none, 40)}, 50, kids},
		"a token after both":                              {[]SaidLimit{token(kids, 10), pass(none, 50), token(none, 60)}, 60, none},

		// neither sure to be newer: the stricter of both
		"fewer libraries first":  {[]SaidLimit{token(kids, 10), pass(both, 50)}, 50, kids},
		"fewer libraries after":  {[]SaidLimit{token(both, 10), pass(kids, 50)}, 50, kids},
		"no library in common":   {[]SaidLimit{token(kids, 10), pass(films, 50)}, 50, `{"libraries": []}`},
		"the lower age first":    {[]SaidLimit{token(six, 10), pass(twelve, 50)}, 50, six},
		"the lower age after":    {[]SaidLimit{token(twelve, 10), pass(six, 50)}, 50, six},
		"libraries and an age":   {[]SaidLimit{token(kids, 10), pass(twelve, 50)}, 50, `{"libraries": ["kids"], "maxRating": 12}`},
		"until surely newer":     {[]SaidLimit{token(kids, 10), pass(films, 50), pass(films, 90), pass(films, 151)}, 151, films},
		"an age and libraries":   {[]SaidLimit{token(twelve, 10), pass(kids, 50)}, 50, `{"libraries": ["kids"], "maxRating": 12}`},
		"the mixed one runs out": {[]SaidLimit{token(kids, 10), pass(films, 50)}, 1050, notKnown},

		// a looser limit, which may be the newest, is not forgotten
		"none, maybe older than a looser limit":       {[]SaidLimit{token(kids, 0), pass(both, 80), pass(none, 101)}, 101, both},
		"a token's none, maybe older than it":         {[]SaidLimit{token(kids, 0), pass(both, 80), token(none, 1)}, 80, both},
		"none, surely newer than it":                  {[]SaidLimit{token(kids, 0), pass(both, 80), pass(none, 181)}, 181, none},
		"another limit, maybe older than it":          {[]SaidLimit{token(`{"libraries": []}`, 0), pass(kids, 80), pass(films, 101)}, 101, `{"libraries": []}`},
		"a looser limit said again and again":         {[]SaidLimit{token(kids, 0), pass(both, 50), pass(both, 90), pass(both, 101)}, 101, both},
		"a looser limit, then an older token's limit": {[]SaidLimit{token(kids, 0), pass(both, 80), token(kids, 1)}, 80, kids},

		// what a pass said runs out
		"a pass's word":                     {[]SaidLimit{pass(none, 0)}, 999, none},
		"a pass's word, run out":            {[]SaidLimit{pass(none, 0)}, 1000, notKnown},
		"a pass's limit, run out":           {[]SaidLimit{pass(kids, 0)}, 1000, notKnown},
		"said again by a pass":              {[]SaidLimit{pass(none, 0), pass(none, 500)}, 1499, none},
		"said again, run out":               {[]SaidLimit{pass(none, 0), pass(none, 500)}, 1500, notKnown},
		"a token, then a pass that agrees":  {[]SaidLimit{token(none, 0), pass(none, 500)}, 1500, notKnown},
		"a pass, then a token that agrees":  {[]SaidLimit{pass(none, 0), token(none, 500)}, 1 << 30, none},
		"an older pass that agrees":         {[]SaidLimit{token(none, 500), pass(none, 450)}, 1 << 30, none},
		"a token's limit after a pass's no": {[]SaidLimit{pass(none, 50), token(kids, 40)}, 1 << 30, kids},
		"a token's limit, a pass's no":      {[]SaidLimit{token(kids, 40), pass(none, 50)}, 1 << 30, kids},
	} {
		if _, err := pool.Exec(ctx, `DELETE FROM acquire_settings`); err != nil {
			t.Fatal(err)
		}
		for _, said := range c.said {
			if err := st.KeepLimit(ctx, "sub-a", said); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		var got any
		known, err := st.KeptLimit(ctx, "sub-a", at(c.read), &got)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !known {
			if c.want != notKnown {
				t.Errorf("%s: not known, want %s", name, c.want)
			}
			continue
		}
		var want any
		if c.want == notKnown || json.Unmarshal([]byte(c.want), &want) != nil {
			t.Errorf("%s: %v, want it not known", name, got)
			continue
		}
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		if string(g) != string(w) {
			t.Errorf("%s: %s, want %s", name, g, w)
		}
	}
}

// A document from before the times: with an issue time alone it is that
// token's word; without one its age is not known, so neither is the limit,
// and anything said takes its place.
func TestAKeptLimitFromBeforeItsTimes(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	st := &Store{pool: pool}
	base := time.Unix(1_800_000_000, 0)
	put := func(doc string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO acquire_settings (key, value) VALUES ('limit:sub-a', $1::jsonb)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, doc); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string {
		t.Helper()
		var got any
		known, err := st.KeptLimit(ctx, "sub-a", base, &got)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(got)
		if !known {
			return "not known"
		}
		return string(b)
	}
	none := func(from, to int) SaidLimit {
		return SaidLimit{Limit: nil, From: base.Add(time.Duration(from) * time.Second), To: base.Add(time.Duration(to) * time.Second)}
	}
	const kids = `{"libraries":["kids"]}`

	put(`{"limit": ` + kids + `, "issued": 1800000000}`)
	if got := read(); got != kids {
		t.Errorf("with an issue time: %s", got)
	}
	for _, said := range []SaidLimit{none(-1, -1), none(-50, 50)} {
		if err := st.KeepLimit(ctx, "sub-a", said); err != nil {
			t.Fatal(err)
		}
		if got := read(); got != kids {
			t.Errorf("after one that is not surely newer: %s", got)
		}
	}
	if err := st.KeepLimit(ctx, "sub-a", none(1, 1)); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "null" {
		t.Errorf("after a newer one: %s", got)
	}

	for _, doc := range []string{`{"limit": null}`, `{"limit": null, "issued": null}`, `{"limit": ` + kids + `}`, `{"issued": 1800000000}`} {
		put(doc)
		if got := read(); got != "not known" {
			t.Errorf("%s: %s", doc, got)
		}
	}
	put(`{"limit": ` + kids + `}`)
	if err := st.KeepLimit(ctx, "sub-a", none(-5000, -4000)); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != "null" {
		t.Errorf("one said after a document without a time: %s", got)
	}
}

// Random histories of one person: what is true changes each minute, tokens and
// passes say it, and are used in any order. Whatever the order, what is kept
// shows nothing that the newest said does not, and one said surely later than
// all of it takes its place in the end.
func TestAKeptLimitIsNeverLooserThanTheNewestSaid(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	st := &Store{pool: pool}
	type limit struct {
		Libraries []string `json:"libraries"`
		MaxRating *int     `json:"maxRating,omitempty"`
	}
	six, twelve := 6, 12
	limits := []*limit{nil, nil, {Libraries: []string{"a"}}, {Libraries: []string{"a", "b"}}, {Libraries: []string{"a", "b", "c"}},
		{Libraries: []string{"b", "c"}}, {MaxRating: &six}, {MaxRating: &twelve}}
	within := func(a, b *limit) bool {
		switch {
		case b == nil:
			return true
		case a == nil:
			return false
		case b.MaxRating != nil && (a.MaxRating == nil || *a.MaxRating > *b.MaxRating):
			return false
		case b.Libraries == nil:
			return true
		case a.Libraries == nil:
			return false
		}
		for _, id := range a.Libraries {
			if !slices.Contains(b.Libraries, id) {
				return false
			}
		}
		return true
	}
	base := time.Unix(1_800_000_000, 0)
	at := func(sec int) time.Time { return base.Add(time.Duration(sec) * time.Second) }
	text := func(l *limit) string { b, _ := json.Marshal(l); return string(b) }
	rnd := rand.New(rand.NewPCG(1, 2))
	for n := range 1500 {
		sub := fmt.Sprint("sub-", n)
		truth := map[int]*limit{}
		for minute := range 7 {
			truth[minute] = limits[rnd.IntN(len(limits))]
		}
		newest, history := -1, ""
		// every other history within three minutes, where the order is open more often
		span := 180 + 220*(n%2)
		for range 3 + rnd.IntN(8) {
			sec := rnd.IntN(span)
			l := truth[sec/60]
			said := SaidLimit{Limit: l, From: at(sec), To: at(sec)}
			if rnd.IntN(2) == 0 {
				made := sec + rnd.IntN(100)
				said.From, said.To, said.Until = at(made-100), at(made), at(100_000)
			}
			if err := st.KeepLimit(ctx, sub, said); err != nil {
				t.Fatal(err)
			}
			history += fmt.Sprintf(" %s@%d[%d,%d]", text(l), sec, said.From.Unix()-base.Unix(), said.To.Unix()-base.Unix())
			newest = max(newest, sec)
			var got *limit
			if known, err := st.KeptLimit(ctx, sub, base, &got); err != nil || !known {
				t.Fatalf("known %t, %v", known, err)
			}
			if !within(got, truth[newest/60]) {
				t.Fatalf("kept %s, the newest said %s; said:%s", text(got), text(truth[newest/60]), history)
			}
		}
		// passes in a row that say one thing: it is kept once they have for long enough
		last := limits[rnd.IntN(len(limits))]
		for made := 510; made <= 810; made += 50 {
			if err := st.KeepLimit(ctx, sub, SaidLimit{Limit: last, From: at(made - 100), To: at(made), Until: at(100_000)}); err != nil {
				t.Fatal(err)
			}
		}
		var got *limit
		if _, err := st.KeptLimit(ctx, sub, base, &got); err != nil || text(got) != text(last) {
			t.Fatalf("kept %s after passes that said %s (%v); said:%s", text(got), text(last), err, history)
		}
	}
}

// Replicas that write at once, in any order: the newest token's word stays.
func TestLimitsWrittenAtOnceKeepTheNewest(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	st := &Store{pool: pool}
	base := time.Unix(1_800_000_000, 0)
	const people, tokens = 15, 12
	for person := range people {
		sub := "sub-" + string(rune('a'+person))
		start := make(chan struct{})
		var wg sync.WaitGroup
		for _, i := range rand.Perm(tokens) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				at := base.Add(time.Duration(i) * time.Second)
				// the newest names the age 11, the others lower and higher ones and none
				var limit any = map[string]any{"libraries": nil, "maxRating": (i * 7) % 18}
				if i == tokens-1 {
					limit = map[string]any{"libraries": nil, "maxRating": 11}
				} else if i%3 == 0 {
					limit = nil
				}
				if err := st.KeepLimit(ctx, sub, SaidLimit{Limit: limit, From: at, To: at}); err != nil {
					t.Error(err)
				}
			}()
		}
		close(start)
		wg.Wait()
		var got struct{ MaxRating *int }
		known, err := st.KeptLimit(ctx, sub, base, &got)
		if err != nil || !known || got.MaxRating == nil || *got.MaxRating != 11 {
			t.Errorf("%s: %+v, known %t, %v", sub, got, known, err)
		}
	}
}
