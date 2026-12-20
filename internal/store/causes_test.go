package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// A wait reason stored before the codes reads as its code and numbers by the
// text's fixed parts: every text the writers produce (internal/app/rules.go),
// each form of it; a text no rule knows reads as "other" with the text.
func TestClassifyWaitReadsEveryTextTheWritersProduce(t *testing.T) {
	for _, c := range []struct {
		name, text string
		want       *Wait
	}{
		{"none", "", nil},
		{"seasons unknown", "TMDB can't say yet how many seasons it has, which a rule limits", &Wait{Code: WaitSeasonsUnknown}},
		{"seasons over, at the request", "it has 2 seasons, more than a rule approves (1)", &Wait{Code: WaitSeasonsOverRule, Seasons: 2, SeasonsAllowed: 1}},
		{"seasons over, one season", "it has 1 season, more than a rule approves (0)", &Wait{Code: WaitSeasonsOverRule, Seasons: 1}},
		{"seasons over, after a later read", "it has 13 seasons now, more than its rule approves (12)", &Wait{Code: WaitSeasonsOverRule, Seasons: 13, SeasonsAllowed: 12}},
		{"weekly limit", "over a rule's limit of 2 a week for one person", &Wait{Code: WaitWeeklyLimit, WeeklyLimit: 2}},
		{"start failed", "acquire could not start looking for it; an admin's approval tries again", &Wait{Code: WaitStartFailed}},
		{"releases over, size and quality", "the releases found are over what its rule approves (4 GB, 1080p at the most)",
			&Wait{Code: WaitReleasesOverRule, SizeAllowedMb: 4000, QualityAllowed: "1080p"}},
		{"releases over, a size with a decimal", "the releases found are over what its rule approves (4.5 GB at the most)",
			&Wait{Code: WaitReleasesOverRule, SizeAllowedMb: 4500}},
		{"releases over, a size under 1 GB", "the releases found are over what its rule approves (0.5 GB at the most)",
			&Wait{Code: WaitReleasesOverRule, SizeAllowedMb: 500}},
		{"releases over, quality alone", "the releases found are over what its rule approves (720p at the most)",
			&Wait{Code: WaitReleasesOverRule, QualityAllowed: "720p"}},
		{"releases over, no limit named", "the releases found are over what its rule approves ( at the most)", &Wait{Code: WaitReleasesOverRule}},
		{"a text no rule knows", "something an older version said", &Wait{Code: WaitOther, Text: "something an older version said"}},
		{"a near miss is not a rule's", "it has two seasons, more than a rule approves (1)", &Wait{Code: WaitOther, Text: "it has two seasons, more than a rule approves (1)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ClassifyWait(c.text)
			if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
				t.Errorf("ClassifyWait(%q) = %+v, want %+v", c.text, got, c.want)
			}
		})
	}
}

// The same for the read error of a title's data: the one text with a fixed
// part for each cause that has one, the other system's text kept as it is
// where the fixed part carries it; the rest, with no fixed part, is "other".
func TestClassifyReadErrorReadsEveryTextTheWritersProduce(t *testing.T) {
	for _, c := range []struct {
		name, text string
		want       *ReadError
	}{
		{"none", "", nil},
		{"not configured", "TMDB is not configured (TMDB_API_KEY): a followed title's episodes and release dates cannot be read", &ReadError{Code: ReadNotConfigured}},
		{"no answer", "TMDB did not answer: Get \"https://example.test/3/tv/1\": dial tcp: connection refused",
			&ReadError{Code: ReadNoAnswer, Text: "Get \"https://example.test/3/tv/1\": dial tcp: connection refused"}},
		{"no answer, a status", "TMDB did not answer: HTTP 503", &ReadError{Code: ReadNoAnswer, Text: "HTTP 503"}},
		{"unknown title, a series", "TMDB does not know it (/tv/123)", &ReadError{Code: ReadUnknownTitle}},
		{"unknown title, a season", "TMDB does not know it (/tv/123/season/2)", &ReadError{Code: ReadUnknownTitle}},
		{"an answer that cannot be read", "invalid character 'x' looking for beginning of value", &ReadError{Code: ReadOther, Text: "invalid character 'x' looking for beginning of value"}},
		{"a season's answer that cannot be read", "season 2: unexpected end of JSON input", &ReadError{Code: ReadOther, Text: "season 2: unexpected end of JSON input"}},
		{"acquire's own failure to store", "ERROR: deadlock detected (SQLSTATE 40P01)", &ReadError{Code: ReadOther, Text: "ERROR: deadlock detected (SQLSTATE 40P01)"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ClassifyReadError(c.text)
			if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
				t.Errorf("ClassifyReadError(%q) = %+v, want %+v", c.text, got, c.want)
			}
		})
	}
}

