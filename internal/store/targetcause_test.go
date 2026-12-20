package store

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func n(v int) *int { return &v }

// Every sentence the server stores of a target that a code names reads as that
// code, with the values the sentence carries; every sentence of the forms that
// are not coded here reads as none.
func TestTheSentencesOfTargetsReadAsTheirCodes(t *testing.T) {
	for _, c := range targetSentenceCases() {
		got := ClassifyTarget(c.text)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q reads as %s, want %s", c.text, show(got), show(c.want))
		}
	}
}

type targetSentenceCase struct {
	text string
	want *TargetCause
}

// targetSentenceCases are the sentences the tests hold of a target, each with
// what the rules give for it (the rules' version follows them:
// TestTheRulesVersionFollowsTheRules).
func targetSentenceCases() []targetSentenceCase {
	tail := "; the download stays in its client, the release blocked for it"
	return []targetSentenceCase{
		// queued, waiting for a slot, the slots not counted
		{"queued for a search and grab", &TargetCause{Code: CauseQueued}},
		{"queued: 3 download(s) already in flight (cap 3); tried again when a slot is free",
			&TargetCause{Code: CauseWaitingForSlot, Downloads: n(3), DownloadLimit: n(3)}},
		{"queued: refusing grab: 2 download(s) already in flight (cap 2)", &TargetCause{Code: CauseWaitingForSlot, Downloads: n(2), DownloadLimit: n(2)}},
		{"queued: refusing grab: 4 download(s) in flight or on their way (cap 4)", &TargetCause{Code: CauseWaitingForSlot, Downloads: n(4), DownloadLimit: n(4)}},
		{"queued: 0 download(s) already in flight (cap 1); tried again when a slot is free", &TargetCause{Code: CauseWaitingForSlot, Downloads: n(0), DownloadLimit: n(1)}},
		{"queued: cannot count active downloads: connection refused; tried again when a slot is free",
			&TargetCause{Code: CauseSlotsUnknown, Text: "connection refused"}},
		{"queued: refusing grab: cannot count active downloads: timeout", &TargetCause{Code: CauseSlotsUnknown, Text: "timeout"}},
		// grabbed: the client, the source where the sentence names one
		{"grabbed", &TargetCause{Code: CauseGrabbed}},
		{"grabbed NZB S01E02 from Example Source via client-1", &TargetCause{Code: CauseGrabbed, Client: "client-1", Source: "Example Source"}},
		{"grabbed torrent Example Film from Example Source via client-2", &TargetCause{Code: CauseGrabbed, Client: "client-2", Source: "Example Source"}},
		{"grabbed link S02E01-E03 from Source via client-3", &TargetCause{Code: CauseGrabbed, Client: "client-3", Source: "Source"}},
		{"grabbed S01E02 via client-1", &TargetCause{Code: CauseGrabbed, Client: "client-1"}},
		{"grabbed Escape from Example Place via client-1", &TargetCause{Code: CauseGrabbed, Client: "client-1"}},
		// the hand-over whose answer was lost
		{"handed to the gateway, but its answer was lost: waiting for the download's events (gateway timeout)",
			&TargetCause{Code: CauseAnswerLost, Text: "gateway timeout"}},
		{"handed to the gateway, but its answer was lost: waiting for the download's events", &TargetCause{Code: CauseAnswerLost}},
		// the search
		{"search failed: no source answered", &TargetCause{Code: CauseSearchFailed, Text: "no source answered"}},
		{"searched: 3 release(s) found for Example Show S01E02, 3 of them published before it aired — most likely fakes, not taken on their own; " +
			"pick one under pick a release if you are sure", &TargetCause{Code: CauseReleasesTooEarly, ReleasesFound: n(3), TooEarly: n(3)}},
		// some of the releases found published before it aired, none usable
		{"searched: 5 release(s) found for Example Show S01E02, 2 of them published before it aired — most likely fakes, not taken on their own; " +
			"pick one under pick a release if you are sure", &TargetCause{Code: CauseReleasesTooEarly, ReleasesFound: n(5), TooEarly: n(2)}},
		{"searched: no releases found for Example Show S01E02", &TargetCause{Code: CauseNothingUsable}},
		{"searched: no releases found for Example Show S01E0…", &TargetCause{Code: CauseNothingUsable}},
		{"downloaded; started again by an admin", &TargetCause{Code: CauseStartedAgain}},
		// the download, its import
		{"downloaded; not copied into the library yet: client-1 gave its job id j9 to an earlier download, whose import is not done (pending); queued once it is",
			&TargetCause{Code: CauseImportWaits, Client: "client-1"}},
		{"downloaded; handing it over to the library", &TargetCause{Code: CauseHandingOver}},
		{"downloaded; copying into the library", &TargetCause{Code: CauseCopying}},
		{"downloaded; the grab could not be read, trying again in 5s: connection refused", &TargetCause{Code: CauseRecordsUnreadable, Text: "connection refused"}},
		{"downloaded; the title could not be read, trying again in 5s: x", &TargetCause{Code: CauseRecordsUnreadable, Text: "x"}},
		{"downloaded; the targets could not be read, trying again in 1m30s: x", &TargetCause{Code: CauseRecordsUnreadable, Text: "x"}},
		{"downloaded; the download client could not be read, trying again in 5s: x", &TargetCause{Code: CauseRecordsUnreadable, Text: "x"}},
		{"downloaded; the download's folder is not there, trying again in 5s: file does not exist", &TargetCause{Code: CauseFolderMissing}},
		{"downloaded; copying into the library failed, trying again in 5m0s: no space left", &TargetCause{Code: CauseCopyFailed, Text: "no space left"}},
		{"downloaded; the hand-over to the catalog failed, trying again in 5m0s: HTTP 502", &TargetCause{Code: CauseHandOverFailed, Text: "HTTP 502"}},
		{"downloaded, not in the library: copying into the library failed 5 times, so acquire stopped trying; start it again once that is fixed (no space left)",
			&TargetCause{Code: CauseCopyStopped, Tries: n(5), Text: "no space left"}},
		{"downloaded, not in the library: the hand-over to the catalog failed 5 times, so acquire stopped trying; start it again once that is fixed (HTTP 502)",
			&TargetCause{Code: CauseHandOverStopped, Tries: n(5), Text: "HTTP 502"}},
		{"waiting for the catalog: it does not take episodes by identity yet (HTTP 501)", &TargetCause{Code: CauseCatalogNotReady, Text: "HTTP 501"}},
		// the files
		{"the catalog refused Example.S01E02.mkv: not a video" + tail, &TargetCause{Code: CauseFileRefused, File: "Example.S01E02.mkv", Text: "not a video"}},
		{"Example.S01E01-E09.mkv covers 9 episodes in a row (S01E01-E09); the catalog takes at most 4 in one file" + tail,
			&TargetCause{Code: CauseTooManyEpisodes, EpisodesCovered: n(9), EpisodesAllowed: n(4)}},
		{"the download holds no file for S01E02" + tail, &TargetCause{Code: CauseNoMatchingFile}},
		{"the download holds no file for movie" + tail, &TargetCause{Code: CauseNoMatchingFile}},
		{"no video file in the completed download" + tail, &TargetCause{Code: CauseNoVideoFile}},
		{"the pack Example.Show.S01.1080p held no file for it; wanted again, the pack blocked for it", &TargetCause{Code: CauseNotInPack, Release: "Example.Show.S01.1080p"}},
		{"Example.S01E02.mkv was not taken in (HTTP 409); S01E02 is not in the library by it: wanted again, the release blocked for it",
			&TargetCause{Code: CauseFileNotTakenIn, File: "Example.S01E02.mkv", Text: "HTTP 409"}},
		// the end of a download
		{"cancelled: its download was removed from the client; wanted again, that release blocked for it", &TargetCause{Code: CauseDownloadCancelled}},
		{"cancelled: its download was removed from the client; the library keeps the file it holds, that release blocked for it", &TargetCause{Code: CauseDownloadCancelled}},
		{"nothing was heard of its download for two days and the gateway does not know it: given up, wanted again", &TargetCause{Code: CauseDownloadLost}},
		{"download failed: not enough space", &TargetCause{Code: CauseDownloadFailed, Text: "not enough space"}},
		{"download failed: download failed", &TargetCause{Code: CauseDownloadFailed}},
		{"in the library as item it-1; pipeline running", &TargetCause{Code: CausePackaging}},
		{"the library holds it already, as item it-1", &TargetCause{Code: CauseInLibrary}},
		// a failure's wrappers: the cause's own code stays, with how many times it failed
		{LeftForAHuman + "download failed: not enough space", &TargetCause{Code: CauseDownloadFailed, Text: "not enough space", Failures: n(5)}},
		{"failed 2 times; wanted again, its failed releases blocked — download failed: x", &TargetCause{Code: CauseDownloadFailed, Text: "x", Failures: n(2)}},
		{"failed 1 time; wanted again, its failed releases blocked — no video file in the completed download" + tail,
			&TargetCause{Code: CauseNoVideoFile, Failures: n(1)}},
		{LeftForAHuman + "the catalog refused A.mkv: no" + tail, &TargetCause{Code: CauseFileRefused, File: "A.mkv", Text: "no", Failures: n(5)}},
		// a sentence cut short by its writer's clip
		{"downloaded, not in the library: copying into the library failed 5 times, so acquire stopped trying; start it again once that is fixed (no sp…",
			&TargetCause{Code: CauseCopyStopped, Tries: n(5), Text: "no sp"}},

		// no code: a reason of a grab not made without the sentence around it (the three sentences: TestTheSentencesOfAGrabNotMade)
		{"its request awaits an admin's approval: approve it in the requests view first", nil},
		{"no download client is enabled — add one under download clients", nil},
		// no code: a replacement
		{"held as item it-1; its file is being replaced: grabbed NZB S01E02 from Source via client-1", nil},
		{"held as item it-1; its new file is downloaded; it goes to the catalog, which replaces the file it has with it", nil},
		{"held as item it-1; its file was not replaced: cancelled: its download was removed from the client; the library keeps the file it holds, that release blocked for it", nil},
		// no code: what is no word of a grab (the air times' holds, the library's own words)
		{"TMDB moved its air date: no automatic grab takes it until TVmaze's air times of it are read again", nil},
		{"no longer in the library; wanted again", nil},
		{"in the library", nil},
		// no code: the older form of the 404 form, and what no rule knows
		{"grab failed: the gateway is down", nil},
		{"the download failed: 412 blocks missing", nil},
		{"", nil},
		{LeftForAHuman + "a text no rule knows", nil},
		{"failed 2 times; wanted again, its failed releases blocked — a text no rule knows", nil},
	}
}

