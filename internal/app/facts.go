package app

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// A title's facts in the apps (laedeli/acquire#50): one value each, under a
// name the declaration gives it (httpapi/contributions.go). A count stands
// by itself, a status is one word of the state list, and a sentence is only
// the reason a request failed. A fact without a value is left out of the
// answer, so portal-api leaves it out of the screen (19.3.3).

// RequestFacts are the facts of the request there is for a title: how many
// episodes it asked for and how many of them the library holds; while a
// download is under way the share done, the amount, the speed and the time
// left, or since when no report came; who asked (an admin alone), how many
// more, and when; the rule that approved it; and why it failed.
type RequestFacts struct {
	Episodes     *int     `json:"episodes,omitempty"`
	HeldEpisodes *int     `json:"heldEpisodes,omitempty"`
	Downloaded   string   `json:"downloaded,omitempty"`
	Amount       string   `json:"amount,omitempty"`
	Speed        string   `json:"speed,omitempty"`
	TimeLeft     string   `json:"timeLeft,omitempty"`
	LastReport   string   `json:"lastReport,omitempty"`
	AskedBy      []string `json:"askedBy,omitempty"`
	More         *int     `json:"more,omitempty"`
	AskedAt      string   `json:"askedAt,omitempty"`
	ApprovedBy   string   `json:"approvedBy,omitempty"`
	Reason       string   `json:"reason,omitempty"`
}

// downloadNow is what the downloads under way for a request report at a
// moment, summed: the bytes done and in all (sized: every download reports
// its size), the speed of those downloading, the longest time left (timed:
// every download reports one, and every one is downloading), and the oldest
// report that stopped coming (zero for none).
type downloadNow struct {
	running            int
	done, total, speed int64
	sized, timed       bool
	downloading        int
	eta                int32
	staleSince         time.Time
}

func downloadsNow(running []store.Download, now time.Time) downloadNow {
	d := downloadNow{running: len(running), sized: len(running) > 0, timed: true}
	for _, r := range running {
		if !r.UpdatedAt.IsZero() && now.Sub(r.UpdatedAt) > reportMax &&
			(d.staleSince.IsZero() || r.UpdatedAt.Before(d.staleSince)) {
			d.staleSince = r.UpdatedAt
		}
		d.done += max(r.BytesDone, 0)
		d.total += max(r.BytesTotal, 0)
		if r.BytesTotal <= 0 {
			d.sized = false
		}
		if r.State != "downloading" {
			continue
		}
		d.downloading++
		d.speed += max(r.SpeedBps, 0)
		if r.EtaSec == nil || *r.EtaSec <= 0 {
			d.timed = false
		} else {
			d.eta = max(d.eta, *r.EtaSec)
		}
	}
	d.timed = d.timed && d.downloading > 0 && d.downloading == len(running)
	return d
}

// requestFacts are request v's facts at now, most characters each at the
// most. askedBy and more are who asked and how many more (askedByOf), nil
// for anyone but an admin; a count of 0 is a value, and shows "0". withProgress: the screen draws the request's
// progress in numbers (19.C21), so the facts that would repeat them — the
// episodes, the share done, the amount, the speed, the time left and the
// last report — are left out.
func requestFacts(v RequestView, running []store.Download, now time.Time, askedBy []string, more *int, withProgress bool, most int) RequestFacts {
	var f RequestFacts
	state := stateOf(v)
	if !withProgress {
		if p := v.Progress; p != nil && p.Kind == "series" && (p.EpisodesRead || p.Episodes > 0) {
			// A count of 0 is a value (0 held, 0 episodes aired yet); only
			// a series whose episodes were never read has none.
			f.Episodes, f.HeldEpisodes = refTo(p.Episodes), refTo(min(p.Held, p.Episodes))
		}
		if state == StateComing || state == StatePreparing {
			d := downloadsNow(running, now)
			if d.sized && d.total > 0 {
				f.Downloaded = shareWords(d.done, d.total)
				f.Amount = amountWords(d.done, d.total)
			}
			switch {
			case !d.staleSince.IsZero():
				// What a client last said of its speed is no speed now.
				f.LastReport = rfc3339(d.staleSince)
			case d.downloading > 0 && d.speed > 0:
				f.Speed = speedWords(d.speed)
				if d.timed {
					f.TimeLeft = leftWords(d.eta)
				}
			}
		}
	}
	f.AskedBy, f.More = askedBy, more
	f.AskedAt = rfc3339(v.RequestedAt)
	if v.ByRule() && state != StateHeld {
		f.ApprovedBy = plainText(noDot(v.RuleName), most)
		if f.ApprovedBy == "" {
			f.ApprovedBy = "a rule"
		}
	}
	if state == StateFailed {
		f.Reason = failedReason(v)
	}
	return f
}