// And for the air times error: every text today's writers produce, and the
// older ones — the bare error with no fixed part, and every error followed by
// "; read again on the next refresh".
func TestClassifyAirTimesErrorReadsEveryTextTheWritersProduce(t *testing.T) {
	for _, c := range []struct {
		name, text string
		want       *AirTimesError
	}{
		{"none", "", nil},
		{"no lookup id", "no TVDB or IMDb id to look it up at TVmaze by; looked up again in a week", &AirTimesError{Code: AirTimesNoLookupID}},
		{"series unknown", "TVmaze does not know it by its TVDB or IMDb id; looked up again in a week", &AirTimesError{Code: AirTimesUnknownSeries}},
		{"series gone", "TVmaze does not know its show 4821 any more; looked up again in a week", &AirTimesError{Code: AirTimesSeriesGone}},
		{"no answer", "TVmaze did not answer: HTTP 503", &AirTimesError{Code: AirTimesNoAnswer, Text: "HTTP 503"}},
		{"no answer, a network error", "TVmaze did not answer: Get \"https://example.test/shows/1\": EOF",
			&AirTimesError{Code: AirTimesNoAnswer, Text: "Get \"https://example.test/shows/1\": EOF"}},
		{"unreadable", "TVmaze answered what cannot be read: a redirect; read again on the next refresh",
			&AirTimesError{Code: AirTimesUnreadable, Text: "TVmaze answered what cannot be read: a redirect"}},
		{"another series", `TVmaze's show 501 by its TVDB or IMDb id is "Example Morning Show", not this series: its air times are not taken; looked up again in a week`,
			&AirTimesError{Code: AirTimesOtherSeries, MatchedSeries: "Example Morning Show"}},
		{"another series, a name with a quote", `TVmaze's show 7 by its TVDB or IMDb id is "The \"Other\" Show", not this series: its air times are not taken; looked up again in a week`,
			&AirTimesError{Code: AirTimesOtherSeries, MatchedSeries: `The "Other" Show`}},
		{"an older version: the bare error", "HTTP 503", &AirTimesError{Code: AirTimesOther, Text: "HTTP 503"}},
		{"an older version: any error, read again on the next refresh", "HTTP 503; read again on the next refresh",
			&AirTimesError{Code: AirTimesUnreadable, Text: "HTTP 503"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := ClassifyAirTimesError(c.text)
			if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
				t.Errorf("ClassifyAirTimesError(%q) = %+v, want %+v", c.text, got, c.want)
			}
		})
	}
}

// Only a code whose next read is dated has a date beside it.
func TestOnlyFourReadCodesAreDated(t *testing.T) {
	for code, want := range map[ReadCode]bool{ReadNotConfigured: false, ReadNoAnswer: false, ReadUnknownTitle: true, ReadUnreadable: true, ReadSaveFailed: true, ReadOther: true} {
		if code.Dated() != want {
			t.Errorf("%s: dated = %v", code, !want)
		}
	}
}

