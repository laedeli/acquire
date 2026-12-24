package store

import (
	"regexp"
	"strings"
)

// PlainLine is the one place that says what someone who is no admin reads of a
// line acquire keeps — a target's, a request's, a download's, a history
// entry's. Every answer that carries such a line passes it through here, and
// its cause through TargetCause.WithoutText.

// What stands in a line right before another system's own words, in a line no
// rule of the causes reads (ClassifyTarget).
const (
	// IngestFailedLead: a request's file that could not be handed over.
	IngestFailedLead = "ingest failed: "
	// DownloadUnreadLead: a request's download, a part of which can't be read.
	DownloadUnreadLead = "the download could not be read: "
	// NotTakenOverLead: what the catalog did not take over of a hand-over.
	NotTakenOverLead = "; not taken over: "
	// FoundNotGrabbedLead: a target's search note, why what it found waits.
	FoundNotGrabbedLead = "found; not grabbed yet: "
)

// othersWordsAfter are those, and the ones other lines use.
var othersWordsAfter = []string{
	IngestFailedLead, DownloadUnreadLead, NotTakenOverLead,
	"grab failed: ",
	"the finished download could not be queued for import: ",
	"copied and handed over, not released: ",
}

// plainWords are the lines that name an item of the catalog, a place in the
// arrivals, or a file with what was said of it: their cause in plain words.
var plainWords = map[TargetCode]string{
	CauseFileRefused:    "file refused",
	CauseFileNameTaken:  "file name taken",
	CauseFileNotTakenIn: "file not taken in",
	CausePackaging:      "in the library; being packaged",
	CauseInLibrary:      "in the library",
}

// plainStarts are the same by how a line starts: one cut short by its writer
// may have no code, and a history entry starts with its item.
var plainStarts = []struct{ start, words string }{
	{"the catalog refused ", plainWords[CauseFileRefused]},
	{"another file lies in the arrivals ", plainWords[CauseFileNameTaken]},
	{"in the library as item ", plainWords[CauseInLibrary]},
	{"the library holds it already, as item ", plainWords[CauseInLibrary]},
	{"held as item ", plainWords[CauseInLibrary]},
	{"item ", ""},
}

var (
	// failuresText is what a failure is wrapped in once it came again
	// (leftForHumanText, wantedAgainText), kept in front of the plain words.
	failuresText = regexp.MustCompile(`(?s)^(failed \d+ times, not tried again on its own: |failed \d+ times?; wanted again, its failed releases blocked — )(.*)$`)
	// fileOfItemText is what the entry of a replacement's grab names it by.
	fileOfItemText = regexp.MustCompile(`the file of item \S+, `)
)

// lineParts stands between what a request's line says of its approval and what
// it says of its title.
const lineParts = " · "

// PlainLine is a line of acquire's as someone who is no admin reads it: without
// what another system said in it — the catalog's answer, a client's, the file
// system's, with the items and the paths they name —, which is an admin's to
// see alone, and without the arrivals.
func PlainLine(line string) string {
	if m := failuresText.FindStringSubmatch(line); m != nil {
		return m[1] + PlainLine(m[2])
	}
	if why, ok := strings.CutPrefix(line, FoundNotGrabbedLead); ok {
		// the reasons are those of a grab not made
		own, ok := strings.CutPrefix(PlainLine(notGrabbedNow+why), notGrabbedNow)
		if !ok {
			return strings.TrimRight(FoundNotGrabbedLead, ": ")
		}
		return FoundNotGrabbedLead + own
	}
	if c := ClassifyTarget(line); c != nil {
		if words, ok := plainWords[c.Code]; ok {
			return words
		}
		if at := strings.Index(line, c.Text); c.Text != "" && at >= 0 {
			return strings.TrimRight(line[:at], ":( ")
		}
		return line
	}
	for _, p := range plainStarts {
		if strings.HasPrefix(line, p.start) {
			return p.words
		}
	}
	for _, lead := range othersWordsAfter {
		at := strings.Index(line, lead)
		switch {
		case at < 0:
		case lead == NotTakenOverLead:
			return line[:at] // the file is in all the same
		default:
			return strings.TrimRight(line[:at+len(lead)], ": ")
		}
	}
	if first, rest, ok := strings.Cut(line, lineParts); ok {
		return first + lineParts + PlainLine(rest)
	}
	return fileOfItemText.ReplaceAllString(line, "the file of ")
}

// PlainSearchNote is what a target's last search said (search_detail) as
// someone who is no admin reads it: a PlainLine, and of a search that failed,
// whose note is the error alone, that it did.
func PlainSearchNote(outcome, note string) string {
	if outcome == SearchError && note != "" {
		return "search failed"
	}
	return PlainLine(note)
}
