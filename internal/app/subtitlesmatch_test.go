package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/laedeli/acquire/internal/events"
	"github.com/laedeli/acquire/internal/identity"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// filmIDs is a movie's ids as the catalog's subtitle answer says them.
func filmIDs(tmdb, imdb string) map[string]any {
	ids := map[string]any{}
	if tmdb != "" {
		ids["tmdb"] = tmdb
	}
	if imdb != "" {
		ids["imdb"] = imdb
	}
	return map[string]any{"externalIds": ids}
}

// matchRig is a rig with the languages given (English is each title's own) and
// one movie acquire tracks, the catalog saying its ids.
func matchRig(t *testing.T, budget int, langs ...string) (*subtitleRig, *catalogTitle) {
	t.Helper()
	r := newSubtitleRig(t, budget)
	r.cat.langs = append([]string{"en"}, langs...)
	r.movie(t, "item-m", 101, "tt0000101", "A Film")
	ti := &catalogTitle{attachable: true, subs: []katalog.CatalogSubtitle{{ID: "own-en", Language: "en"}},
		ids: filmIDs("101", "tt0000101")}
	r.cat.titles["item-m"] = ti
	return r, ti
}

// anew matches the title to film 202 in the catalog.
func anew(ti *catalogTitle) { ti.ids = filmIDs("202", "tt0000202") }

// ask has a language searched at the next pass, and runs it: a reading of the
// title, as any search has.
func (r *subtitleRig) ask(t *testing.T, item, lang string) {
	t.Helper()
	if _, err := r.svc.FindSubtitles(context.Background(), []store.SubtitleKey{{ItemID: item, Language: lang}}); err != nil {
		t.Fatal(err)
	}
	r.svc.SubtitlePass(context.Background())
}

func (r *subtitleRig) title(t *testing.T, item string) store.SubtitleTitle {
	t.Helper()
	ti, err := r.svc.st.SubtitleTitleByID(context.Background(), item)
	if err != nil {
		t.Fatal(err)
	}
	return ti
}

func (r *subtitleRig) row(t *testing.T, item, lang string) SubtitleItem {
	t.Helper()
	rows, err := r.svc.SubtitleList(context.Background(), "", lang, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range rows {
		if it.ItemID == item {
			return it
		}
	}
	t.Fatalf("no row %s %s", item, lang)
	return SubtitleItem{}
}

func (r *subtitleRig) detached() []string {
	r.cat.mu.Lock()
	defer r.cat.mu.Unlock()
	out := slices.Clone(r.cat.detached)
	slices.Sort(out)
	return out
}

func today() string { return time.Now().UTC().Format("2006-01-02") }

// A title with a subtitle fetched by id, one more found and waiting and one
// language nothing was found for is matched to another film: at the next
// reading the waiting one is dropped and not downloaded, the fetched one is
// taken off, and every language is searched at once, by the new ids. The
// title's own stays.
func TestATitleMatchedAnewGetsItsOwnSubtitles(t *testing.T) {
	r, ti := matchRig(t, 1, "de", "fr", "zh")
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil),
		osResult(12, "zh-cn", "A.Film.WEB", 10, false, nil)}
	r.svc.SubtitlePass(context.Background())
	if w := r.want(t, "item-m", "de"); w.State != store.SubtitleHas || w.SubtitleID != "att-1" {
		t.Fatalf("German: %+v", w)
	}
	if w := r.want(t, "item-m", "zh"); w.State != store.SubtitleFound {
		t.Fatalf("Chinese waits: %+v", w)
	}
	if w := r.want(t, "item-m", "fr"); w.State != store.SubtitleNotFound || w.NextAt == nil {
		t.Fatalf("French: %+v", w)
	}
	if it := r.row(t, "item-m", "de"); it.MatchedAnew != "" || it.SubtitleSourceUnknown || r.title(t, "item-m").MatchedAnewAt != nil {
		t.Errorf("not matched anew yet: %+v", it)
	}

	anew(ti)
	r.src.results["202"] = []map[string]any{osResult(81, "de", "Another.Film.WEB", 10, false, nil),
		osResult(82, "zh-cn", "Another.Film.WEB", 10, false, nil)}
	r.svc.cfg.SubtitleDailyBudget = 18 // the day the waiting one would be downloaded
	before := len(r.src.searches)
	r.svc.SubtitlePass(context.Background())

	if !slices.Equal(r.src.downloads, []int64{11, 81, 82}) {
		t.Errorf("downloads (12 is the old film's): %v", r.src.downloads)
	}
	if got := r.detached(); !slices.Equal(got, []string{"att-1"}) {
		t.Errorf("taken off: %v", got)
	}
	// the file taken off is not blocked: matched back, the title has it again
	if w := r.want(t, "item-m", "de"); w.State != store.SubtitleHas || w.FileID != 81 || len(w.Blocked) != 0 {
		t.Errorf("German of the new film: %+v", w)
	}
	if w := r.want(t, "item-m", "zh"); w.State != store.SubtitleHas || w.FileID != 82 {
		t.Errorf("Chinese of the new film: %+v", w)
	}
	// the week's wait for French went with the old film: searched at once, and counted from one
	if w := r.want(t, "item-m", "fr"); w.State != store.SubtitleNotFound || w.Searches != 1 {
		t.Errorf("French: %+v", w)
	}
	if after := r.src.searches[before:]; len(after) != 1 || !strings.Contains(after[0], "imdb_id=202") ||
		!strings.Contains(after[0], "tmdb_id=202") || !strings.Contains(after[0], "languages=de%2Cfr%2Czh-cn%2Czh-tw") {
		t.Errorf("the search: %v", after)
	}
	if w := r.want(t, "item-m", "en"); w.State != store.SubtitleHas || w.HasKind != "own" {
		t.Errorf("English: %+v", w)
	}
	got := r.title(t, "item-m")
	if got.IMDbID != "tt0000202" || got.TMDBID != 202 || got.MatchedAnewAt == nil {
		t.Errorf("the title: %+v", got)
	}
	if it := r.row(t, "item-m", "de"); it.MatchedAnew != today() || it.SubtitleSourceUnknown {
		t.Errorf("its row: %+v", it)
	}
}