// A cause stored with a code reads back as it was written, whatever its
// text says; its data holds no code (the column has it). The values are
// typed in the answer: a number is a number.
func TestACauseWithItsCodeIsReadBackAsWritten(t *testing.T) {
	w := Wait{Code: WaitReleasesOverRule, SizeAllowedMb: 4500, QualityAllowed: "1080p"}
	if got := waitOf("releasesOverRule", []byte(w.data()), "any text"); got == nil || *got != w {
		t.Errorf("wait = %+v, want %+v", got, w)
	}
	if w.data() != `{"sizeAllowedMb":4500,"qualityAllowed":"1080p"}` {
		t.Errorf("wait data = %s", w.data())
	}
	e := ReadError{Code: ReadNoAnswer, Text: "HTTP 503"}
	if got := readErrorOf("noAnswer", []byte(e.data()), "TMDB did not answer: HTTP 503"); got == nil || *got != e {
		t.Errorf("read error = %+v, want %+v", got, e)
	}
	a := AirTimesError{Code: AirTimesOtherSeries, MatchedSeries: "Example Morning Show"}
	if got := airTimesErrorOf("otherSeries", []byte(a.data()), "x"); got == nil || *got != a {
		t.Errorf("air times error = %+v, want %+v", got, a)
	}
	b, _ := json.Marshal(Wait{Code: WaitWeeklyLimit, WeeklyLimit: 2})
	if string(b) != `{"code":"weeklyLimit","weeklyLimit":2}` {
		t.Errorf("wait answer = %s", b)
	}
}

// Where the stored text and the stored code disagree, the text is the truth:
// an older version of the service running beside this one writes the text and
// leaves code and data. No text is no cause, whatever the code column holds
// (a); a text the place's classifier reads as another known code reads as that
// (b); a text it does not know leaves the stored code and data.
func TestTheStoredTextIsTheTruthWhereItAndTheCodeDisagree(t *testing.T) {
	// (a) the text is empty
	if got := waitOf("weeklyLimit", []byte(`{"weeklyLimit":2}`), ""); got != nil {
		t.Errorf("wait with no text = %+v, want none", got)
	}
	if got := readErrorOf("unreadable", []byte(`{"text":"x"}`), ""); got != nil {
		t.Errorf("read error with no text = %+v, want none", got)
	}
	if got := airTimesErrorOf("noAnswer", []byte(`{"text":"x"}`), ""); got != nil {
		t.Errorf("air times error with no text = %+v, want none", got)
	}
	// (b) the text reads as another known code
	if got := waitOf("weeklyLimit", []byte(`{"weeklyLimit":2}`), "it has 3 seasons now, more than its rule approves (2)"); got == nil || *got != (Wait{Code: WaitSeasonsOverRule, Seasons: 3, SeasonsAllowed: 2}) {
		t.Errorf("wait with another text = %+v", got)
	}
	if got := readErrorOf("unreadable", []byte(`{"text":"x"}`), "TMDB did not answer: HTTP 503"); got == nil || *got != (ReadError{Code: ReadNoAnswer, Text: "HTTP 503"}) {
		t.Errorf("read error with another text = %+v", got)
	}
	if got := airTimesErrorOf("unreadable", []byte(`{"text":"x"}`), "no TVDB or IMDb id to look it up at TVmaze by; looked up again in a week"); got == nil || *got != (AirTimesError{Code: AirTimesNoLookupID}) {
		t.Errorf("air times error with another text = %+v", got)
	}
	// a text no rule knows: the stored code and data stand
	if got := readErrorOf("unreadable", []byte(`{"text":"x"}`), "decoding failed"); got == nil || *got != (ReadError{Code: ReadUnreadable, Text: "x"}) {
		t.Errorf("read error with an unknown text = %+v", got)
	}
}

