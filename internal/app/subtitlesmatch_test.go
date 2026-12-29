package app

import (
	"bytes"
	"context"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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
// taken off and its file never taken again, and every language is searched at
// once, by the new ids. The title's own stays.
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
	if w := r.want(t, "item-m", "de"); w.State != store.SubtitleHas || w.FileID != 81 || !slices.Equal(w.Blocked, []int64{11}) {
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
			if err := r.svc.PickSubtitle(ctx, k, c); err != nil {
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
// at the next reading — which comes, whatever is due.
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
	reads := r.cat.reads["item-m"]
	r.svc.SubtitlePass(ctx) // nothing is due but the removal
	if r.cat.reads["item-m"] != reads+1 {
		t.Errorf("not read again: %d", r.cat.reads["item-m"]-reads)
	}
	r.cat.keeps = nil
	searches := len(r.src.searches)
	r.svc.SubtitlePass(ctx)
	// searched as a language never searched: its wait starts over
	if w := r.want(t, "item-m", "zh"); w.State != store.SubtitleNotFound || w.SubtitleID != "" || !slices.Contains(w.Blocked, int64(12)) ||
		w.Searches != 1 {
		t.Errorf("removed, and searched at once: %+v", w)
	}
	if len(r.detached()) != 2 || len(r.src.searches) != searches+1 {
		t.Errorf("%v, %d searches", r.detached(), len(r.src.searches)-searches)
	}
	reads = r.cat.reads["item-m"]
	r.svc.SubtitlePass(ctx)
	if r.cat.reads["item-m"] != reads {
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
	err = r.svc.PickSubtitle(ctx, k, found.Candidates[1])
	if err == nil || !strings.Contains(err.Error(), "matched anew") {
		t.Errorf("the pick: %v", err)
	}
	if !slices.Equal(r.src.downloads, []int64{11}) || !slices.Equal(r.detached(), []string{"att-1"}) {
		t.Errorf("downloaded %v, taken off %v", r.src.downloads, r.detached())
	}
	// the picker reads it too, and offers the file taken off no more
	r.src.results["202"] = r.src.results["101"]
	ti.ids = filmIDs("101", "tt0000101")
	r.svc.SubtitlePass(ctx) // nothing due
	r.cat.titles["item-m"].ids = filmIDs("202", "tt0000202")
	again, err := r.svc.SearchSubtitleTitle(ctx, k)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range again.Candidates {
		if c.FileID == 11 {
			t.Errorf("the taken-off file is offered: %+v", again.Candidates)
		}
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