// A subtitle matched by the file's own fingerprint belongs to the file, and
// one an admin picked, and the title's own that a model made, are not
// acquire's to take back: they stay.
func TestWhatStaysWhenATitleIsMatchedAnew(t *testing.T) {
	r, ti := matchRig(t, 18, "de", "es", "fr", "it", "zh")
	ai := "transcribed"
	ti.subs = append(ti.subs, katalog.CatalogSubtitle{ID: "made-es", Language: "es", Origin: &ai, Attached: true})
	ti.original = &katalog.Original{SizeBytes: 1000, Sum64: "1111111111111111"}
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, true, nil),
		osResult(12, "zh-cn", "A.Film.WEB", 10, false, nil), osResult(13, "it", "A.Film.WEB", 10, false, nil)}
	ctx := context.Background()
	r.svc.SubtitlePass(ctx)
	k := store.SubtitleKey{ItemID: "item-m", Language: "it"}
	r.src.results["101"] = append(r.src.results["101"], osResult(14, "it", "A.Film.BluRay", 1, false, nil))
	found, err := r.svc.SearchSubtitleTitle(ctx, k)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range found.Candidates {
		if c.FileID == 14 {
			if err := r.svc.PickSubtitle(ctx, k, c, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	byFile, picked, byID := r.want(t, "item-m", "de"), r.want(t, "item-m", "it"), r.want(t, "item-m", "zh")
	if byFile.Match != "file" || picked.AttachedHow != "manual" || byID.SubtitleID == "" {
		t.Fatalf("set up: %+v %+v %+v", byFile, picked, byID)
	}
	off := len(r.detached()) // the pick took the place of the one before

	anew(ti)
	r.ask(t, "item-m", "fr")

	if got := r.detached(); len(got) != off+1 || !slices.Contains(got, byID.SubtitleID) {
		t.Errorf("taken off: %v, want %s alone", got[off:], byID.SubtitleID)
	}
	for _, w := range []store.SubtitleWant{byFile, picked} {
		if now := r.want(t, "item-m", w.Language); now.State != store.SubtitleHas || now.SubtitleID != w.SubtitleID {
			t.Errorf("%s stays: %+v", w.Language, now)
		}
		if it := r.row(t, "item-m", w.Language); it.SubtitleSourceUnknown {
			t.Errorf("%s: its source is known: %+v", w.Language, it)
		}
	}
	if w := r.want(t, "item-m", "es"); w.State != store.SubtitleHas || w.HasKind != "ai" {
		t.Errorf("the model's: %+v", w)
	}
}

// A subtitle acquire attached before it kept what it was found by stays, and
// the title's page and its row say so.
func TestASubtitleOfUnknownSourceStays(t *testing.T) {
	r, ti := matchRig(t, 18, "de", "fr")
	ctx := context.Background()
	ti.subs = append(ti.subs, katalog.CatalogSubtitle{ID: "old", Language: "de", Attached: true})
	r.svc.SubtitlePass(ctx)
	k := store.SubtitleKey{ItemID: "item-m", Language: "de"}
	if err := r.svc.st.RecordSubtitleAttached(ctx, k, store.SubtitleAttached{SubtitleID: "old", FileID: 5, Match: "release",
		How: "auto"}); err != nil { // as a row from before: no ids
		t.Fatal(err)
	}
	page := func() TrackedTarget {
		t.Helper()
		p, err := r.svc.TrackedTitleByID(ctx, store.TitleID("movie", 101), Requester{Admin: true}, false)
		if err != nil || len(p.Targets) != 1 {
			t.Fatalf("the page: %+v %v", p, err)
		}
		return p.Targets[0]
	}
	if tg := page(); tg.MatchedAnew != "" || tg.SubtitleSourceUnknown {
		t.Errorf("not matched anew yet: %+v", tg)
	}

	anew(ti)
	r.ask(t, "item-m", "fr")

	if got := r.detached(); len(got) != 0 {
		t.Errorf("taken off: %v", got)
	}
	if it := r.row(t, "item-m", "de"); it.Status != SubStatusHas || it.MatchedAnew != today() || !it.SubtitleSourceUnknown {
		t.Errorf("its row: %+v", it)
	}
	if it := r.row(t, "item-m", "fr"); it.SubtitleSourceUnknown {
		t.Errorf("French has no subtitle: %+v", it)
	}
	if tg := page(); tg.MatchedAnew != today() || !tg.SubtitleSourceUnknown {
		t.Errorf("the title's page: %+v", tg)
	}
}

// An episode is searched by its series' ids and its numbers: the series
// matched anew, or the numbers changed, drops and takes off as for a movie;
// the episode's own ids count for nothing.
func TestAnEpisodeMatchedAnew(t *testing.T) {
	r := newSubtitleRig(t, 18)
	ctx := context.Background()
	r.cat.langs = []string{"de", "fr"}
	episode := func(own, series, imdb string, season, number int) map[string]any {
		return map[string]any{"externalIds": map[string]any{"tmdb": own}, "seriesExternalIds": map[string]any{"tmdb": series, "imdb": imdb},
			"seasonNumber": season, "episodeNumber": number}
	}
	ti := &catalogTitle{attachable: true, ids: episode("7001", "901", "tt0000901", 1, 8)}
	r.cat.titles["item-e"] = ti
	if err := r.svc.st.PutSubtitleTitle(ctx, store.SubtitleTitle{ItemID: "item-e", Kind: "episode", Title: "The Quiet Orchard",
		Season: 1, Episode: 8, ParentTMDBID: 901, ParentIMDbID: "tt0000901"}, r.cat.langs); err != nil {
		t.Fatal(err)
	}
	r.src.results["901"] = []map[string]any{osResult(91, "de", "Orchard.WEB", 10, false, nil)}
	r.src.results["902"] = []map[string]any{osResult(92, "de", "Harbour.WEB", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	ti.ids = episode("7002", "901", "tt0000901", 1, 8) // the episode's own id alone
	r.ask(t, "item-e", "fr")
	if w := r.want(t, "item-e", "de"); w.SubtitleID != "att-1" || r.title(t, "item-e").MatchedAnewAt != nil {
		t.Fatalf("its own ids count for nothing: %+v", w)
	}

	ti.ids = episode("7002", "902", "tt0000902", 1, 8) // the series
	r.ask(t, "item-e", "fr")
	got := r.title(t, "item-e")
	if got.ParentTMDBID != 902 || got.ParentIMDbID != "tt0000902" || got.TMDBID != 0 || got.MatchedAnewAt == nil {
		t.Errorf("the title: %+v", got)
	}
	if w := r.want(t, "item-e", "de"); w.FileID != 92 || !slices.Equal(r.detached(), []string{"att-1"}) {
		t.Errorf("German of the new series: %+v, %v", w, r.detached())
	}

	r.src.results["902"] = []map[string]any{osResult(93, "de", "Harbour.BluRay", 10, false, nil)}
	ti.ids = episode("7002", "902", "tt0000902", 1, 9) // the number alone
	r.ask(t, "item-e", "fr")
	if w := r.want(t, "item-e", "de"); w.FileID != 93 || !slices.Equal(r.detached(), []string{"att-1", "att-2"}) {
		t.Errorf("German of the other episode: %+v, %v", w, r.detached())
	}
	if last := r.src.searches[len(r.src.searches)-1]; !strings.Contains(last, "episode_number=9") || r.title(t, "item-e").Episode != 9 {
		t.Errorf("searched by the new number: %s", last)
	}
	// an event's numbers do not replace the catalog's
	if err := r.svc.st.PutSubtitleTitle(ctx, store.SubtitleTitle{ItemID: "item-e", Kind: "episode", Season: 3, Episode: 4,
		ParentTMDBID: 901}, r.cat.langs); err != nil {
		t.Fatal(err)
	}
	if got := r.title(t, "item-e"); got.Season != 1 || got.Episode != 9 || got.ParentTMDBID != 902 {
		t.Errorf("put back by an event: %+v", got)
	}
}

// An id that was empty and is filled is no change. An answer without ids — a
// catalog from before them, a title it has not matched — changes nothing, nor
// does a catalog that does not answer. The catalog is asked once a reading,
// matched anew or not.
func TestWhatIsNoMatchingAnew(t *testing.T) {
	r, ti := matchRig(t, 1, "de", "fr", "zh")
	ctx := context.Background()
	ti.ids = filmIDs("101", "")
	r.src.results[""] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil),
		osResult(12, "zh-cn", "A.Film.WEB", 10, false, nil)}
	r.movie(t, "item-m", 101, "", "A Film") // acquire knew no IMDb id either
	r.svc.SubtitlePass(ctx)
	kept := func(when string) {
		t.Helper()
		if w := r.want(t, "item-m", "de"); w.State != store.SubtitleHas || w.SubtitleID != "att-1" {
			t.Errorf("%s: German: %+v", when, w)
		}
		if w := r.want(t, "item-m", "zh"); w.State != store.SubtitleFound {
			t.Errorf("%s: Chinese: %+v", when, w)
		}
		if ti := r.title(t, "item-m"); len(r.detached()) != 0 || ti.MatchedAnewAt != nil || ti.TMDBID != 101 {
			t.Errorf("%s: %v, %+v", when, r.detached(), ti)
		}
	}
	kept("set up")
	for when, ids := range map[string]map[string]any{
		"filled":      filmIDs("101", "tt0000101"),
		"no ids":      nil,
		"not matched": filmIDs("", ""),
	} {
		ti.ids = ids
		reads := r.cat.reads["item-m"]
		r.ask(t, "item-m", "fr")
		kept(when)
		if n := r.cat.reads["item-m"] - reads; n != 1 {
			t.Errorf("%s: %d readings for one search", when, n)
		}
	}
	if got := r.title(t, "item-m"); got.IMDbID != "tt0000101" {
		t.Errorf("the id filled in: %+v", got)
	}
	r.cat.down = true
	r.ask(t, "item-m", "fr")
	r.cat.down = false
	kept("the catalog away")
	if n := r.number(t, `SELECT count(*) FROM subtitle_titles WHERE takeoff_at IS NOT NULL`); n != 0 {
		t.Errorf("a removal to wait for, with none to make")
	}

	anew(ti)
	reads := r.cat.reads["item-m"]
	r.ask(t, "item-m", "fr")
	if n := r.cat.reads["item-m"] - reads; n != 1 {
		t.Errorf("matched anew: %d readings for one search", n)
	}
}

// An id the catalog said and says no more is kept aside: nothing is dropped
// and it is not searched by, and another one in its place is a change.
func TestAnIdThatIsGone(t *testing.T) {
	r, ti := matchRig(t, 0, "de", "fr")
	ctx := context.Background()
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil)}
	r.src.results[""] = r.src.results["101"]
	r.svc.SubtitlePass(ctx)

	ti.ids = filmIDs("101", "")
	r.ask(t, "item-m", "fr")
	if w := r.want(t, "item-m", "de"); w.State != store.SubtitleFound || r.title(t, "item-m").MatchedAnewAt != nil {
		t.Errorf("an id gone drops nothing: %+v", w)
	}
	if last := r.src.searches[len(r.src.searches)-1]; strings.Contains(last, "imdb_id") || !strings.Contains(last, "tmdb_id=101") {
		t.Errorf("searched by what the catalog says: %s", last)
	}
	// German searched again while the IMDb id is away: found by the TMDB id alone
	if err := r.svc.st.RecordSubtitleSearch(ctx, store.SubtitleKey{ItemID: "item-m", Language: "de"}, store.SubtitleSearchOutcome{
		State: store.SubtitleFound, Found: map[string]any{"fileId": 11}, IDs: &store.SubtitleIDs{TMDB: 101}}); err != nil {
		t.Fatal(err)
	}
	ti.ids = filmIDs("", "tt0000999") // another IMDb id than the one kept aside
	r.src.results["999"] = nil
	r.ask(t, "item-m", "fr")
	if w := r.want(t, "item-m", "de"); w.State == store.SubtitleFound || r.title(t, "item-m").MatchedAnewAt == nil {
		t.Errorf("another one is a change: %+v", w)
	}
}

