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

// What the apps say once an action is taken. Short lines of acquire's own:
// no title, no data source. A page of discover with nothing to show declares
// no line: the apps write their own heading.
const (
	ToastRequested = "Requested"
	ToastWithdrawn = "Withdrawn"
)

// ActionWords are the toasts, in one list.
var ActionWords = []string{ToastRequested, ToastWithdrawn}

// The question before the withdraw action. The apps' dialog is titled, and
// its confirming button labelled, with the action's own label; none of them
// shows the title the action is about, so the question says it: an attribute
// and the title as its value (the title is data, never changed).
const QuestionRequest = "request"

// QuestionWords are the attributes a question names, in one list.
var QuestionWords = []string{QuestionRequest}

// The words of an error body the apps' routes answer where the data source
// is meant: short fixed terms that never name the source. The status code
// says the rest.
const (
	ErrSourceDown   = "data source did not answer"
	ErrSourceOff    = "data source is off"
	ErrTitleUnknown = "data source does not know the title"
	ErrTitleNoName  = "data source gives the title no name"
	ErrNotATitle    = "not a title"
)

// ErrorWords are the error bodies of the apps' routes, in one list.
var ErrorWords = []string{ErrSourceDown, ErrSourceOff, ErrTitleUnknown, ErrTitleNoName, ErrNotATitle}

// WithdrawQuestion is the declared text of the withdraw action's question:
// its attribute, then the title the answer gives.
const WithdrawQuestion = QuestionRequest + ": {title}"
