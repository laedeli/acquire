package httpapi

// What a call with a person's own token keeps of their limit, and how long a
// stream of live events keeps the one it started with.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// limitPool is a connection of the test's own to the rig's schema.
func limitPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn, sep := os.Getenv("TEST_DSN"), "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	pool, err := pgxpool.New(context.Background(), dsn+sep+"search_path=acquire_httpapi_test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func keptOf(t *testing.T, pool *pgxpool.Pool, sub string) (limit string, written time.Time) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT (value->'limit')::text, updated_at FROM acquire_settings WHERE key = $1`,
		"limit:"+sub).Scan(&limit, &written); err != nil {
		t.Fatalf("the limit kept of %s: %v", sub, err)
	}
	return limit, written
}

func TestAnOlderTokenLeavesANewerLimit(t *testing.T) {
	r := newLimitRig(t)
	pool := limitPool(t)
	token := func(ago time.Duration, claims map[string]any) string {
		claims["iat"] = time.Now().Add(-ago).Unix()
		return bearer("sub-kids", "acquire-user", claims)
	}
	kids := func() map[string]any { return map[string]any{"libraries": []string{"kids"}} }

	r.get(token(2*time.Minute, kids()), "/api/profiles")
	limit, written := keptOf(t, pool, "sub-kids")
	if !strings.Contains(limit, "kids") {
		t.Fatalf("kept %s", limit)
	}
	// a token from before the limit, still valid, says none: nothing is written
	r.get(token(4*time.Minute, map[string]any{}), "/api/profiles")
	if got, again := keptOf(t, pool, "sub-kids"); got != limit || !again.Equal(written) {
		t.Errorf("an older token changed the limit to %s", got)
	}
	// the same limit again, from a newer token: its time is kept, so one
	// issued between the two that says none changes nothing
	r.get(token(time.Minute, kids()), "/api/profiles")
	r.get(token(90*time.Second, map[string]any{}), "/api/profiles")
	if got, _ := keptOf(t, pool, "sub-kids"); got != limit {
		t.Errorf("a token older than the last that said the limit changed it to %s", got)
	}
	// a newer one that says none lifts it
	r.get(token(0, map[string]any{}), "/api/profiles")
	if got, _ := keptOf(t, pool, "sub-kids"); got != "null" {
		t.Errorf("a newer token left %s", got)
	}
}

func TestKeepingALimitNeverHoldsACallUp(t *testing.T) {
	ctx := context.Background()
	r := newLimitRig(t)
	pool := limitPool(t)
	now := time.Now().Unix()
	limitedKids := bearer("sub-kids", "acquire-user", map[string]any{"iat": now, "libraries": []string{"kids"}})
	r.get(limitedKids, "/api/profiles")

	tx, err := pool.Begin(ctx)
	r.check(err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT 1 FROM acquire_settings WHERE key = 'limit:sub-kids' FOR UPDATE`)
	r.check(err)
	took := func(token string) time.Duration {
		t.Helper()
		bounded, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		req := httptest.NewRequest(http.MethodGet, "/api/profiles", nil).WithContext(bounded)
		req.Header.Set("Authorization", token)
		w, at := httptest.NewRecorder(), time.Now()
		r.h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("with the row held by another: %d %s", w.Code, w.Body.String())
		}
		return time.Since(at)
	}
	// what is kept already asks for no row
	if d := took(limitedKids); d > time.Second {
		t.Errorf("the limit kept already held the call up %s", d)
	}
	// another limit waits for it, and not for long
	if d := took(bearer("sub-kids", "acquire-user", map[string]any{"iat": now, "libraries": []string{"films"}})); d > 3*time.Second {
		t.Errorf("a changed limit held the call up %s", d)
	}
	// what was kept is remembered: the database is not asked for it again
	r.check(tx.Rollback(ctx))
	_, err = pool.Exec(ctx, `DELETE FROM acquire_settings WHERE key = 'limit:sub-kids'`)
	r.check(err)
	r.get(limitedKids, "/api/profiles")
	var rows int
	r.check(pool.QueryRow(ctx, `SELECT count(*) FROM acquire_settings WHERE key = 'limit:sub-kids'`).Scan(&rows))
	if rows != 0 {
		t.Errorf("the database was asked for a limit remembered as kept")
	}
}

func TestALiveStreamEndsWithItsToken(t *testing.T) {
	r := newLimitRig(t)
	open := func(sub, role string, claims map[string]any) time.Duration {
		t.Helper()
		claims["exp"] = time.Now().Unix() + 2
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		req := httptest.NewRequest(http.MethodGet, "/api/events", nil).WithContext(ctx)
		req.Header.Set("Authorization", bearer(sub, role, claims))
		w, at := httptest.NewRecorder(), time.Now()
		r.h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", sub, w.Code, w.Body.String())
		}
		return time.Since(at)
	}
	if d := open("sub-kids", "acquire-user", map[string]any{"libraries": []string{"kids"}}); d > 3*time.Second {
		t.Errorf("a limited person's stream went on %s", d)
	}
	// a limit may be given to a person who has none
	if d := open("sub-free", "acquire-user", map[string]any{}); d > 3*time.Second {
		t.Errorf("a person's stream went on %s", d)
	}
	if d := open("sub-admin", "acquire-admin", map[string]any{}); d < 3500*time.Millisecond {
		t.Errorf("an admin's stream ended after %s", d)
	}
}