// The catalog going away in the middle of taking off: what was not removed
// stays had, the log names the title by its item alone, and it is tried again
// after its wait — whatever else is due of the title.
func TestTakingOffTriedAgain(t *testing.T) {
	r, ti := matchRig(t, 18, "de", "zh")
	ctx := context.Background()
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil),
		osResult(12, "zh-cn", "A.Film.WEB", 10, false, nil)}
	r.src.results["202"] = nil
	r.svc.SubtitlePass(ctx)
	zh := r.want(t, "item-m", "zh")
	r.cat.keeps = map[string]bool{zh.SubtitleID: true}
	anew(ti)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	// a language more: a reading is due
	r.cat.langs, r.svc.subs.langs = append(r.cat.langs, "fr"), nil
	r.svc.SubtitlePass(ctx)

	if got := r.detached(); len(got) != 1 {
		t.Fatalf("one taken off: %v", got)
	}
	if w := r.want(t, "item-m", "zh"); w.State != store.SubtitleHas || w.SubtitleID != zh.SubtitleID {
		t.Errorf("not removed: %+v", w)
	}
	// not before the wait is over: no reading of its own, and a person's
	// reading tries no removal
	reads := r.cat.reads["item-m"]
	r.svc.SubtitlePass(ctx)
	if r.cat.reads["item-m"] != reads {
		t.Errorf("read before the wait was over: %d", r.cat.reads["item-m"]-reads)
	}
	r.cat.keeps = nil
	if _, err := r.svc.SearchSubtitleTitle(ctx, store.SubtitleKey{ItemID: "item-m", Language: "zh"}); err != nil {
		t.Fatal(err)
	}
	if got := r.detached(); len(got) != 1 {
		t.Errorf("tried before the wait was over: %v", got)
	}
	r.sql(t, `UPDATE subtitle_titles SET takeoff_at = now()`)
	searches := len(r.src.searches)
	r.svc.SubtitlePass(ctx)
	// searched as a language never searched: its wait starts over
	if w := r.want(t, "item-m", "zh"); w.State != store.SubtitleNotFound || w.SubtitleID != "" || len(w.Blocked) != 0 ||
		w.Searches != 1 {
		t.Errorf("removed, and searched at once: %+v", w)
	}
	if len(r.detached()) != 2 || len(r.src.searches) != searches+1 {
		t.Errorf("%v, %d searches", r.detached(), len(r.src.searches)-searches)
	}
	reads = r.cat.reads["item-m"]
	r.svc.SubtitlePass(ctx)
	if r.cat.reads["item-m"] != reads || r.number(t, `SELECT count(*) FROM subtitle_titles WHERE takeoff_at IS NOT NULL OR takeoff_tries <> 0`) != 0 {
		t.Errorf("read again with nothing left to take off")
	}
	out := logged.String()
	if !strings.Contains(out, "item-m zh: the subtitle found by the title's old ids is not taken off yet") || strings.Contains(out, "A Film") {
		t.Errorf("the log:\n%s", out)
	}
}

