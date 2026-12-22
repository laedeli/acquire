package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// saidAt is what one call says of a person's limit, true at some second from
// lo to hi: a token's is one second, a pass's the 100 before it was made.
type saidAt struct {
	pass   bool
	lo, hi int
	limit  string
}

func passAt(made int, limit string) saidAt { return saidAt{true, made - 100, made, limit} }
func tokenAt(sec int, limit string) saidAt { return saidAt{false, sec, sec, limit} }

func (s saidAt) said() SaidLimit {
	at := func(n int) time.Time { return time.Unix(1_800_000_000+int64(n), 0) }
	out := SaidLimit{Limit: json.RawMessage(s.limit), From: at(s.lo), To: at(s.hi)}
	if s.pass {
		out.Until = at(s.hi + 100_000)
	}
	return out
}

// limitWithin reports whether limit a shows nothing that b does not.
func limitWithin(t *testing.T, a, b string) bool {
	t.Helper()
	var x, y *struct {
		Libraries []string `json:"libraries"`
		MaxRating *int     `json:"maxRating"`
	}
	if err := json.Unmarshal([]byte(a), &x); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(b), &y); err != nil {
		t.Fatal(err)
	}
	if y == nil {
		return true
	}
	if x == nil || y.MaxRating != nil && (x.MaxRating == nil || *x.MaxRating > *y.MaxRating) {
		return false
	}
	if y.Libraries == nil {
		return true
	}
	return x.Libraries != nil && !slices.ContainsFunc(x.Libraries, func(id string) bool { return !slices.Contains(y.Libraries, id) })
}

func limitStore(t *testing.T) (st *Store, keep func(sub string, s saidAt), read func(sub string) string) {
	t.Helper()
	pool := testPool(t)
	ctx := context.Background()
	if err := migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	st = &Store{pool: pool}
	keep = func(sub string, s saidAt) {
		t.Helper()
		if err := st.KeepLimit(ctx, sub, s.said()); err != nil {
			t.Fatal(err)
		}
	}
	read = func(sub string) string {
		t.Helper()
		var got json.RawMessage
		known, err := st.KeptLimit(ctx, sub, time.Unix(1_800_000_000, 0), &got)
		if err != nil || !known {
			t.Fatalf("known %t, %v", known, err)
		}
		return string(got)
	}
	return st, keep, read
}

// Whatever is said in whatever order, what is kept is within every limit that
// may be the newest said, not only within the one that is. Passes that go on
// saying one thing get it kept within two of their spans, and a token surely
// newer at once.
func TestAKeptLimitIsWithinEveryOneThatMayBeTheNewest(t *testing.T) {
	_, keep, read := limitStore(t)
	limits := []string{`null`, `null`, `{"libraries": ["a"]}`, `{"libraries": ["a", "b"]}`, `{"libraries": ["a", "b", "c"]}`, `{"libraries": ["b", "c"]}`,
		`{"libraries": []}`, `{"libraries": null, "maxRating": 6}`, `{"libraries": null, "maxRating": 12}`, `{"libraries": ["a"], "maxRating": 12}`}
	for _, span := range []int{150, 400} {
		rnd := rand.New(rand.NewPCG(150, uint64(span)))
		for n := range 1000 {
			sub := fmt.Sprintf("sub-%d-%d", span, n)
			truth := map[int]string{}
			for k := range 10 {
				truth[k] = limits[rnd.IntN(len(limits))]
			}
			var said []saidAt
			for range 3 + rnd.IntN(8) {
				sec := rnd.IntN(span)
				s := tokenAt(sec, truth[sec/50])
				if rnd.IntN(3) > 0 {
					s = passAt(sec+rnd.IntN(100), truth[sec/50])
				}
				said = append(said, s)
				keep(sub, s)
				got, lo := read(sub), -1000
				for _, x := range said {
					lo = max(lo, x.lo)
				}
				for _, x := range said {
					if x.hi >= lo && !limitWithin(t, got, x.limit) {
						t.Fatalf("kept %s, though %s may be the newest, after %v", got, x.limit, said)
					}
				}
			}
			last, since := limits[rnd.IntN(len(limits))], -1
			for sec := 600; sec <= 840; sec += 20 {
				keep(sub, passAt(sec, last))
				if read(sub) != last {
					since = -1
				} else if since < 0 {
					since = sec - 600
				}
			}
			if since < 0 || since > 200 {
				t.Fatalf("passes that go on saying %s: kept after %d s (-1 for never), after %v", last, since, said)
			}
			last = limits[rnd.IntN(len(limits))]
			keep(sub, tokenAt(1300, last))
			if got := read(sub); got != last {
				t.Fatalf("kept %s after a newer token said %s, after %v", got, last, said)
			}
		}
	}
}

