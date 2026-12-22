package store

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Why a request waits, why a title's data or its air times could not be read:
// each is stored as a code of a fixed list, with the values the code shows
// beside it, by whoever writes it (WaitsFor, HoldRuleApproval,
// InventoryFailed, ScheduleFailed). The sentence each writer also stores is
// what the built detail of a request embeds (internal/app/follow.go); it is
// never read to tell what happened.
//
// A row stored before the code columns (code '', text not empty) is read by
// its text's fixed parts, by one classifier for each place
// (ClassifyWait, ClassifyReadError, ClassifyAirTimesError): a text none of
// them knows reads as code "other" with the text as its datum.

// WaitCode is why a request awaiting approval waits for an admin.
type WaitCode string

const (
	// WaitSeasonsUnknown: the metadata source could not say how many seasons the series has, which a rule limits.
	WaitSeasonsUnknown WaitCode = "seasonsUnknown"
	// WaitSeasonsOverRule: the series has more seasons than a rule approves, at the request or after a later read.
	WaitSeasonsOverRule WaitCode = "seasonsOverRule"
	// WaitWeeklyLimit: the person is over the weekly limit of a rule.
	WaitWeeklyLimit WaitCode = "weeklyLimit"
	// WaitStartFailed: a rule approved it and acquire could not start following it.
	WaitStartFailed WaitCode = "startFailed"
	// WaitReleasesOverRule: every release found is over what the rule that approved it allows.
	WaitReleasesOverRule WaitCode = "releasesOverRule"
	// WaitHeldHidden: someone who may not be told of it asked for a title the library holds. An admin's to see alone, and
	// it stays on a request whatever its approval (MarkHeldHidden).
	WaitHeldHidden WaitCode = "heldHidden"
	// WaitOther: a stored text no rule of the classifier knows.
	WaitOther WaitCode = "other"
)

// WaitHeldHiddenText is the text stored for WaitHeldHidden.
const WaitHeldHiddenText = "the library holds it, and the person who asked may not be told"

// Wait is why a request waits: its code, and what that code shows beside it.
// A value is 0 or "" where the code has none, or the rule sets none.
type Wait struct {
	Code WaitCode `json:"code,omitempty"`
	// Seasons is how many seasons the series has, SeasonsAllowed how many the
	// rule approves (WaitSeasonsOverRule).
	Seasons        int `json:"seasons,omitempty"`
	SeasonsAllowed int `json:"seasonsAllowed,omitempty"`
	// WeeklyLimit is the rule's approvals a week for one person (WaitWeeklyLimit).
	WeeklyLimit int `json:"weeklyLimit,omitempty"`
	// SizeAllowedMb and QualityAllowed are the largest release and the
	// highest picture quality the rule allows, each where it sets one
	// (WaitReleasesOverRule).
	SizeAllowedMb  int64  `json:"sizeAllowedMb,omitempty"`
	QualityAllowed string `json:"qualityAllowed,omitempty"`
	// Text is the stored text as it is (WaitOther).
	Text string `json:"text,omitempty"`
	// ItemID is the catalog's id of the title the library holds, and Library
	// the name of the library it is in, as the catalog gives it to the admin
	// who reads it (WaitHeldHidden); Library is never stored.
	ItemID  string `json:"itemId,omitempty"`
	Library string `json:"library,omitempty"`
}

// ReadCode is why the last read of a title's data failed.
type ReadCode string

const (
	// ReadNotConfigured: no key for the metadata source is configured.
	ReadNotConfigured ReadCode = "notConfigured"
	// ReadNoAnswer: the metadata source did not answer as it should.
	ReadNoAnswer ReadCode = "noAnswer"
	// ReadUnknownTitle: the metadata source does not know the title.
	ReadUnknownTitle ReadCode = "unknownTitle"
	// ReadUnreadable: its answer could not be read.
	ReadUnreadable ReadCode = "unreadable"
	// ReadSaveFailed: acquire could not store what it read.
	ReadSaveFailed ReadCode = "saveFailed"
	// ReadOther: a stored text no rule of the classifier knows.
	ReadOther ReadCode = "other"
)

// Dated reports whether a read that failed so is read again at a date
// (inventory_retry_at): of a title the source does not know, an answer that
// cannot be read, a result that could not be stored. Not one that is not
// configured, nor one where the source gave no answer — those are tried again
// on the clock, with no date kept.
func (c ReadCode) Dated() bool {
	switch c {
	case ReadUnknownTitle, ReadUnreadable, ReadSaveFailed, ReadOther:
		return true
	}
	return false
}

