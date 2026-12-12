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

// howFar is how far one request is, in plain words; "" for what there is
// nothing to say of.
type howFar struct {
	episodes string // "3 of 10 episodes there"
	done     string // "62 %, 1.4 of 2.2 GB"
	speed    string // "12 MB/s"; "stalled" while the client reports nothing coming in
	left     string // "about 4 minutes left"
	queued   string // a client holding the download in its queue
	why      string // why it failed
}

// note is how far it is on one line, most characters at the most: what
// fits of the episodes, the share done, the speed, the time left, the
// queue and why it failed, in that order, joined by " · " — a part that
// does not fit is left out, never cut.
func (h howFar) note(most int) string {
	return fitParts(most, h.episodes, h.done, h.speed, h.left, h.queued, h.why)
}

// pageDone is the page's fact of how much is there, most characters at the
// most: the episodes, the share done, the queue and why it failed.
func (h howFar) pageDone(most int) string {
	return fitParts(most, h.episodes, h.done, h.queued, h.why)
}

// pageSpeed is the page's fact of the speed and the time left.
func (h howFar) pageSpeed(most int) string {
	return fitParts(most, h.speed, h.left)
}

// fitParts joins the parts that are not "" with " · ", leaving out each
// that would take the line past most characters.
func fitParts(most int, parts ...string) string {
	var out string
	for _, p := range parts {
		if p == "" {
			continue
		}
		next := p
		if out != "" {
			next = out + " · " + p
		}
		if len([]rune(next)) <= most {
			out = next
		}
	}
	return out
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
	var h howFar
	p := v.Progress
	if p != nil && p.Kind == "series" && p.Episodes > 0 && (p.Held > 0 || p.OnTheWay > 0) {
		h.episodes = fmt.Sprintf("%d of %s there", p.Held, count(p.Episodes, "episode", "episodes"))
	}
	switch state := stateOf(v); {
	case state == StateFailed:
		h.why = failedWhy(v)
	case p != nil && p.Kind == "series" && p.Failed > 0:
		h.why = "the last grab of " + count(p.Failed, "episode", "episodes") + " failed"
	}
	if len(running) == 0 {
		return h
	}
	var done, total, speed int64
	sized, downloading, timed := true, 0, true
	var eta int32
	var stale time.Duration // the age of the oldest report that stopped coming
	for _, d := range running {
		if age := now.Sub(d.UpdatedAt); !d.UpdatedAt.IsZero() && age > reportMax {
			stale = max(stale, age)
		}
		done += d.BytesDone
		total += d.BytesTotal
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
	switch {
	case sized && total > 0:
		h.done = doneWords(done, total)
	case done > 0:
		h.done = bytesWords(done) + " done"
	}
	switch {
	case stale > 0:
		// What the client last said of its speed is no speed now.
		h.speed = "no report for " + minutesWords(stale)
	case downloading == 0:
		h.queued = "waiting in the download queue"
	case speed > 0:
		h.speed = speedWords(speed)
		if timed {
			h.left = leftWords(eta)
		}
	default:
		h.speed = "stalled"
	}
	return h
}

// failedWhy is why a request failed, in words of acquire's own: never a
// client's or a source's message, which can name a host or a release.
func failedWhy(v RequestView) string {
	if p := v.Progress; p != nil && p.Movie != nil && p.Movie.State == store.TargetFailed {
		if p.Movie.RetryAt != nil {
			return "the download failed; tried again later"
		}
		return "the download failed; an admin decides"
	}
	return "it failed; an admin decides"
}

// doneWords is how much of a download is done: "62 %, 1.4 of 2.2 GB".
func doneWords(done, total int64) string {
	done = min(done, total)
	pct := int(math.Floor(float64(done) * 100 / float64(total)))
	unit, div := byteUnit(total)
	return fmt.Sprintf("%d %%, %s of %s %s", pct, oneDecimal(float64(done)/div), oneDecimal(float64(total)/div), unit)
}

// bytesWords is a size: "1.4 GB".
func bytesWords(n int64) string {
	unit, div := byteUnit(n)
	return oneDecimal(float64(n)/div) + " " + unit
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

// minutesWords is how long no report came: "3 minutes", "2 hours".
func minutesWords(d time.Duration) string {
	switch m := int(d / time.Minute); {
	case m < 120:
		return fmt.Sprintf("%d minutes", m)
	case m < 48*60:
		return fmt.Sprintf("%d hours", m/60)
	default:
		return fmt.Sprintf("%d days", m/(24*60))
	}
}

// leftWords is the time left: "about 4 minutes left".
func leftWords(sec int32) string {
	s := int(sec)
	switch {
	case s < 60:
		return "less than a minute left"
	case s < 90:
		return "about a minute left"
	case s < 3600:
		return fmt.Sprintf("about %d minutes left", (s+30)/60)
	case s < 5400:
		return "about an hour left"
	case s < 48*3600:
		return fmt.Sprintf("about %d hours left", (s+1800)/3600)
	}
	return fmt.Sprintf("about %d days left", (s+43200)/86400)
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