// What is true is widened or lifted while passes go on: a change alone takes
// effect after one of their spans, one soon after another after two at most.
func TestAWidenedLimitTakesEffect(t *testing.T) {
	_, keep, read := limitStore(t)
	const (
		a, ab, abc = `{"libraries": ["a"]}`, `{"libraries": ["a", "b"]}`, `{"libraries": ["a", "b", "c"]}`
		ac, none   = `{"libraries": ["a", "c"]}`, `null`
	)
	for name, c := range map[string]struct {
		steps  []string
		within int
	}{
		"lifted":                {[]string{a, none}, 110},
		"widened":               {[]string{a, ab}, 110},
		"widened twice":         {[]string{a, ab, abc}, 200},
		"widened, then lifted":  {[]string{a, ab, none}, 200},
		"widened, then another": {[]string{a, ab, ac}, 200},
		"one after another":     {[]string{a, ab, ac, abc, none}, 200},
	} {
		sec, last := 0, c.steps[len(c.steps)-1]
		for _, limit := range c.steps[:len(c.steps)-1] {
			for range 4 { // each but the last is true for 40 seconds
				keep(name, passAt(sec, limit))
				sec += 10
			}
		}
		first := sec
		for keep(name, passAt(sec, last)); read(name) != last && sec-first <= c.within; keep(name, passAt(sec, last)) {
			sec += 10
		}
		if sec-first > c.within {
			t.Errorf("%s: %s is kept %d s after %s was first said", name, read(name), sec-first, last)
		}
	}
}

// The rows docs/acquire.md says to delete, by its two statements: what a pass
// said, on going back to an older release, and what is dated ahead.
func TestTheRowsOfKeptLimitsToDelete(t *testing.T) {
	st, _, _ := limitStore(t)
	ctx := context.Background()
	now := time.Now().Unix()
	for key, doc := range map[string]string{
		"search":       `{"until": 5}`,
		"limits":       `{"until": 5, "issued": 99999999999}`,
		"limit:token":  fmt.Sprintf(`{"limit": null, "from": %d, "issued": %d, "until": null}`, now, now),
		"limit:before": `{"limit": null, "issued": 1}`,
		"limit:pass":   fmt.Sprintf(`{"limit": null, "from": %d, "issued": %d, "until": %d}`, now-7200, now+5, now+86400),
		"limit:ahead":  fmt.Sprintf(`{"limit": null, "from": %d, "issued": %d, "until": null}`, now+3600, now+3600),
	} {
		if _, err := st.pool.Exec(ctx, `INSERT INTO acquire_settings (key, value) VALUES ($1, $2::jsonb)`, key, doc); err != nil {
			t.Fatal(err)
		}
	}
	for statement, want := range map[string]string{
		`DELETE FROM acquire_settings WHERE key LIKE 'limit:%' AND value->>'until' IS NOT NULL`:                                 "limit:pass",
		`DELETE FROM acquire_settings WHERE key LIKE 'limit:%' AND (value->>'issued')::bigint > extract(epoch FROM now()) + 60`: "limit:ahead",
	} {
		var key string
		if err := st.pool.QueryRow(ctx, `WITH gone AS (`+statement+` RETURNING key) SELECT string_agg(key, ' ') FROM gone`).Scan(&key); err != nil {
			t.Fatal(err)
		}
		if key != want {
			t.Errorf("deleted %q, want %q", key, want)
		}
	}
}