// The other system's text in a data column is clipped as the text column is.
func TestTheTextInADataColumnIsClipped(t *testing.T) {
	long := strings.Repeat("x", 2000)
	for name, data := range map[string]string{
		"wait":      Wait{Code: WaitOther, Text: long}.data(),
		"read":      ReadError{Code: ReadUnreadable, Text: long}.data(),
		"air times": AirTimesError{Code: AirTimesUnreadable, Text: long}.data(),
		"matched":   AirTimesError{Code: AirTimesOtherSeries, MatchedSeries: long}.data(),
	} {
		var v struct{ Text, MatchedSeries string }
		if err := json.Unmarshal([]byte(data), &v); err != nil {
			t.Fatal(err)
		}
		if len(v.Text) > len(clipText(long)) || len(v.MatchedSeries) > len(clipText(long)) || len(data) > 600 {
			t.Errorf("%s: the data holds %d bytes", name, len(data))
		}
	}
}

// What the three writers store is what the readers read back, written with
// the code or stored before it; a later success, or an admin's word, clears
// it. Runs over a database.
func TestTheStoredCausesAreReadBack(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()

	// a request awaiting approval: why it waits
	if err := s.CreateWanted(ctx, Wanted{ID: "w-causes-1", MediaType: "movie", Title: "Example Film", Approval: ApprovalAwaiting}); err != nil {
		t.Fatal(err)
	}
	why := Wait{Code: WaitSeasonsOverRule, Seasons: 3, SeasonsAllowed: 2}
	if err := s.WaitsFor(ctx, "w-causes-1", why, "it has 3 seasons, more than a rule approves (2)"); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetWanted(ctx, "w-causes-1")
	if err != nil || got.Wait == nil || *got.Wait != why || got.WaitReason != "it has 3 seasons, more than a rule approves (2)" {
		t.Fatalf("a wait reason written with its code: %+v %v", got, err)
	}
	// stored before the codes: the text alone
	if _, err := s.pool.Exec(ctx, `UPDATE wanted_items SET wait_code = '', wait_data = '{}', wait_reason = $2 WHERE id = $1`,
		"w-causes-1", "over a rule's limit of 3 a week for one person"); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.GetWanted(ctx, "w-causes-1"); got.Wait == nil || *got.Wait != (Wait{Code: WaitWeeklyLimit, WeeklyLimit: 3}) {
		t.Errorf("a wait reason stored before: %+v", got.Wait)
	}
	// the same cause written again changes nothing; another replaces it
	if err := s.WaitsFor(ctx, "w-causes-1", Wait{Code: WaitWeeklyLimit, WeeklyLimit: 3}, "over a rule's limit of 3 a week for one person"); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.GetWanted(ctx, "w-causes-1"); got.Wait == nil || got.Wait.Code != WaitWeeklyLimit {
		t.Errorf("a wait reason written again: %+v", got.Wait)
	}
	if err := s.DecideWanted(ctx, "w-causes-1", ApprovalAwaiting, ApprovalApproved, "admin"); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.GetWanted(ctx, "w-causes-1"); got.Wait != nil || got.WaitReason != "" {
		t.Errorf("an admin's word clears it: %+v", got)
	}

	// a rule's approval taken back
	if err := s.CreateWanted(ctx, Wanted{ID: "w-causes-2", MediaType: "movie", Title: "Example Film Two", Approval: ApprovalApproved, DecidedBy: RuleDecider + "r1"}); err != nil {
		t.Fatal(err)
	}
	held := Wait{Code: WaitReleasesOverRule, QualityAllowed: "720p"}
	if ok, err := s.HoldRuleApproval(ctx, "w-causes-2", held, "the releases found are over what its rule approves (720p at the most)"); err != nil || !ok {
		t.Fatalf("held: %v %v", ok, err)
	}
	if got, _ = s.GetWanted(ctx, "w-causes-2"); got.Approval != ApprovalAwaiting || got.Wait == nil || *got.Wait != held {
		t.Errorf("a rule's approval taken back: %+v", got)
	}

	// the title's data and its air times
	ti := approvedFollow(t, s, Title{TMDBID: 990991, Kind: "series", Title: "Example Causes Show"})
	progress := func() Progress {
		t.Helper()
		m, err := s.TitleProgress(ctx, []string{ti.ID})
		if err != nil {
			t.Fatal(err)
		}
		return m[ti.ID]
	}
	if p := progress(); p.ReadError != nil || p.AirTimesError != nil || p.ReadDated {
		t.Fatalf("no cause yet: %+v %+v", p.ReadError, p.AirTimesError)
	}
	if err := s.InventoryFailed(ctx, ti.ID, ReadError{Code: ReadUnknownTitle}, "TMDB does not know it (/tv/990991)", true); err != nil {
		t.Fatal(err)
	}
	p := progress()
	if p.ReadError == nil || *p.ReadError != (ReadError{Code: ReadUnknownTitle}) || p.ReadAgain == nil || !p.ReadDated || p.InventoryErr == "" {
		t.Errorf("a title TMDB does not know: %+v again %v", p.ReadError, p.ReadAgain)
	}
	// TMDB not answering after that: no date beside the code, but the condition that
	// shows a failed read still holds (a next read is dated)
	if err := s.InventoryFailed(ctx, ti.ID, ReadError{Code: ReadNoAnswer, Text: "HTTP 503"}, "TMDB did not answer: HTTP 503", false); err != nil {
		t.Fatal(err)
	}
	p = progress()
	if p.ReadError == nil || *p.ReadError != (ReadError{Code: ReadNoAnswer, Text: "HTTP 503"}) || p.ReadAgain != nil || !p.ReadDated {
		t.Errorf("TMDB not answering: %+v again %v dated %v", p.ReadError, p.ReadAgain, p.ReadDated)
	}
	// stored before: by its text
	if _, err := s.pool.Exec(ctx, `UPDATE titles SET inventory_code = '', inventory_data = '{}', inventory_error = $2 WHERE id = $1`,
		ti.ID, ReadNotConfiguredText); err != nil {
		t.Fatal(err)
	}
	if p = progress(); p.ReadError == nil || p.ReadError.Code != ReadNotConfigured || p.ReadAgain != nil {
		t.Errorf("a read error stored before: %+v", p.ReadError)
	}
	if err := s.ScheduleFailed(ctx, ti.ID, AirTimesError{Code: AirTimesOtherSeries, MatchedSeries: "Example Morning Show"},
		`TVmaze's show 501 by its TVDB or IMDb id is "Example Morning Show", not this series`, ScheduleOtherShow); err != nil {
		t.Fatal(err)
	}
	if p = progress(); p.AirTimesError == nil || *p.AirTimesError != (AirTimesError{Code: AirTimesOtherSeries, MatchedSeries: "Example Morning Show"}) {
		t.Errorf("another series: %+v", p.AirTimesError)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE titles SET schedule_code = '', schedule_data = '{}', schedule_error = $2 WHERE id = $1`,
		ti.ID, "TVmaze did not answer: HTTP 503"); err != nil {
		t.Fatal(err)
	}
	if p = progress(); p.AirTimesError == nil || *p.AirTimesError != (AirTimesError{Code: AirTimesNoAnswer, Text: "HTTP 503"}) {
		t.Errorf("an air times error stored before: %+v", p.AirTimesError)
	}
	// a read that succeeds clears both
	if _, err := s.ApplySchedule(ctx, ti.ID, ScheduledShow{ID: 501, Kind: ScheduleBroadcast}); err != nil {
		t.Fatal(err)
	}
	if p = progress(); p.AirTimesError != nil {
		t.Errorf("an air times read that succeeds: %+v", p.AirTimesError)
	}
	if err := s.InventoryFailed(ctx, ti.ID, ReadError{Code: ReadUnreadable, Text: "x"}, "x", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplySeriesInventory(ctx, ti.ID, SeriesRead{Status: "Returning Series", Running: true, Seasons: map[int]int{1: 1}, Read: []int{1},
		Episodes: []EpisodeRead{{TMDBID: 9901, Season: 1, Episode: 1, AirDate: day(2)}}}); err != nil {
		t.Fatal(err)
	}
	if p = progress(); p.ReadError != nil || p.ReadDated || p.ReadAgain != nil {
		t.Errorf("a read that succeeds: %+v dated %v", p.ReadError, p.ReadDated)
	}
}