// Two instances reading the same title: an answer the catalog made before the
// other took a subtitle off does not bring it back, and it is removed once.
func TestTwoInstancesReadTheSameTitle(t *testing.T) {
	r, ti := matchRig(t, 18, "de")
	ctx := context.Background()
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	anew(ti)
	other := New(r.svc.cfg, r.svc.st, nil, r.svc.kc, nil, nil, nil)
	read := func(s *Service) {
		if _, _, err := s.readSubtitleCatalog(ctx, r.title(t, "item-m"), r.cat.langs); err != nil {
			t.Error(err)
		}
	}
	r.cat.held = func() { read(r.svc) } // the other one's answer waits while the first reads and takes off
	read(other)
	if w := r.want(t, "item-m", "de"); w.State != store.SubtitleWanted || w.SubtitleID != "" || !slices.Equal(r.detached(), []string{"att-1"}) {
		t.Errorf("after both: %+v, %v", w, r.detached())
	}

	// and both at once, matched anew again
	r.src.results["202"] = r.src.results["101"]
	r.svc.SubtitlePass(ctx)
	ti.ids = filmIDs("303", "tt0000303")
	var wg sync.WaitGroup
	for _, s := range []*Service{r.svc, other} {
		wg.Add(1)
		go func() { defer wg.Done(); read(s) }()
	}
	wg.Wait()
	if w := r.want(t, "item-m", "de"); w.State != store.SubtitleWanted || w.SubtitleID != "" || r.title(t, "item-m").TMDBID != 303 {
		t.Errorf("at once: %+v", w)
	}
}

// With downloading on its own off, a title matched anew loses what was found
// for the old film all the same, and what acquire attached by itself before;
// nothing is downloaded.
func TestMatchedAnewWithDownloadingOff(t *testing.T) {
	r, ti := matchRig(t, 1, "de", "zh")
	ctx := context.Background()
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil),
		osResult(12, "zh-cn", "A.Film.WEB", 10, false, nil)}
	r.src.results["202"] = []map[string]any{osResult(82, "zh-cn", "Another.Film.WEB", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	if _, err := r.svc.PutSubtitleSettings(ctx, SubtitleSettings{Auto: false}, 0, "admin"); err != nil {
		t.Fatal(err)
	}
	r.svc.cfg.SubtitleDailyBudget = 18
	anew(ti)
	r.cat.langs, r.svc.subs.langs = append(r.cat.langs, "fr"), nil // a language more: a reading is due
	r.svc.SubtitlePass(ctx)

	if !slices.Equal(r.detached(), []string{"att-1"}) || !slices.Equal(r.src.downloads, []int64{11}) {
		t.Errorf("taken off %v, downloaded %v", r.detached(), r.src.downloads)
	}
	w := r.want(t, "item-m", "zh")
	if w.State != store.SubtitleFound || !strings.Contains(string(w.Found), "82") {
		t.Errorf("Chinese, found for the new film and waiting: %+v", w)
	}
	if w := r.want(t, "item-m", "de"); w.State != store.SubtitleNotFound {
		t.Errorf("German: %+v", w)
	}
}

// A version found before the title was matched anew is not fetched by a pick:
// the pick reads the title first, and nothing is downloaded.
func TestAPickOfATitleMatchedAnew(t *testing.T) {
	r, ti := matchRig(t, 18, "de")
	ctx := context.Background()
	k := store.SubtitleKey{ItemID: "item-m", Language: "de"}
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 100, false, nil),
		osResult(12, "de", "A.Film.BluRay", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	found, err := r.svc.SearchSubtitleTitle(ctx, k)
	if err != nil || len(found.Candidates) != 2 {
		t.Fatalf("%+v %v", found, err)
	}
	anew(ti)
	err = r.svc.PickSubtitle(ctx, k, found.Candidates[1], nil)
	if !errors.Is(err, ErrMatchedAnew) {
		t.Errorf("the pick: %v", err)
	}
	if !slices.Equal(r.src.downloads, []int64{11}) || !slices.Equal(r.detached(), []string{"att-1"}) {
		t.Errorf("downloaded %v, taken off %v", r.src.downloads, r.detached())
	}
}

// The list a person picks from says what it was searched by, and the pick
// sends it back: a list of the film the title was matched to before is refused,
// at the second press too and when the worker read the title while the list
// was open. A list searched anew is picked from.
func TestAPickSaysWhichSubtitleListItIsFrom(t *testing.T) {
	for _, name := range []string{"second press", "read meanwhile"} {
		t.Run(name, func(t *testing.T) {
			r, ti := matchRig(t, 18, "de")
			ctx := context.Background()
			k := store.SubtitleKey{ItemID: "item-m", Language: "de"}
			r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 100, false, nil),
				osResult(12, "de", "A.Film.BluRay", 10, false, nil)}
			r.src.results["202"] = []map[string]any{osResult(81, "de", "Another.Film.WEB", 100, false, nil),
				osResult(82, "de", "Another.Film.BluRay", 10, false, nil)}
			r.svc.SubtitlePass(ctx)
			found, err := r.svc.SearchSubtitleTitle(ctx, k)
			if err != nil || len(found.Candidates) != 2 || found.IDs != (store.SubtitleIDs{IMDb: "tt0000101", TMDB: 101}) {
				t.Fatalf("%+v %v", found, err)
			}
			anew(ti)
			if name == "second press" {
				if err := r.svc.PickSubtitle(ctx, k, found.Candidates[1], &found.IDs); !errors.Is(err, ErrMatchedAnew) {
					t.Errorf("the first press: %v", err)
				}
			} else if _, _, err := r.svc.readSubtitleCatalog(ctx, r.title(t, "item-m"), r.cat.langs); err != nil {
				t.Fatal(err)
			}
			if err := r.svc.PickSubtitle(ctx, k, found.Candidates[1], &found.IDs); !errors.Is(err, ErrMatchedAnew) {
				t.Errorf("the pick: %v", err)
			}
			if slices.Contains(r.src.downloads, 12) {
				t.Errorf("downloaded: %v", r.src.downloads)
			}
			again, err := r.svc.SearchSubtitleTitle(ctx, k)
			if err != nil || len(again.Candidates) != 2 || again.IDs.TMDB != 202 {
				t.Fatalf("searched anew: %+v %v", again, err)
			}
			if err := r.svc.PickSubtitle(ctx, k, again.Candidates[1], &again.IDs); err != nil {
				t.Fatal(err)
			}
			if w := r.want(t, "item-m", "de"); w.FileID != 82 || w.AttachedHow != "manual" {
				t.Errorf("the pick of the new film: %+v", w)
			}
		})
	}
}

// A person's search reads the title first: matched anew since the last pass,
// it is searched by the new ids, and what was taken off is offered again.
func TestThePickersSubtitleSearchReadsTheTitleFirst(t *testing.T) {
	r, ti := matchRig(t, 18, "de")
	ctx := context.Background()
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	anew(ti)
	r.src.results["202"] = r.src.results["101"]
	got, err := r.svc.SearchSubtitleTitle(ctx, store.SubtitleKey{ItemID: "item-m", Language: "de"})
	if err != nil || len(got.Candidates) != 1 || got.IDs.TMDB != 202 {
		t.Fatalf("%+v %v", got, err)
	}
	if last := r.src.searches[len(r.src.searches)-1]; !strings.Contains(last, "tmdb_id=202") || !slices.Equal(r.detached(), []string{"att-1"}) {
		t.Errorf("searched %s, taken off %v", last, r.detached())
	}
}