func show(c *TargetCause) string {
	b, _ := json.Marshal(c)
	return string(b)
}

// The reader gives what the stored sentence says, values included, whatever
// code and data are stored beside it (the database test over the stale columns:
// TestEveryWriterOfATargetsDetailLeavesItsCode).
func TestTheCauseOfARowIsWhatItsSentenceSays(t *testing.T) {
	queued := TargetCause{Code: CauseQueued}
	for _, c := range []struct {
		name, text string
		want       *TargetCause
	}{
		{"a sentence", QueuedForGrabText, &queued},
		{"another sentence", "search failed: x", &TargetCause{Code: CauseSearchFailed, Text: "x"}},
		{"a sentence no rule knows", "TMDB numbers this episode S01E02 now", nil},
		{"no sentence", "", nil},
		{"its values", "queued: 2 download(s) already in flight (cap 3)", &TargetCause{Code: CauseWaitingForSlot, Downloads: n(2), DownloadLimit: n(3)}},
		{"a zero is a zero", "queued: 0 download(s) already in flight (cap 1)", &TargetCause{Code: CauseWaitingForSlot, Downloads: n(0), DownloadLimit: n(1)}},
	} {
		if got := targetCauseOf(c.text); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %s, want %s", c.name, show(got), show(c.want))
		}
	}
}