// ReadError is why the last read of a title's data failed. Text is the other
// system's own error text as it is, where there is one.
type ReadError struct {
	Code ReadCode `json:"code,omitempty"`
	Text string   `json:"text,omitempty"`
}

// AirTimesCode is why the last read of a series' air times failed.
type AirTimesCode string

const (
	// AirTimesNoLookupID: the series has no id to look it up by.
	AirTimesNoLookupID AirTimesCode = "noLookupId"
	// AirTimesUnknownSeries: the schedule source does not know it by its ids.
	AirTimesUnknownSeries AirTimesCode = "unknownSeries"
	// AirTimesSeriesGone: the schedule source does not know a series it listed before.
	AirTimesSeriesGone AirTimesCode = "seriesGone"
	// AirTimesNoAnswer: the schedule source did not answer as it should.
	AirTimesNoAnswer AirTimesCode = "noAnswer"
	// AirTimesUnreadable: its answer could not be read.
	AirTimesUnreadable AirTimesCode = "unreadable"
	// AirTimesOtherSeries: the schedule source's show by the ids is another series.
	AirTimesOtherSeries AirTimesCode = "otherSeries"
	// AirTimesOther: a stored text no rule of the classifier knows.
	AirTimesOther AirTimesCode = "other"
)

// AirTimesError is why the last read of a series' air times failed.
// MatchedSeries is the other series' name as it is (AirTimesOtherSeries), Text
// the other system's own error text as it is, where there is one.
type AirTimesError struct {
	Code          AirTimesCode `json:"code,omitempty"`
	MatchedSeries string       `json:"matchedSeries,omitempty"`
	Text          string       `json:"text,omitempty"`
}

// ReadNotConfiguredText is the text stored for ReadNotConfigured.
const ReadNotConfiguredText = "TMDB is not configured (TMDB_API_KEY): a followed title's episodes and release dates cannot be read"