// askedByOf is who asked for a request, as an admin is told: the names
// their tokens carried, else those acquire saw them carry before (names),
// as many as fit in most characters joined by ", "; and how many more asked
// that no name is shown for. Of a request with no asker, the name it keeps
// — whom an admin asked for it for.
func askedByOf(askers []store.Asker, names map[string]string, kept string, most int) ([]string, *int) {
	var named []string
	unnamed := 0
	seen := map[string]bool{}
	for _, a := range askers {
		n := plainText(noDot(a.Name), 0)
		if n == "" {
			n = plainText(noDot(names[a.Sub]), 0)
		}
		switch {
		case n == "":
			unnamed++
		case !seen[n]:
			seen[n] = true
			named = append(named, n)
		}
	}
	if k := plainText(noDot(kept), 0); len(askers) == 0 && k != "" {
		named = []string{k}
	}
	shown := plainList(named, most)
	return shown, refTo(unnamed + len(named) - len(shown))
}

// noteOf is a requests row's note: who asked for it, for an admin alone, and
// nothing else — the names and how many more, else how many people where
// nobody is named; most characters at the most, a name that does not fit
// counted in the more.
func noteOf(askedBy []string, more *int, most int) string {
	n := 0
	if more != nil {
		n = *more
	}
	for names := askedBy; len(names) > 0; names, n = names[:len(names)-1], n+1 {
		note := strings.Join(names, ", ")
		if n > 0 {
			note += fmt.Sprintf(" and %d more", n)
		}
		if utf8.RuneCountInString(note) <= most {
			return note
		}
	}
	switch {
	case n == 0:
		return ""
	case n == 1:
		return "1 person"
	}
	return fmt.Sprintf("%d people", n)
}

// failedReason is why a request failed: one short sentence of acquire's own,
// never a client's or a source's message, which can name a host or a
// release; detailFactMax characters at the most.
func failedReason(v RequestView) string {
	if p := v.Progress; p != nil && p.Movie != nil && p.Movie.State == store.TargetFailed {
		if p.Movie.RetryAt != nil {
			return "The download failed and is tried again."
		}
		return "The download failed and is not retried."
	}
	return "The request failed."
}

// failedWords are the words after a failed request's progress: what comes
// of it, as its value line says it.
func failedWords(v RequestView) string {
	if p := v.Progress; p != nil && p.Movie != nil && p.Movie.State == store.TargetFailed && p.Movie.RetryAt != nil {
		return "tried again later"
	}
	return "an admin decides"
}

// noDot is a fact's value with no middle dot, the mark the apps join a
// page's facts with: a name or a rule's that holds one reads with a dash.
func noDot(s string) string { return strings.ReplaceAll(s, "·", "-") }

// noDots are the values of a list fact, each with no middle dot.
func noDots(items []string) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, noDot(it))
	}
	return out
}

// shareWords is how much of a download is done: "62 %".
func shareWords(done, total int64) string {
	return fmt.Sprintf("%d %%", int(math.Floor(float64(min(done, total))*100/float64(total))))
}

// amountWords is how much is done of how much: "1.4 of 2.2 GB".
func amountWords(done, total int64) string {
	unit, div := byteUnit(total)
	return fmt.Sprintf("%s of %s %s", oneDecimal(float64(min(done, total))/div), oneDecimal(float64(total)/div), unit)
}

// lengthOf is a title's length as a fact says it: a movie's minutes, a
// series' seasons; "" where TMDB gives none.
func lengthOf(kind string, d tmdb.Details) string {
	switch {
	case kind == "movie" && d.Runtime > 0:
		return fmt.Sprintf("%d min", d.Runtime)
	case kind == "series" && d.SeasonCount == 1:
		return "1 season"
	case kind == "series" && d.SeasonCount > 1:
		return fmt.Sprintf("%d seasons", d.SeasonCount)
	}
	return ""
}