// The data column holds the values and not the code, a zero stays a zero, and
// the other system's text is clipped as the text columns are.
func TestTheDataOfACauseIsItsValuesAlone(t *testing.T) {
	code, data := targetCauseColumns("queued: 0 download(s) already in flight (cap 2)")
	if code != "waitingForSlot" || data != `{"downloads":0,"downloadLimit":2}` {
		t.Errorf("a zero: %q %s", code, data)
	}
	if code, data = targetCauseColumns("the pack x held no file for it; wanted again, the pack blocked for it"); code != "notInPack" || data != `{"release":"x"}` {
		t.Errorf("a release: %q %s", code, data)
	}
	if code, data = targetCauseColumns("a text no rule knows"); code != "" || data != "{}" {
		t.Errorf("no rule: %q %s", code, data)
	}
	long := strings.Repeat("e", 900)
	var c TargetCause
	if _, data = targetCauseColumns("search failed: " + long); json.Unmarshal([]byte(data), &c) != nil || len(c.Text) != 500 {
		t.Errorf("clipped: %d", len(c.Text))
	}
}

// Another system's own text is an admin's alone: the cause without it is the
// same cause, and the one given is not changed.
func TestACauseWithoutTheOtherSystemsText(t *testing.T) {
	c := &TargetCause{Code: CauseDownloadFailed, Text: "x", Failures: n(2)}
	got := c.WithoutText()
	if got.Text != "" || got.Code != CauseDownloadFailed || *got.Failures != 2 || c.Text != "x" {
		t.Errorf("%+v from %+v", got, c)
	}
	if (*TargetCause)(nil).WithoutText() != nil {
		t.Error("none stays none")
	}
}