// dataOf is a value's jsonb: itself, without its code (a column of its own).
func dataOf(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// data is the jsonb column of a wait: what the code shows besides itself.
// A text in the data is clipped as the text columns are (clipText): the other
// system's error can hold the body of its answer.
func (w Wait) data() string {
	w.Code = ""
	w.Text = clipText(w.Text)
	return dataOf(w)
}

func (e ReadError) data() string {
	e.Code = ""
	e.Text = clipText(e.Text)
	return dataOf(e)
}

func (e AirTimesError) data() string {
	e.Code = ""
	e.Text = clipText(e.Text)
	e.MatchedSeries = clipText(e.MatchedSeries)
	return dataOf(e)
}

// waitOf is the wait of a row. The stored text is the truth where it and the
// code disagree (an older version of the service, running beside this one,
// writes the text and leaves code and data as they were): no text is no wait,
// whatever the code column holds; a text the classifier reads as another known
// code reads as that. Else the stored code and data; a row with no code is its
// text read by the classifier. Nil where the row has none.
func waitOf(code string, data []byte, text string) *Wait {
	read := ClassifyWait(text)
	if read == nil {
		return nil
	}
	if code == "" || (read.Code != WaitOther && read.Code != WaitCode(code)) {
		return read
	}
	w := Wait{}
	_ = json.Unmarshal(data, &w)
	w.Code = WaitCode(code)
	return &w
}

func readErrorOf(code string, data []byte, text string) *ReadError {
	read := ClassifyReadError(text)
	if read == nil {
		return nil
	}
	if code == "" || (read.Code != ReadOther && read.Code != ReadCode(code)) {
		return read
	}
	e := ReadError{}
	_ = json.Unmarshal(data, &e)
	e.Code = ReadCode(code)
	return &e
}

func airTimesErrorOf(code string, data []byte, text string) *AirTimesError {
	read := ClassifyAirTimesError(text)
	if read == nil {
		return nil
	}
	if code == "" || (read.Code != AirTimesOther && read.Code != AirTimesCode(code)) {
		return read
	}
	e := AirTimesError{}
	_ = json.Unmarshal(data, &e)
	e.Code = AirTimesCode(code)
	return &e
}

var (
	seasonsOverText = regexp.MustCompile(`^it has (\d+) seasons?(?: now)?, more than (?:a rule|its rule) approves \((\d+)\)$`)
	weeklyText      = regexp.MustCompile(`^over a rule's limit of (\d+) a week for one person$`)
	releasesText    = regexp.MustCompile(`^the releases found are over what its rule approves \((.*)at the most\)$`)
	sizeText        = regexp.MustCompile(`^(\d+(?:\.\d+)?) GB$`)
	showGoneText    = regexp.MustCompile(`^TVmaze does not know its show \d+ any more; looked up again in a week$`)
	otherShowText   = regexp.MustCompile(`^TVmaze's show \d+ by its TVDB or IMDb id is ("(?:[^"\\]|\\.)*"), not this series: its air times are not taken; looked up again in a week$`)
	noAnswerText    = regexp.MustCompile(`(?s)^TMDB did not answer: (.*)$`)
	unknownText     = regexp.MustCompile(`^TMDB does not know it \(.*\)$`)
	scheduleDown    = regexp.MustCompile(`(?s)^TVmaze did not answer: (.*)$`)
	scheduleBad     = regexp.MustCompile(`(?s)^(.+); read again on the next refresh$`)
)

// ClassifyWait reads the text of a wait stored without a code: the code and
// the numbers by the text's fixed parts. A text no rule knows is WaitOther
// with the text. Nil for no text.
func ClassifyWait(text string) *Wait {
	if text == "" {
		return nil
	}
	if text == WaitHeldHiddenText {
		return &Wait{Code: WaitHeldHidden}
	}
	if text == "TMDB can't say yet how many seasons it has, which a rule limits" {
		return &Wait{Code: WaitSeasonsUnknown}
	}
	if m := seasonsOverText.FindStringSubmatch(text); m != nil {
		seasons, _ := strconv.Atoi(m[1])
		allowed, _ := strconv.Atoi(m[2])
		return &Wait{Code: WaitSeasonsOverRule, Seasons: seasons, SeasonsAllowed: allowed}
	}
	if m := weeklyText.FindStringSubmatch(text); m != nil {
		n, _ := strconv.Atoi(m[1])
		return &Wait{Code: WaitWeeklyLimit, WeeklyLimit: n}
	}
	if text == "acquire could not start looking for it; an admin's approval tries again" {
		return &Wait{Code: WaitStartFailed}
	}
	if m := releasesText.FindStringSubmatch(text); m != nil {
		w := Wait{Code: WaitReleasesOverRule}
		for _, part := range strings.Split(strings.TrimSpace(m[1]), ", ") {
			switch size := sizeText.FindStringSubmatch(part); {
			case part == "":
			case size != nil:
				gb, _ := strconv.ParseFloat(size[1], 64)
				w.SizeAllowedMb = int64(math.Round(gb * 1000))
			default:
				w.QualityAllowed = part
			}
		}
		return &w
	}
	return &Wait{Code: WaitOther, Text: text}
}

// ClassifyReadError reads the text of a read error stored without a code. The
// text of an answer that could not be read, and that of acquire's own failure
// to store what it read, have no fixed part: they read as "other".
func ClassifyReadError(text string) *ReadError {
	switch {
	case text == "":
		return nil
	case text == ReadNotConfiguredText:
		return &ReadError{Code: ReadNotConfigured}
	case unknownText.MatchString(text):
		return &ReadError{Code: ReadUnknownTitle}
	}
	if m := noAnswerText.FindStringSubmatch(text); m != nil {
		return &ReadError{Code: ReadNoAnswer, Text: m[1]}
	}
	return &ReadError{Code: ReadOther, Text: text}
}

// ClassifyAirTimesError reads the text of an air times error stored without a
// code. The text an earlier version stored — the bare error, with no fixed
// part — is "other".
func ClassifyAirTimesError(text string) *AirTimesError {
	switch {
	case text == "":
		return nil
	case text == "no TVDB or IMDb id to look it up at TVmaze by; looked up again in a week":
		return &AirTimesError{Code: AirTimesNoLookupID}
	case text == "TVmaze does not know it by its TVDB or IMDb id; looked up again in a week":
		return &AirTimesError{Code: AirTimesUnknownSeries}
	case showGoneText.MatchString(text):
		return &AirTimesError{Code: AirTimesSeriesGone}
	}
	if m := otherShowText.FindStringSubmatch(text); m != nil {
		if name, err := strconv.Unquote(m[1]); err == nil {
			return &AirTimesError{Code: AirTimesOtherSeries, MatchedSeries: name}
		}
	}
	if m := scheduleDown.FindStringSubmatch(text); m != nil {
		return &AirTimesError{Code: AirTimesNoAnswer, Text: m[1]}
	}
	if m := scheduleBad.FindStringSubmatch(text); m != nil {
		return &AirTimesError{Code: AirTimesUnreadable, Text: m[1]}
	}
	return &AirTimesError{Code: AirTimesOther, Text: text}
}