// Where both say a TMDB id it alone decides: another IMDb id beside it is the
// same film's, recorded and searched by from then on, and nothing is dropped or
// taken off — not for what an acquire had asked for by its own IMDb id either.
// An IMDb id written with capitals is the same id.
func TestAnotherIMDbIdOfTheSameSubtitledFilm(t *testing.T) {
	r, ti := matchRig(t, 1, "de", "zh")
	ctx := context.Background()
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil),
		osResult(12, "zh-cn", "A.Film.WEB", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	// the last answer has no TMDB id: the title had one, so it is the same film
	// still, and the ids kept with each match are compared with both
	for _, ids := range [][2]string{{"101", "TT0000101"}, {"101", "tt0000102"}, {"", "tt0000102"}} {
		ti.ids = filmIDs(ids[0], ids[1])
		if _, _, err := r.svc.readSubtitleCatalog(ctx, r.title(t, "item-m"), r.cat.langs); err != nil {
			t.Fatal(err)
		}
		if de, zh := r.want(t, "item-m", "de"), r.want(t, "item-m", "zh"); de.State != store.SubtitleHas || zh.State != store.SubtitleFound ||
			len(r.detached()) != 0 || r.title(t, "item-m").MatchedAnewAt != nil {
			t.Errorf("%v: %+v %+v %v", ids, de, zh, r.detached())
		}
	}
	if got := r.title(t, "item-m").IMDbID; got != "tt0000102" {
		t.Errorf("recorded: %s", got)
	}
}

// Matched to another film and back again, the title has its own subtitle
// again, and the list offers it.
func TestMatchedBackToItsFirstFilmsSubtitle(t *testing.T) {
	r, ti := matchRig(t, 18, "de")
	ctx := context.Background()
	k := store.SubtitleKey{ItemID: "item-m", Language: "de"}
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	anew(ti)
	r.ask(t, "item-m", "de")
	ti.ids = filmIDs("101", "tt0000101")
	r.svc.SubtitlePass(ctx) // nothing due of it: the next reading sees it
	r.ask(t, "item-m", "de")
	if w := r.want(t, "item-m", "de"); w.State != store.SubtitleHas || w.FileID != 11 {
		t.Errorf("back again: %+v", w)
	}
	if res, err := r.svc.SearchSubtitleTitle(ctx, k); err != nil || len(res.Candidates) != 1 {
		t.Errorf("the list: %+v %v", res, err)
	}
}

