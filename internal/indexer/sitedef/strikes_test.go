package sitedef

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/indexer"
)

// testClock is a clock a test moves.
type testClock struct {
	mu sync.Mutex
	at time.Time
}

func newTestClock() *testClock {
	return &testClock{at: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *testClock) add(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}

// strikeDefinition logs in by a post, says what a refusal looks like and
// tests the session on index.php.
var strikeDefinition = strings.Replace(strings.Replace(hostLoginDefinition, "METHOD", "post", 1), "search:\n",
	"  error:\n    - selector: div.error\n  test:\n    path: index.php\n    selector: a[href=\"logout.php\"]\nsearch:\n", 1)

// strikeSite is a site whose login answers as answer says; the rest is a
// site that keeps a session.
func strikeSite(t *testing.T, answer func(w http.ResponseWriter, r *http.Request) bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if answer(w, r) {
			return
		}
		_, err := r.Cookie("sid")
		switch r.URL.Path {
		case "/login.php":
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "1", Path: "/"})
			fmt.Fprint(w, `<html>ok</html>`)
		case "/index.php", "/browse.php":
			if err != nil {
				fmt.Fprint(w, `<html><a href="login.php">log in</a></html>`)
				return
			}
			fmt.Fprint(w, `<a href="logout.php">out</a><table><tr class="row"><td><a class="t">Some Item</a><a class="d" href="/get/1">dl</a></td></tr></table>`)
		default:
			fmt.Fprint(w, `<html>Back soon.</html>`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func clockedSite(t *testing.T, y, link string, c *testClock) *Site {
	t.Helper()
	s, err := NewSite(Config{Definition: defFor(t, y, link), Settings: map[string]string{"username": "u", "password": "pw-strike-77"},
		Link: link + "/", MinInterval: time.Millisecond, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// What is not a refusal the site spells out backs the source off however
// often and however long it lasts: it never turns the source off.
func TestOnlyARefusalTheSiteSpellsOutIsAStrike(t *testing.T) {
	errorBox := func(text string) func(w http.ResponseWriter, r *http.Request) bool {
		return func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/login.php" {
				return false
			}
			fmt.Fprintf(w, `<html><div class="error">%s</div></html>`, text)
			return true
		}
	}
	status := func(code int) func(w http.ResponseWriter, r *http.Request) bool {
		return func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/login.php" {
				return false
			}
			w.Header().Set("WWW-Authenticate", `Basic realm="closed"`)
			http.Error(w, http.StatusText(code), code)
			return true
		}
	}
	for name, answer := range map[string]func(w http.ResponseWriter, r *http.Request) bool{
		"a 401 to the login":                 status(http.StatusUnauthorized),
		"a 403 to the login":                 status(http.StatusForbidden),
		"too many attempts, in English":      errorBox("Too many failed attempts. Try again in 15 minutes."),
		"maintenance, in English":            errorBox("The site is down for maintenance."),
		"a quota":                            errorBox("You have exceeded your daily quota, you have to wait until 00:00 UTC next day."),
		"too many attempts, in German":       errorBox("Zu viele Fehlversuche – bitte später erneut versuchen."),
		"too many attempts, in French":       errorBox("Trop de tentatives, réessayez plus tard."),
		"maintenance, in Spanish":            errorBox("Sitio en mantenimiento."),
		"the forum switched off, in Russian": errorBox("Форум временно отключен"),
		"too often, in Chinese":              errorBox("登录尝试过于频繁，请稍后再试"),
		"the test page sends to a notice": func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/index.php" {
				return false
			}
			http.Redirect(w, r, "/notice.php", http.StatusFound)
			return true
		},
		"the login leads to a notice whose test finds no session": func(w http.ResponseWriter, r *http.Request) bool {
			switch r.URL.Path {
			case "/login.php":
				http.Redirect(w, r, "/notice.php", http.StatusFound)
				return true
			case "/index.php":
				fmt.Fprint(w, `<html>Back soon.</html>`)
				return true
			}
			return false
		},
		"the test page refuses": func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/index.php" {
				return false
			}
			http.Error(w, "Forbidden", http.StatusForbidden)
			return true
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := newTestClock()
			srv := strikeSite(t, answer)
			site := clockedSite(t, strikeDefinition, srv.URL, c)
			// Six logins over two and a half hours.
			for i := 1; i <= 6; i++ {
				_, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
				if err == nil || indexer.KindOf(err) == indexer.KindCredentials || strings.HasPrefix(err.Error(), LoginFailed) {
					t.Fatalf("login %d: %v (kind %v)", i, err, indexer.KindOf(err))
				}
				if k := indexer.KindOf(err); k != indexer.KindUnavailable && k != indexer.KindRateLimited {
					t.Fatalf("login %d does not back off: %v (kind %v)", i, err, k)
				}
				c.add(30 * time.Minute)
			}
		})
	}
}

