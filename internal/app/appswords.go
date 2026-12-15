package app

// The words acquire gives the apps beside a request's states (laedeli/acquire#57):
// each in one place, none a sentence, none with a count or a time inside.
// A count stands in its own field of the answer (progress.failed, more) and a
// time in its own (progress.lastReport).

// The terms of a progress's words, after its numbers: why a download waits,
// that some episodes of a series failed. The two words of a failed request's
// retry (retryWords) are terms of the same list.
const (
	WordStalled    = "stalled"     // the client reports no speed
	WordQueued     = "queued"      // the client holds the download in its queue
	WordNoReport   = "no report"   // the client's last report is old; its time is progress.lastReport
	WordSomeFailed = "some failed" // episodes of a series failed; how many is progress.failed
)

// ProgressWords is the whole list a progress's words is one of.
var ProgressWords = []string{WordStalled, WordQueued, WordNoReport, WordSomeFailed, retryingWord, notRetriedWord}

// What the apps say once an action is taken, and what a page of rows says
// while it has none. Short lines of acquire's own: no title, no data source.
const (
	ToastRequested = "Requested"
	ToastWithdrawn = "Withdrawn"
	DiscoverEmpty  = "nothing here yet"
)

// ActionWords are the toasts and the empty line, in one list.
var ActionWords = []string{ToastRequested, ToastWithdrawn, DiscoverEmpty}
