package app

import (
	"context"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// How far a request is, in the apps (laedeli/acquire#23): its step, as its
// state says it (stateOf), and for one on its way what its download client
// reports of the download at that moment — how much is done, the speed and
// the time left —, for a series how many of its episodes the library holds,
// and for one that failed, why. A number a client does not report is left
// out, never guessed: a total size not reported leaves out the share done,
// a time left not reported is not worked out from the speed.
//
// What the download clients report, through the download gateway, differs:
// the client for torrents reports the bytes done and the size, the speed and
// the time left (none where it says it can't tell); the client for usenet
// the bytes done, the size and the speed, and the gateway works out the time
// left from what remains and that speed while it is above nothing; the
// client for direct links the bytes done, the size and the speed, summed over
// its links, and no time left; one adapter reports nothing yet.

// howFar is how far one request is: the words after its progress's
// numbers, each "" where there is nothing to say, and the progress itself,
// in numbers (19.C21); nil where nothing is on its way, or nothing of it is
// known. The facts of a title say the same one value each (facts.go).
type howFar struct {
	waiting  string // why the download waits: no report for a while, stalled
	queued   string // a client holding the download in its queue
	why      string // what comes of a request that failed, or of a series' episodes that did
	progress *AppsProgress
}

// The steps of a request's progress, as the answer gives them; the section
// maps each to a progress's state (19.6).
const (
	ProgressComing  = "coming"
	ProgressWaiting = "waiting"
	ProgressFailed  = "failed"
)

// progressWordsMax is the most characters of a progress's text (19.3.5).
const progressWordsMax = 40

// AppsProgress is how far a request on its way is, in numbers, as the apps
// draw it (19.C21, 19.6): only the numbers acquire knows, every other one
// left out, never guessed. Step is coming, waiting (the download stalls,
// sits in a client's queue, or no report came) or failed; Share how much is
// done, 0 to 100; Done and Total the bytes done and in all; Episodes and Of
// the episodes of a series the library holds, of those asked for; Speed the
// bytes a second and Left the seconds still to go, while it is coming alone;
// Words one term of ProgressWords after the numbers; Failed how many of a
// series' episodes failed (a count of 0 is 0), LastReport when the client
// last reported, while Words says no report (laedeli/acquire#57).
type AppsProgress struct {
	Step       string   `json:"step"`
	Share      *float64 `json:"share,omitempty"`
	Done       *int64   `json:"done,omitempty"`
	Total      *int64   `json:"total,omitempty"`
	Episodes   *int     `json:"episodes,omitempty"`
	Of         *int     `json:"of,omitempty"`
	Failed     *int     `json:"failed,omitempty"`
	Speed      *int64   `json:"speed,omitempty"`
	Left       *int64   `json:"left,omitempty"`
	Words      string   `json:"words,omitempty"`
	LastReport string   `json:"lastReport,omitempty"`
}

// refTo is a pointer to v, for a number the answer gives.
func refTo[T any](v T) *T { return &v }

// known reports whether a progress says anything: a progress with no number
// and no words is none (19.6).
func (p *AppsProgress) known() bool {
	return p != nil && (p.Share != nil || p.Done != nil || p.Total != nil || p.Episodes != nil || p.Speed != nil ||
		p.Left != nil || p.Words != "")
}

// reportMax is how old a client's last report may be for its speed and its
// time left to count: the gateway asks each client every five seconds and
// reports each download it asked of, so a report two minutes old is one
// that stopped coming. Older, the share done stays — it was done —, and in
// place of the speed and the time left the page says how long no report
// came.
const reportMax = 2 * time.Minute

// howFarOf is how far request v is at now, with the downloads under way for
// its title (store.RunningDownloadsOf).
func howFarOf(v RequestView, running []store.Download, now time.Time) howFar {
	h := howFarWords(v, running, now)
	h.progress = progressOf(v, running, now, h)
	return h
}

// howFarWords are the words after request v's progress at now.
func howFarWords(v RequestView, running []store.Download, now time.Time) howFar {
	var h howFar
	p := v.Progress
	switch state := stateOf(v); {
	case state == StateFailed:
		h.why = failedReason(v)
	case p != nil && p.Kind == "series" && p.Failed > 0:
		h.why = WordSomeFailed
	}
	if len(running) == 0 {
		return h
	}
	d := downloadsNow(running, now)
	switch {
	case !d.staleSince.IsZero():
		// What the client last said of its speed is no speed now; the time
		// of its last report is progress.lastReport.
		h.waiting = WordNoReport
	case d.downloading == 0:
		h.queued = WordQueued
	case d.speed <= 0:
		h.waiting = WordStalled
	}
	return h
}

// progressOf is request v's progress in numbers at now, h its words: for
// one on its way, or failed, the numbers its downloads under way report and,
// of a series, the episodes the library holds of those asked for; nil for
// any other, and for one of which nothing is known. A share is given only
// where it is known: of the bytes, where every download reports its size;
// of a series, of its episodes. The speed and the time left only while it
// is coming, from a report that is not stale; a time left only where every
// download reports one.
func progressOf(v RequestView, running []store.Download, now time.Time, h howFar) *AppsProgress {
	state := stateOf(v)
	if state != StateComing && state != StateFailed {
		return nil
	}
	out := &AppsProgress{Step: ProgressComing}
	p := v.Progress
	series := p != nil && p.Kind == "series"
	if series && (p.EpisodesRead || p.Episodes > 0) {
		out.Failed = refTo(p.Failed)
	}
	if series && p.Episodes > 0 && (p.Held > 0 || p.OnTheWay > 0) {
		// The count as the share is: never more than those asked for.
		held := min(p.Held, p.Episodes)
		out.Episodes, out.Of = refTo(held), refTo(p.Episodes)
		out.Share = refTo(math.Floor(float64(held) * 100 / float64(p.Episodes)))
	}
	var done, total, speed int64
	sized, downloading, timed, stale := len(running) > 0, 0, true, false
	var eta int32
	for _, d := range running {
		if !d.UpdatedAt.IsZero() && now.Sub(d.UpdatedAt) > reportMax {
			stale = true
		}
		done += max(d.BytesDone, 0)
		total += max(d.BytesTotal, 0)
		if d.BytesTotal <= 0 {
			sized = false
		}
		if d.State != "downloading" {
			continue
		}
		downloading++
		speed += max(d.SpeedBps, 0)
		if d.EtaSec == nil || *d.EtaSec <= 0 {
			timed = false
		} else {
			eta = max(eta, *d.EtaSec)
		}
	}
	if !series && (done > 0 || sized && total > 0) {
		// Of a series the episodes take the size's place (19.6).
		out.Done = refTo(done)
		if sized && total > 0 {
			out.Total = refTo(total)
			out.Share = refTo(math.Floor(float64(min(done, total)) * 100 / float64(total)))
		}
	}
	switch {
	case state == StateFailed:
		out.Step, out.Words = ProgressFailed, plainText(h.why, progressWordsMax)
	case len(running) == 0:
		// Nothing reported of the download yet: no speed, no time left.
	case stale:
		out.Step, out.Words = ProgressWaiting, plainText(h.waiting, progressWordsMax)
		out.LastReport = rfc3339(downloadsNow(running, now).staleSince)
	case downloading == 0:
		out.Step, out.Words = ProgressWaiting, plainText(h.queued, progressWordsMax)
	case speed <= 0:
		out.Step, out.Words = ProgressWaiting, plainText(h.waiting, progressWordsMax)
	default:
		out.Speed = refTo(speed)
		if timed && downloading == len(running) {
			// A download still queued has a time of its own to come: the
			// running ones' time left would be a guess of the whole.
			out.Left = refTo(int64(eta))
		}
	}
	if out.Step == ProgressComing && h.why != "" {
		// A series some of whose episodes' grabs failed says so.
		out.Words = plainText(h.why, progressWordsMax)
	}
	if !out.known() {
		return nil
	}
	return out
}

// speedWords is a speed: "12 MB/s".
func speedWords(bps int64) string {
	unit, div := byteUnit(bps)
	return oneDecimal(float64(bps)/div) + " " + unit + "/s"
}

// byteUnit is the unit a size is written in, in powers of a thousand, and
// how many bytes it holds.
func byteUnit(n int64) (string, float64) {
	switch {
	case n >= 1e12:
		return "TB", 1e12
	case n >= 1e9:
		return "GB", 1e9
	case n >= 1e6:
		return "MB", 1e6
	case n >= 1e3:
		return "kB", 1e3
	}
	return "B", 1
}

// oneDecimal is a number rounded to one decimal under ten, and to none from
// ten on: "1.4", "12", "850".
func oneDecimal(x float64) string {
	if r := math.Round(x*10) / 10; r < 10 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", r), ".0")
	}
	return fmt.Sprintf("%.0f", math.Round(x))
}

// leftWords is the time left, rounded: "4 min", "3 h", "2 days"; a minute
// at the least.
func leftWords(sec int32) string {
	s := int(sec)
	switch {
	case s < 3600:
		return fmt.Sprintf("%d min", max(1, (s+30)/60))
	case s < 48*3600:
		return fmt.Sprintf("%d h", (s+1800)/3600)
	}
	return fmt.Sprintf("%d days", (s+43200)/86400)
}

// runningOf are the downloads under way for the titles the requests named
// follow, by title id; none where the store can't say.
func (s *Service) runningOf(ctx context.Context, views ...RequestView) map[string][]store.Download {
	var ids []string
	for _, v := range views {
		if v.TitleID != "" {
			ids = append(ids, v.TitleID)
		}
	}
	if s.st == nil || len(ids) == 0 {
		return map[string][]store.Download{}
	}
	out, err := s.st.RunningDownloadsOf(ctx, ids)
	if err != nil {
		log.Printf("acquire: the downloads under way of the requests the apps show: %v", err)
		return map[string][]store.Download{}
	}
	return out
}