// A refusal the site spells out is a strike; three turn the source off only
// when an hour or more lies between the first and the third.
func TestStrikesTurnASourceOffOnlyOverAnHour(t *testing.T) {
	refuse := func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/login.php" {
			return false
		}
		fmt.Fprint(w, `<html><div class="error">Wrong password for u</div></html>`)
		return true
	}
	login := func(t *testing.T, site *Site) error {
		t.Helper()
		_, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
		if err == nil || !strings.HasPrefix(err.Error(), LoginFailed) || strings.Contains(err.Error(), "pw-strike-77") {
			t.Fatalf("not a strike: %v", err)
		}
		return err
	}

	// Three in ten minutes, then a fourth past the hour.
	c := newTestClock()
	site := clockedSite(t, strikeDefinition, strikeSite(t, refuse).URL, c)
	for i := 1; i <= 3; i++ {
		if err := login(t, site); indexer.KindOf(err) != indexer.KindUnavailable || !strings.Contains(err.Error(), fmt.Sprintf("(%d in a row;", i)) {
			t.Fatalf("strike %d within minutes: %v (kind %v)", i, err, indexer.KindOf(err))
		}
		c.add(5 * time.Minute)
	}
	c.add(50 * time.Minute)
	if err := login(t, site); indexer.KindOf(err) != indexer.KindCredentials ||
		!strings.Contains(err.Error(), "4 times in a row since 2026-12-01 10:00 UTC") || !strings.Contains(err.Error(), "check the settings username and password") {
		t.Fatalf("the fourth, an hour after the first: %v (kind %v)", err, indexer.KindOf(err))
	}

	// Three over an hour: the third turns it off.
	c = newTestClock()
	site = clockedSite(t, strikeDefinition, strikeSite(t, refuse).URL, c)
	for i, after := range []time.Duration{0, 40 * time.Minute, 20 * time.Minute} {
		c.add(after)
		err := login(t, site)
		want := indexer.KindUnavailable
		if i == 2 {
			want = indexer.KindCredentials
		}
		if indexer.KindOf(err) != want {
			t.Fatalf("strike %d: %v (kind %v)", i+1, err, indexer.KindOf(err))
		}
	}

	// A login that works in between starts the count again.
	var mu sync.Mutex
	wrong := true
	c = newTestClock()
	site = clockedSite(t, strikeDefinition, strikeSite(t, func(w http.ResponseWriter, r *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		return wrong && refuse(w, r)
	}).URL, c)
	login(t, site)
	login(t, site)
	mu.Lock()
	wrong = false
	mu.Unlock()
	if _, err := site.Search(context.Background(), indexer.Query{Kind: "search"}); err != nil {
		t.Fatal(err)
	}
	site.mu.Lock()
	site.loggedIn = false
	site.mu.Unlock()
	mu.Lock()
	wrong = true
	mu.Unlock()
	c.add(2 * time.Hour)
	if err := login(t, site); indexer.KindOf(err) != indexer.KindUnavailable || !strings.Contains(err.Error(), "(1 in a row;") {
		t.Fatalf("after a login that worked: %v", err)
	}
}

// The test page without a session is a strike when the login led where the
// definition expects; a login that led to a page it does not name, whose
// test then finds no session, backs off.
func TestATestPageWithoutASessionIsAStrikeOnlyAfterALoginThatWentWell(t *testing.T) {
	for name, c := range map[string]struct {
		login  string // where the login sends
		strike bool
	}{
		"the login answers itself":    {"", true},
		"the login sends to the top":  {"/", true},
		"the login sends to the test": {"/index.php", true},
		"the login sends to a notice": {"/notice.php", false},
	} {
		t.Run(name, func(t *testing.T) {
			srv := strikeSite(t, func(w http.ResponseWriter, r *http.Request) bool {
				switch r.URL.Path {
				case "/login.php":
					if c.login != "" {
						http.Redirect(w, r, c.login, http.StatusFound)
						return true
					}
					fmt.Fprint(w, `<html>ok</html>`)
					return true
				case "/index.php":
					fmt.Fprint(w, `<html>no session here</html>`)
					return true
				}
				return false
			})
			site := clockedSite(t, strikeDefinition, srv.URL, newTestClock())
			_, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
			if got := err != nil && strings.HasPrefix(err.Error(), LoginFailed); got != c.strike || indexer.KindOf(err) != indexer.KindUnavailable {
				t.Fatalf("strike = %v, want %v: %v (kind %v)", got, c.strike, err, indexer.KindOf(err))
			}
		})
	}
}