// Whoever writes the sentence writes the code, in the same statement: every
// statement of this package that sets acquisition_targets.detail sets
// detail_code, detail_data and detail_proof too. Read from the source, so a writer that stops
// writing them fails here without a database.
func TestEveryWriterOfATargetsDetailWritesItsCode(t *testing.T) {
	setsDetail := regexp.MustCompile(`(?:^|[\s,])detail\s*=\s`)
	setsCode := regexp.MustCompile(`(?:^|[\s,])detail_code\s*=\s`)
	setsData := regexp.MustCompile(`(?:^|[\s,])detail_data\s*=\s`)
	setsProof := regexp.MustCompile(`(?:^|[\s,])detail_proof\s*=\s`)
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, pkg := range pkgs {
		for name, f := range pkg.Files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			ast.Inspect(f, func(node ast.Node) bool {
				lit, ok := node.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				sql, err := strconv.Unquote(lit.Value)
				if err != nil {
					return true
				}
				// a statement of the targets' table, or one of the pieces the
				// holdings' statements are built from
				if !strings.Contains(sql, "acquisition_targets") && !strings.Contains(sql, "held_item_id = ") {
					return true
				}
				if strings.Contains(sql, "UPDATE titles") || strings.Contains(sql, "UPDATE target_grabs") {
					return true
				}
				if !setsDetail.MatchString(sql) {
					return true
				}
				seen++
				if !setsCode.MatchString(sql) || !setsData.MatchString(sql) || !setsProof.MatchString(sql) {
					t.Errorf("%s: a statement sets detail and not its code, data and proof:\n%s", fset.Position(lit.Pos()), sql)
				}
				return true
			})
		}
	}
	if seen < 15 {
		t.Errorf("only %d statements that set a target's detail were found: the scan reads nothing", seen)
	}
}