// An episode another's file covers is answered with that one's ids and
// numbers: its row takes none of them, and nothing of the file is taken off by
// its old ids.
func TestASubtitleOfACoveredEpisodeStays(t *testing.T) {
	r := newSubtitleRig(t, 18)
	ctx := context.Background()
	r.cat.langs = []string{"de"}
	ti := &catalogTitle{attachable: true}
	r.cat.titles["ep-2"] = ti
	if err := r.svc.st.PutSubtitleTitle(ctx, store.SubtitleTitle{ItemID: "ep-2", Kind: "episode", Title: "The Quiet Orchard",
		Season: 1, Episode: 2, ParentTMDBID: 901}, r.cat.langs); err != nil {
		t.Fatal(err)
	}
	r.src.results["901"] = []map[string]any{osResult(91, "de", "Orchard.S01E01E02.WEB", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	// covered by episode 1's file now
	ti.ids = map[string]any{"itemId": "ep-1", "seriesExternalIds": map[string]any{"tmdb": "901"}, "seasonNumber": 1, "episodeNumber": 1}
	if _, _, err := r.svc.readSubtitleCatalog(ctx, r.title(t, "ep-2"), r.cat.langs); err != nil {
		t.Fatal(err)
	}
	if got := r.title(t, "ep-2"); got.Episode != 2 || got.MatchedAnewAt != nil || len(r.detached()) != 0 {
		t.Errorf("episode %d, taken off %v", got.Episode, r.detached())
	}
}

// An answer with a TVDB id alone changes nothing: acquire keeps the IMDb and
// TMDB ids it has and searches by them.
func TestASubtitleSearchAfterAnotherServicesIdAlone(t *testing.T) {
	r, ti := matchRig(t, 18, "de")
	r.svc.SubtitlePass(context.Background()) // nothing found
	searches := len(r.src.searches)
	ti.ids = map[string]any{"externalIds": map[string]any{"tvdb": "5"}}
	r.ask(t, "item-m", "de")
	if w := r.want(t, "item-m", "de"); r.title(t, "item-m").MatchedAnewAt != nil {
		t.Errorf("matched anew: %+v", w)
	}
	if len(r.src.searches) == searches {
		t.Fatal("not searched again")
	}
	if last := r.src.searches[len(r.src.searches)-1]; !strings.Contains(last, "tmdb_id=101") || !strings.Contains(last, "imdb_id=101") {
		t.Errorf("searched by other than the ids kept: %s", last)
	}
}

// An answer read before a subtitle was attached says nothing of it: what was
// recorded meanwhile stays. A reading begun after the attach does say.
func TestAnOlderSubtitleReadingLeavesANewAttach(t *testing.T) {
	r, _ := matchRig(t, 18, "de")
	ctx := context.Background()
	k := store.SubtitleKey{ItemID: "item-m", Language: "de"}
	r.svc.SubtitlePass(ctx) // nothing found
	r.cat.held = func() {
		if err := r.svc.st.RecordSubtitleAttached(ctx, k, store.SubtitleAttached{SubtitleID: "new", FileID: 11, Match: "release",
			How: "auto"}); err != nil {
			t.Error(err)
		}
	}
	read := func() {
		t.Helper()
		if _, _, err := r.svc.readSubtitleCatalog(ctx, r.title(t, "item-m"), r.cat.langs); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if w := r.want(t, "item-m", "de"); w.State != store.SubtitleHas || w.SubtitleID != "new" {
		t.Errorf("erased by the older answer: %+v", w)
	}
	read() // the catalog lists none
	if w := r.want(t, "item-m", "de"); w.State != store.SubtitleWanted || w.SubtitleID != "" {
		t.Errorf("a later reading: %+v", w)
	}
}

// Weekly readings the catalog keeps failing wait as removals do, and stand
// behind those not tried yet: they keep no other title from being read.
func TestAFailingWeeklySubtitleReadingWaits(t *testing.T) {
	r := newSubtitleRig(t, 18)
	ctx := context.Background()
	r.cat.langs = []string{"de"}
	r.cat.broken = map[string]bool{}
	put := func(item, read string) {
		t.Helper()
		r.cat.titles[item] = &catalogTitle{attachable: true, ids: filmIDs("303", "")}
		if err := r.svc.st.PutSubtitleTitle(ctx, store.SubtitleTitle{ItemID: item, Kind: "movie", TMDBID: 303,
			Priority: store.SubtitleLibrary}, r.cat.langs); err != nil {
			t.Fatal(err)
		}
		r.sql(t, `UPDATE subtitle_titles SET attachable = true, read_at = now() - interval '`+read+`' WHERE item_id = '`+item+`'`)
		r.sql(t, `UPDATE subtitle_wants SET state = 'has', has_kind = 'own' WHERE item_id = '`+item+`'`)
	}
	for i := range subtitleBatch {
		item := fmt.Sprintf("a-%02d", i)
		put(item, "9 days")
		r.cat.broken[item] = true
	}
	put("z", "8 days")
	r.sql(t, `UPDATE subtitle_titles SET takeoff_at = now() WHERE item_id = 'a-00'`)
	r.svc.SubtitlePass(ctx)
	r.svc.SubtitlePass(ctx)
	if r.cat.reads["z"] != 1 {
		t.Fatalf("the title behind the failing ones: %d readings", r.cat.reads["z"])
	}
	if n := r.number(t, `SELECT count(*) FROM subtitle_titles WHERE item_id = 'a-00' AND takeoff_at > now()`); n != 1 {
		t.Errorf("the removal of a title that cannot be read does not wait")
	}

	wait := func() time.Duration {
		t.Helper()
		return time.Duration(r.number(t, `SELECT round(EXTRACT(EPOCH FROM reread_at - now()) / 60) FROM subtitle_titles WHERE item_id = 'a-01'`)) *
			time.Minute
	}
	for i, want := range []time.Duration{15 * time.Minute, time.Hour, 6 * time.Hour, 24 * time.Hour, 24 * time.Hour} {
		if i > 0 {
			r.sql(t, `UPDATE subtitle_titles SET reread_at = now() WHERE item_id = 'a-01'`)
			r.svc.SubtitlePass(ctx)
		}
		if got := wait(); got < want-time.Minute || got > want {
			t.Errorf("after failure %d: %v, want %v", i+1, got, want)
		}
	}

	// due again, the failing ones come behind a title not tried yet, however
	// long ago they were read
	put("zz", "8 days")
	r.sql(t, `UPDATE subtitle_titles SET reread_at = now() - interval '1 minute' WHERE reread_at IS NOT NULL`)
	r.sql(t, `UPDATE subtitle_titles SET takeoff_at = NULL`)
	due, err := r.svc.st.DueSubtitleSearches(ctx, 1, r.cat.langs)
	if err != nil || len(due) != 1 || due[0].ItemID != "zz" {
		t.Errorf("first: %+v %v", due, err)
	}

	// a reading that succeeds ends the waits
	r.cat.broken["a-01"] = false
	r.sql(t, `UPDATE subtitle_titles SET reread_at = now() WHERE item_id = 'a-01'`)
	if _, _, err := r.svc.readSubtitleCatalog(ctx, r.title(t, "a-01"), r.cat.langs); err != nil {
		t.Fatal(err)
	}
	ended := func(which string) {
		t.Helper()
		if n := r.number(t, `SELECT count(*) FROM subtitle_titles WHERE item_id = 'a-01' AND reread_at IS NULL AND reread_tries = 0`); n != 1 {
			t.Errorf("still waits after %s reading that succeeded", which)
		}
	}
	ended("the first")
	// one that asks for no fingerprint any more, too
	r.sql(t, `UPDATE subtitle_titles SET reread_at = now(), reread_tries = 2 WHERE item_id = 'a-01'`)
	if _, _, err := r.svc.readSubtitleCatalog(ctx, r.title(t, "a-01"), r.cat.langs); err != nil {
		t.Fatal(err)
	}
	ended("a later")
}

// A removal that waits is not forgotten when the answer stops saying the IMDb
// id the title was matched to: the one kept is compared with.
func TestASubtitleStaysDueWhenTheNewIMDbIdIsGone(t *testing.T) {
	r, ti := matchRig(t, 18, "de")
	ctx := context.Background()
	r.svc.SubtitlePass(ctx) // nothing found
	// one acquire attached when the title had an IMDb id alone
	if err := r.svc.st.RecordSubtitleAttached(ctx, store.SubtitleKey{ItemID: "item-m", Language: "de"}, store.SubtitleAttached{
		SubtitleID: "s", FileID: 5, Match: "release", How: "auto", IDs: &store.SubtitleIDs{IMDb: "tt0000101"}}); err != nil {
		t.Fatal(err)
	}
	ti.subs = append(ti.subs, katalog.CatalogSubtitle{ID: "s", Language: "de", Attached: true})
	r.cat.foreign = map[string]bool{"s": true}
	read := func() {
		t.Helper()
		if _, _, err := r.svc.readSubtitleCatalog(ctx, r.title(t, "item-m"), r.cat.langs); err != nil {
			t.Fatal(err)
		}
	}
	anew(ti)
	read() // to be removed, and the removal fails
	ti.ids = filmIDs("202", "")
	r.cat.foreign = nil
	r.sql(t, `UPDATE subtitle_titles SET takeoff_at = now()`)
	read()
	if got := r.detached(); !slices.Equal(got, []string{"s"}) {
		t.Errorf("taken off: %v", got)
	}
}

// An acquire from before the ids writes a match and leaves them as they were:
// they are not that match's, so its origin is unknown and nothing is taken off
// by them. One it found by other ids is kept or dropped by the title's row, and
// one found by the present ids is kept, whatever the row said meanwhile.
func TestTheIdsOfAnotherSubtitleCountForNothing(t *testing.T) {
	r, ti := matchRig(t, 1, "de", "zh")
	ctx := context.Background()
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil),
		osResult(12, "zh-cn", "A.Film.WEB", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	// its removal and another attach, as it writes them
	ti.subs = append(ti.subs[:1], katalog.CatalogSubtitle{ID: "other", Language: "de", Attached: true})
	r.sql(t, `UPDATE subtitle_wants SET subtitle_id = 'other', file_id = 81 WHERE language = 'de'`)
	anew(ti)
	read := func() {
		t.Helper()
		if _, _, err := r.svc.readSubtitleCatalog(ctx, r.title(t, "item-m"), r.cat.langs); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if w := r.want(t, "item-m", "de"); len(r.detached()) != 0 || w.SubtitleID != "other" {
		t.Errorf("another's: %+v, taken off %v", w, r.detached())
	}
	if it := r.row(t, "item-m", "de"); !it.SubtitleSourceUnknown {
		t.Errorf("its row: %+v", it)
	}
	p, err := r.svc.TrackedTitleByID(ctx, store.TitleID("movie", 101), Requester{Admin: true}, false)
	if err != nil || len(p.Targets) != 1 || !p.Targets[0].SubtitleSourceUnknown {
		t.Errorf("its page: %+v %v", p.Targets, err)
	}

	// found by the new film's ids; its packaged event puts the old ones back
	r.src.results["202"] = []map[string]any{osResult(82, "zh-cn", "Another.Film.WEB", 10, false, nil)}
	r.ask(t, "item-m", "zh")
	r.sql(t, `UPDATE subtitle_titles SET tmdb_id = 101, imdb_id = 'tt0000101'`)
	read()
	if w := r.want(t, "item-m", "zh"); w.State != store.SubtitleFound || !strings.Contains(string(w.Found), "82") {
		t.Errorf("found by the present ids: %+v", w)
	}
	// another match of it, its ids not: the row's change decides
	r.sql(t, `UPDATE subtitle_wants SET found = jsonb_set(found, '{fileId}', '99') WHERE language = 'zh'`)
	ti.ids = filmIDs("303", "tt0000303")
	r.sql(t, `UPDATE subtitle_titles SET tmdb_id = 303, imdb_id = 'tt0000303'`)
	read()
	if w := r.want(t, "item-m", "zh"); w.State != store.SubtitleFound {
		t.Errorf("the row says the present film: %+v", w)
	}
	ti.ids = filmIDs("404", "tt0000404")
	read()
	if w := r.want(t, "item-m", "zh"); w.State != store.SubtitleWanted {
		t.Errorf("the row changed: %+v", w)
	}
}

// A removal of another subtitle than the want holds leaves the want as it is.
func TestForgettingATakenOffSubtitleLeavesAnother(t *testing.T) {
	r, _ := matchRig(t, 18, "de")
	ctx := context.Background()
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	k := store.SubtitleKey{ItemID: "item-m", Language: "de"}
	if err := r.svc.st.ForgetTakenOffSubtitle(ctx, k, "att-0"); err != nil {
		t.Fatal(err)
	}
	if w := r.want(t, "item-m", "de"); w.State != store.SubtitleHas || w.SubtitleID != "att-1" {
		t.Errorf("%+v", w)
	}
	// taken off, and attached again under the id it had: it is had
	if err := r.svc.st.ForgetTakenOffSubtitle(ctx, k, "att-1"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.st.RecordSubtitleAttached(ctx, k, store.SubtitleAttached{SubtitleID: "att-1", FileID: 11, Match: "release", How: "auto"}); err != nil {
		t.Fatal(err)
	}
	if w := r.want(t, "item-m", "de"); w.TakenOff != "" {
		t.Errorf("listed as taken off: %+v", w)
	}
}

// cutAfterRemoval ends the reading's context as soon as the catalog has
// removed a subtitle, as when a person closes the dialog then.
type cutAfterRemoval struct{ cancel context.CancelFunc }

func (c cutAfterRemoval) RoundTrip(q *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(q)
	if q.Method == http.MethodDelete {
		c.cancel()
	}
	return res, err
}

// A reading cut off between the match and the note of the removal leaves the
// title unread: the next pass goes on with it.
func TestATakenOffSubtitleIsNotedAfterACutOff(t *testing.T) {
	r, ti := matchRig(t, 18, "de")
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil)}
	r.svc.SubtitlePass(context.Background())
	anew(ti)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := r.svc.kc.HTTP
	r.svc.kc.HTTP = &http.Client{Transport: cutAfterRemoval{cancel}}
	if _, err := r.svc.SearchSubtitleTitle(ctx, store.SubtitleKey{ItemID: "item-m", Language: "de"}); err == nil {
		t.Fatal("not cut off")
	}
	r.svc.kc.HTTP = client
	if got := r.title(t, "item-m"); got.ReadAt != nil {
		t.Errorf("read: %v", got.ReadAt)
	}
	r.svc.SubtitlePass(context.Background())
	if w := r.want(t, "item-m", "de"); w.State == store.SubtitleHas || w.SubtitleID != "" {
		t.Errorf("not noted: %+v", w)
	}
}

// stuck puts n titles whose removal never succeeds, each with a German
// subtitle acquire attached by another film's ids.
func (r *subtitleRig) stuck(t *testing.T, n int) {
	t.Helper()
	ctx := context.Background()
	r.cat.foreign = map[string]bool{}
	for i := range n {
		item, sub := fmt.Sprintf("a-%02d", i), fmt.Sprintf("s-%02d", i)
		r.cat.titles[item] = &catalogTitle{attachable: true, ids: filmIDs("202", ""),
			subs: []katalog.CatalogSubtitle{{ID: sub, Language: "de", Attached: true}}}
		r.cat.foreign[sub] = true
		if err := r.svc.st.PutSubtitleTitle(ctx, store.SubtitleTitle{ItemID: item, Kind: "movie", TMDBID: 202,
			Priority: store.SubtitleLibrary}, r.cat.langs); err != nil {
			t.Fatal(err)
		}
		if err := r.svc.st.RecordSubtitleAttached(ctx, store.SubtitleKey{ItemID: item, Language: "de"}, store.SubtitleAttached{
			SubtitleID: sub, FileID: 5, Match: "release", How: "auto", IDs: &store.SubtitleIDs{TMDB: 101}}); err != nil {
			t.Fatal(err)
		}
	}
}

// Removals that keep failing are tried again after a wait that grows, to a
// day, and keep no other title from being read; another matching starts the
// waits over.
func TestFailingSubtitleRemovalsWait(t *testing.T) {
	r := newSubtitleRig(t, 18)
	ctx := context.Background()
	r.cat.langs = []string{"de"}
	r.stuck(t, subtitleBatch)
	r.cat.titles["z"] = &catalogTitle{attachable: true, ids: filmIDs("303", "")}
	r.svc.SubtitlePass(ctx) // a batch of the stuck ones alone, never read either
	if err := r.svc.st.PutSubtitleTitle(ctx, store.SubtitleTitle{ItemID: "z", Kind: "movie", TMDBID: 303,
		Priority: store.SubtitleLibrary}, r.cat.langs); err != nil {
		t.Fatal(err)
	}
	r.sql(t, `UPDATE subtitle_titles SET takeoff_at = now() WHERE item_id <> 'z'`)
	r.svc.SubtitlePass(ctx)
	if r.cat.reads["z"] != 1 {
		t.Errorf("the title never read waited: %d", r.cat.reads["z"])
	}

	wait := func() time.Duration {
		t.Helper()
		return time.Duration(r.number(t, `SELECT round(EXTRACT(EPOCH FROM takeoff_at - now()) / 60) FROM subtitle_titles WHERE item_id = 'a-00'`)) *
			time.Minute
	}
	r.sql(t, `UPDATE subtitle_titles SET takeoff_tries = 0, takeoff_at = now() WHERE item_id = 'a-00'`)
	for i, want := range []time.Duration{15 * time.Minute, time.Hour, 6 * time.Hour, 24 * time.Hour, 24 * time.Hour} {
		r.sql(t, `UPDATE subtitle_titles SET takeoff_at = now() WHERE item_id = 'a-00'`)
		if _, _, err := r.svc.readSubtitleCatalog(ctx, r.title(t, "a-00"), r.cat.langs); err != nil {
			t.Fatal(err)
		}
		if got := wait(); got < want-time.Minute || got > want {
			t.Errorf("after failure %d: %v, want %v", i+1, got, want)
		}
	}
	r.cat.titles["a-00"].ids = filmIDs("404", "")
	if _, _, err := r.svc.readSubtitleCatalog(ctx, r.title(t, "a-00"), r.cat.langs); err != nil {
		t.Fatal(err)
	}
	if got := wait(); got > 15*time.Minute {
		t.Errorf("matched anew again: %v", got)
	}
}

// Behind the titles with something to search come, in what the batch has left,
// the removals due again, and last the titles that take a subtitle and were not
// read for more than a week, the longest first.
func TestTheOrderOfSubtitleReadings(t *testing.T) {
	r := newSubtitleRig(t, 18)
	ctx := context.Background()
	r.cat.langs = []string{"de"}
	for _, item := range []string{"new", "removal", "a-week", "b-month", "six-days", "no-package"} {
		if err := r.svc.st.PutSubtitleTitle(ctx, store.SubtitleTitle{ItemID: item, Kind: "movie", Priority: store.SubtitleLibrary},
			r.cat.langs); err != nil {
			t.Fatal(err)
		}
	}
	r.sql(t, `UPDATE subtitle_wants SET state = 'has' WHERE item_id <> 'new'`)
	r.sql(t, `UPDATE subtitle_titles SET attachable = true, read_at = now() - CASE item_id WHEN 'a-week' THEN interval '8 days'
		WHEN 'b-month' THEN interval '30 days' WHEN 'six-days' THEN interval '6 days' ELSE interval '1 hour' END WHERE item_id <> 'new'`)
	r.sql(t, `UPDATE subtitle_titles SET attachable = false, read_at = now() - interval '30 days' WHERE item_id = 'no-package'`)
	r.sql(t, `UPDATE subtitle_titles SET takeoff_at = now() WHERE item_id = 'removal'`)
	for limit, want := range map[int][]string{
		1: {"new"}, 2: {"new", "removal"}, 9: {"new", "removal", "b-month", "a-week"},
	} {
		due, err := r.svc.st.DueSubtitleSearches(ctx, limit, r.cat.langs)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, d := range due {
			got = append(got, d.ItemID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%d: %v, want %v", limit, got, want)
		}
	}
}

// A title with nothing left to search is read again after a week, and loses
// the subtitle of the film it was matched to before.
func TestASubtitleIsSeenWrongWithinAWeek(t *testing.T) {
	r, ti := matchRig(t, 18, "de")
	ctx := context.Background()
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	anew(ti)
	r.sql(t, `UPDATE subtitle_titles SET read_at = now() - interval '6 days'`)
	r.svc.SubtitlePass(ctx)
	if len(r.detached()) != 0 {
		t.Errorf("before the week: %v", r.detached())
	}
	r.sql(t, `UPDATE subtitle_titles SET read_at = now() - interval '8 days'`)
	r.svc.SubtitlePass(ctx)
	if !slices.Equal(r.detached(), []string{"att-1"}) {
		t.Errorf("after the week: %v", r.detached())
	}
}

// sql runs a statement on the rig's database.
func (r *subtitleRig) sql(t *testing.T, q string) {
	t.Helper()
	r.pool(t, func(ctx context.Context, p *pgxpool.Pool) error {
		_, err := p.Exec(ctx, q)
		return err
	})
}

// number reads one number from the rig's database.
func (r *subtitleRig) number(t *testing.T, q string) (n float64) {
	t.Helper()
	r.pool(t, func(ctx context.Context, p *pgxpool.Pool) error { return p.QueryRow(ctx, q).Scan(&n) })
	return n
}

func (r *subtitleRig) pool(t *testing.T, do func(context.Context, *pgxpool.Pool) error) {
	t.Helper()
	dsn := os.Getenv("TEST_DSN")
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	ctx := context.Background()
	p, err := pgxpool.New(ctx, dsn+sep+"search_path=acquire_app_test")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := do(ctx, p); err != nil {
		t.Fatal(err)
	}
}

// A title's ids are the catalog's once it said them: a packaged event of a
// target that still names the old film does not put them back. A catalog from
// before the ids leaves them to the events; what was attached by others than
// it says afterwards is taken off all the same.
func TestTheIdsAreTheCatalogs(t *testing.T) {
	r, ti := matchRig(t, 18, "de", "zh")
	ctx := context.Background()
	ti.ids = nil // a catalog from before them
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	// packaged again, of a title matched anew, as an event says it
	if err := r.svc.st.PutSubtitleTitle(ctx, store.SubtitleTitle{ItemID: "item-m", Kind: "movie", IMDbID: "tt0000202",
		TMDBID: 202}, r.cat.langs); err != nil {
		t.Fatal(err)
	}
	if got := r.title(t, "item-m"); got.TMDBID != 202 {
		t.Fatalf("the event's ids: %+v", got)
	}
	anew(ti)
	r.ask(t, "item-m", "zh")
	if !slices.Equal(r.detached(), []string{"att-1"}) || r.title(t, "item-m").MatchedAnewAt == nil {
		t.Errorf("found by 101, the title 202: %v", r.detached())
	}

	// acquire's target still holds it as the old film
	if err := r.svc.OnPackaged(ctx, events.ItemEvent{ItemID: "item-m", Type: "movie",
		ExternalIDs: identity.IDs{"tmdb": "101", "imdb": "tt0000101"}}); err != nil {
		t.Fatal(err)
	}
	if got := r.title(t, "item-m"); got.TMDBID != 202 || got.IMDbID != "tt0000202" {
		t.Errorf("put back: %+v", got)
	}
}

// A match waiting to be downloaded is dropped by the ids it was searched by,
// though an event had the title's row name the new film before the catalog did.
func TestAWaitingSubtitleOfOtherIdsIsDropped(t *testing.T) {
	r, ti := matchRig(t, 1, "de", "zh")
	ctx := context.Background()
	ti.ids = nil // a catalog from before them
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil),
		osResult(12, "zh-cn", "A.Film.WEB", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	if w := r.want(t, "item-m", "zh"); w.State != store.SubtitleFound {
		t.Fatalf("Chinese waits: %+v", w)
	}
	if err := r.svc.st.PutSubtitleTitle(ctx, store.SubtitleTitle{ItemID: "item-m", Kind: "movie", IMDbID: "tt0000202",
		TMDBID: 202}, r.cat.langs); err != nil {
		t.Fatal(err)
	}
	anew(ti)
	if _, _, err := r.svc.readSubtitleCatalog(ctx, r.title(t, "item-m"), r.cat.langs); err != nil {
		t.Fatal(err)
	}
	if w := r.want(t, "item-m", "zh"); w.State != store.SubtitleWanted || len(w.Found) != 0 {
		t.Errorf("the waiting match of the old film: %+v", w)
	}
	if r.title(t, "item-m").MatchedAnewAt == nil {
		t.Error("not said to be matched anew")
	}
}

// In a language no longer the instance's, the subtitle is taken off and its
// want goes with it.
func TestTakingOffInALanguageNoLongerTheInstances(t *testing.T) {
	r, ti := matchRig(t, 18, "de", "zh")
	ctx := context.Background()
	r.src.results["101"] = []map[string]any{osResult(11, "de", "A.Film.WEB", 10, false, nil)}
	r.svc.SubtitlePass(ctx)
	r.cat.langs, r.svc.subs.langs = []string{"en", "zh"}, nil
	anew(ti)
	r.ask(t, "item-m", "zh")
	if _, err := r.svc.st.SubtitleWantOf(ctx, store.SubtitleKey{ItemID: "item-m", Language: "de"}); err != store.ErrNotFound {
		t.Errorf("the want: %v", err)
	}
	if !slices.Equal(r.detached(), []string{"att-1"}) {
		t.Errorf("taken off: %v", r.detached())
	}
}
