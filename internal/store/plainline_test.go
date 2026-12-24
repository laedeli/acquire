package store

import (
	"context"
	"strings"
	"testing"
)

// What someone who is no admin reads of a line, by the forms it is kept in.
func TestALineInPlainWords(t *testing.T) {
	tail := "; the download stays in its client, the release blocked for it"
	for _, c := range []struct{ line, reads string }{
		// a file, in each of the forms its refusal is kept in
		{"the catalog refused A.mkv, the library's file not checked: held as item it-1" + tail, "file refused"},
		{"the catalog refused A.mkv, the library's file is the same: held as item it-1", "file refused"},
		{"the catalog refused A.mkv", "file refused"},
		{"ingest failed: ingest 409: held as item it-1", "file refused"},
		{"another file lies in the arrivals where A.mkv goes" + tail, "file name taken"},
		{"A.mkv was not taken in (held as item it-1); S01E02 is not in the library by it: wanted again, the release blocked for it", "file not taken in"},
		// the library's
		{"in the library as item it-1; pipeline running; not taken over: the title keeps its name", "in the library; being packaged"},
		{"the library holds it already, as item it-1", "in the library"},
		{"held as item it-1; its file was not replaced: the catalog refused A.mkv: no", "in the library"},
		{"item it-1: the catalog refused A.mkv: no", ""},
		{"pick of the file of item it-1, Example Film", "pick of the file of Example Film"},
		// another system's words after acquire's own
		{"search failed: the source said x", "search failed"},
		{"grab failed: the client said x", "grab failed"},
		{"ingest failed: no answer", "ingest failed"},
		{"the download could not be read: open /downloads/x: permission denied", "the download could not be read"},
		{"ingested; pipeline running; not taken over: the title keeps its name", "ingested; pipeline running"},
		{"copied and handed over, not released: the client said x", "copied and handed over, not released"},
		{"the finished download could not be queued for import: x", "the finished download could not be queued for import"},
		{"downloaded; copying into the library failed, trying again in 5m0s: open /arrivals/x", "downloaded; copying into the library failed, trying again in 5m0s"},
		{"search failed: " + strings.Repeat("long ", 200), "search failed"},
		// what a line is wrapped in stays
		{LeftForAHuman + "the catalog refused A.mkv: held as item it-1" + tail, LeftForAHuman + "file refused"},
		{"approved by an admin · the catalog refused A.mkv: held as item it-1" + tail, "approved by an admin · file refused"},
		// and a line of acquire's own is told as it is
		{"downloading", "downloading"},
		{"no video file in the completed download" + tail, "no video file in the completed download" + tail},
		{"", ""},
	} {
		if got := PlainLine(c.line); got != c.reads {
			t.Errorf("%q reads %q, want %q", c.line, got, c.reads)
		}
	}
}

// What a target's last search said, by its outcome: acquire's own words stay,
// an error and another system's words do not.
func TestASearchNoteInPlainWords(t *testing.T) {
	const theirs = `Post "http://gateway.example:8080/add": connection refused`
	for _, c := range []struct{ outcome, note, reads string }{
		{SearchError, "indexer K: " + theirs, "search failed"},
		{SearchError, "", ""},
		{SearchFound, "3 release(s); best Example.Film.2021-G via K (score 5)", "3 release(s); best Example.Film.2021-G via K (score 5)"},
		{SearchNone, "nothing found", "nothing found"},
		{SearchFound, FoundNotGrabbedLead + "1 download(s) already in flight (cap 1)", FoundNotGrabbedLead + "1 download(s) already in flight (cap 1)"},
		{SearchFound, FoundNotGrabbedLead + "the download gateway cannot be reached: " + theirs, FoundNotGrabbedLead + "the download gateway cannot be reached"},
		{SearchFound, FoundNotGrabbedLead + theirs, "found; not grabbed yet"},
		{SearchFound, FoundNotGrabbedLead + "in a source's newest releases; " + theirs, "found; not grabbed yet"},
	} {
		if got := PlainSearchNote(c.outcome, c.note); got != c.reads {
			t.Errorf("%s %q reads %q, want %q", c.outcome, c.note, got, c.reads)
		}
		if got := (Target{SearchOutcome: c.outcome, SearchDetail: c.note}).WithoutText().SearchDetail; got != c.reads {
			t.Errorf("a target's %q reads %q, want %q", c.note, got, c.reads)
		}
	}
}

// Every sentence the tests hold: neither another system's words, nor an item,
// nor the arrivals.
func TestNoLineTellsAnothersWords(t *testing.T) {
	for _, line := range targetRulesCorpus() {
		got := PlainLine(line)
		if c := ClassifyTarget(line); c != nil && strings.Contains(" "+got+" ", " "+c.Text+" ") {
			t.Errorf("%q reads %q, with %q", line, got, c.Text)
		}
		for _, w := range []string{"it-1", "arrivals"} {
			if strings.Contains(got, w) {
				t.Errorf("%q reads %q, with %q", line, got, w)
			}
		}
	}
	m := Target{ID: "t1", Detail: "the catalog refused A.mkv: held as item it-1"}
	m.Cause = ClassifyTarget(m.Detail)
	if got := m.WithoutText(); got.Detail != "file refused" || got.Cause.Text != "" || m.Cause.Text == "" {
		t.Errorf("a target reads %+v %+v from %+v", got, got.Cause, m)
	}
}

// What became of a file the catalog refused stays on record: a later try that
// finds no file for its target does not say there was none. An expected one
// may turn out missing, and a refused one may be taken in.
func TestARefusedFileIsNeverRecordedAsMissing(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	id, eps := series(t, s, 25, 1)
	grabOn(t, s, "tg_a", id, eps[0], "nzbget", "5", 0)
	row := func(state, path string) GrabFile {
		t.Helper()
		if err := s.RecordGrabFile(ctx, GrabFile{Adapter: "nzbget", ClientJobID: "5", GrabID: "tg_a", TargetID: eps[0],
			State: state, Path: path, Detail: state}); err != nil {
			t.Fatal(err)
		}
		files, err := s.GrabFiles(ctx, "tg_a")
		if err != nil || len(files) != 1 {
			t.Fatalf("%+v %v", files, err)
		}
		return files[0]
	}
	for _, c := range []struct{ state, path, is, at string }{
		{"missing", "", "missing", ""}, // expected before
		{"failed", "/downloads/a.mkv", "failed", "/downloads/a.mkv"},
		{"missing", "", "failed", "/downloads/a.mkv"},
		{"imported", "/arrivals/a.mkv", "imported", "/arrivals/a.mkv"},
	} {
		if got := row(c.state, c.path); got.State != c.is || got.Path != c.at || got.Detail != c.is {
			t.Errorf("recorded %s: it is %+v, want %s at %q", c.state, got, c.is, c.at)
		}
	}
}
