package httpapi

import (
	"net/http"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/config"
)

// What acquire adds to the apps people watch in: the section extends.chino
// of its descriptor of version 2 (chapter 19 of the platform's
// specification, 19.3; "Extending the apps" in the platform's docs). It is
// data. Each contribution names a slot, the place an app draws it; the
// values the slot hands over for it; a read at acquire, a route of apps.go;
// and how the answer is shown, in one of the templates the apps draw.
// portal-api holds the section to the rules and limits of schema 1 at
// install, an admin approves what it adds, and portal-api makes the reads
// and the action it declares, with a pass, for the person who asks.
//
//	find        search.group   cards   titles TMDB finds for the words typed that the library doesn't hold
//	this-title  title.section  facts   the request for a library title: its facts, one value each
//	similar     title.section  cards   the titles alike that the library doesn't hold
//	discover    page           rows    trending this week, new releases, coming soon
//	requests    page           list    the person's own requests with their state, and a progress while
//	                                   one is on its way; an admin's are everyone's
//	title       detail         detail  one title: its facts, its state, the same progress, the action
//	                                   request, the titles alike
//
// Every word here is acquire's own, and the apps show it as written:
// headings, badges, statuses, labels and the toast. The descriptor of
// version 1 stays as it was, for a platform that knows no other.

type appsSection struct {
	Schema        int            `json:"schema"`
	Pictures      string         `json:"pictures,omitempty"`
	Contributions []contribution `json:"contributions"`
}

type contribution struct {
	Key    string      `json:"key"`
	Slot   string      `json:"slot"`
	Title  string      `json:"title,omitempty"`
	Icon   string      `json:"icon,omitempty"`
	Role   string      `json:"role,omitempty"`
	Params []appsValue `json:"params,omitempty"`
	Read   *appsRead   `json:"read,omitempty"`
	Show   appsShow    `json:"show"`
	Ord    int         `json:"ord,omitempty"`
}

// appsValue is a value a read or an action takes: from what the slot hands
// over, or from the card or the row that opened a page.
type appsValue struct {
	Name   string            `json:"name"`
	In     string            `json:"in,omitempty"`
	Type   string            `json:"type,omitempty"`
	From   string            `json:"from,omitempty"`
	Values map[string]string `json:"values,omitempty"`
}

type appsRead struct {
	Path string `json:"path"`
}

// appsShow maps a read's answer onto a template's fields. A template has the
// fields 19.6 gives it; the others are left empty.
type appsShow struct {
	Template string           `json:"template"`
	Items    string           `json:"items,omitempty"`
	When     *appsWhen        `json:"when,omitempty"`
	Card     *appsCard        `json:"card,omitempty"`
	Facts    []appsFact       `json:"facts,omitempty"`
	Rows     []appsRow        `json:"rows,omitempty"`
	Row      *appsItem        `json:"row,omitempty"`
	Empty    string           `json:"empty,omitempty"`
	Title    string           `json:"title,omitempty"`
	Picture  string           `json:"picture,omitempty"`
	Text     string           `json:"text,omitempty"`
	Status   *appsStatus      `json:"status,omitempty"`
	Progress *appsProgress    `json:"progress,omitempty"`
	Actions  []appsAction     `json:"actions,omitempty"`
	Sections []appsCardsGroup `json:"sections,omitempty"`
}

type appsWhen struct {
	Path string `json:"path"`
	Is   []any  `json:"is,omitempty"`
	Set  *bool  `json:"set,omitempty"`
}

type appsCard struct {
	Title   string     `json:"title,omitempty"`
	Line    string     `json:"line,omitempty"`
	Picture string     `json:"picture,omitempty"`
	Badge   *appsBadge `json:"badge,omitempty"`
	Open    *appsOpen  `json:"open,omitempty"`
}

type appsBadge struct {
	Text   string            `json:"text"`
	Values map[string]string `json:"values,omitempty"`
	Tones  map[string]string `json:"tones,omitempty"`
}

type appsStatus struct {
	Text   string            `json:"text"`
	Values map[string]string `json:"values,omitempty"`
	States map[string]string `json:"states,omitempty"`
}

type appsFact struct {
	Label  string            `json:"label"`
	Text   string            `json:"text,omitempty"`
	Time   string            `json:"time,omitempty"`
	Values map[string]string `json:"values,omitempty"`
	When   *appsWhen         `json:"when,omitempty"`
}

type appsRow struct {
	Title string    `json:"title"`
	Read  *appsRead `json:"read,omitempty"`
	Items string    `json:"items,omitempty"`
	Card  *appsCard `json:"card"`
}

type appsItem struct {
	Title    string        `json:"title"`
	Line     string        `json:"line,omitempty"`
	Picture  string        `json:"picture,omitempty"`
	Note     string        `json:"note,omitempty"`
	Status   *appsStatus   `json:"status,omitempty"`
	Time     string        `json:"time,omitempty"`
	Progress *appsProgress `json:"progress,omitempty"`
	Open     *appsOpen     `json:"open,omitempty"`
	Actions  []appsAction  `json:"actions,omitempty"`
	// More is the path to how many more people asked for it (an admin's
	// answer alone has one).
	More string `json:"more,omitempty"`
}

// appsProgress is how far something on its way is, on a list's row or a page
// for one thing (19.C21, 19.6): the paths in the answer to its numbers,
// acquire's words after them, its state and where it shows. A portal from
// before 19.C21 knows no progress, and leaves it out as a field its template
// doesn't have.
type appsProgress struct {
	Share    string             `json:"share,omitempty"`
	Done     string             `json:"done,omitempty"`
	Total    string             `json:"total,omitempty"`
	Episodes *appsEpisodes      `json:"episodes,omitempty"`
	Speed    string             `json:"speed,omitempty"`
	Left     string             `json:"left,omitempty"`
	Text     string             `json:"text,omitempty"`
	State    *appsProgressState `json:"state,omitempty"`
	When     *appsWhen          `json:"when,omitempty"`
	// Failed is the path to how many of the episodes read failed, LastReport
	// the path to when the client last reported: the portal passes them on
	// beside a progress that says something else (19.C21).
	Failed     string `json:"failed,omitempty"`
	LastReport string `json:"lastReport,omitempty"`
}

type appsEpisodes struct {
	Done string `json:"done"`
	Of   string `json:"of"`
}

type appsProgressState struct {
	Text   string            `json:"text"`
	States map[string]string `json:"states"`
}

// progressStates map the steps of a request's progress (app.Progress*) to a
// progress's states.
var progressStates = map[string]string{
	app.ProgressComing: "active", app.ProgressWaiting: "waiting", app.ProgressFailed: "failed",
}

// appsCardsGroup is a section of cards on a page for one thing.
type appsCardsGroup struct {
	Title string    `json:"title"`
	Items string    `json:"items"`
	When  *appsWhen `json:"when,omitempty"`
	Card  *appsCard `json:"card"`
}

// appsOpen is what a card or a row opens: a library title by the catalog's
// id, else a page for one thing of acquire's with every value it takes.
type appsOpen struct {
	Key  string            `json:"key,omitempty"`
	With map[string]string `json:"with,omitempty"`
	Item string            `json:"item,omitempty"`
	Else *appsOpen         `json:"else,omitempty"`
}

type appsAction struct {
	Key     string            `json:"key"`
	Label   string            `json:"label"`
	When    *appsWhen         `json:"when,omitempty"`
	Danger  bool              `json:"danger,omitempty"`
	Params  []appsValue       `json:"params"`
	With    map[string]string `json:"with"`
	Call    appsCall          `json:"call"`
	Confirm *appsConfirm      `json:"confirm,omitempty"`
	Done    *appsDone         `json:"done,omitempty"`
}

type appsCall struct {
	Method string         `json:"method"`
	Path   string         `json:"path"`
	Body   map[string]any `json:"body,omitempty"`
}

type appsConfirm struct {
	Text string `json:"text"`
}

type appsDone struct {
	Toast string `json:"toast"`
}

// How a title's state reads (app.State*): one word for each, the same on a
// card's badge (12 characters at the most), in a status and in a fact, as
// the console says them (laedeli/acquire#50); a badge in the design
// system's tones, a status in its states.
var (
	stateWords = map[string]string{
		app.StateHeld: "in library", app.StateAwaiting: "requested", app.StateAsked: "searching",
		app.StateComing: "on the way", app.StatePreparing: "preparing", app.StateFailed: "failed", app.StateDeclined: "declined",
	}
	stateTones = map[string]string{
		app.StateHeld: "green", app.StateAwaiting: "blue", app.StateAsked: "blue",
		app.StateComing: "blue", app.StatePreparing: "blue", app.StateFailed: "amber", app.StateDeclined: "amber",
	}
	stateStates = map[string]string{
		app.StateHeld: "success", app.StateAwaiting: "neutral", app.StateAsked: "information",
		app.StateComing: "information", app.StatePreparing: "information", app.StateFailed: "error", app.StateDeclined: "warning",
	}
	// titleKinds are the kinds a title's page takes, each sent as it is
	// given: no other opens it.
	titleKinds = map[string]string{"movie": "movie", "series": "series"}
)

// The routes the section names (apps.go).
const (
	appsFindPath     = "/api/apps/find"
	appsLibraryPath  = "/api/apps/library/{kind}/{tmdb}"
	appsDiscoverPath = "/api/apps/discover/"
	appsRequestsPath = "/api/apps/requests"
	appsTitlePath    = "/api/apps/titles/{kind}/{tmdb}"
	appsWithdrawPath = "/api/apps/requests/withdraw"
)

// appsSectionDoc is extends.chino as acquire declares it.
//
// A page's icon is a name of the portal's palette, which is also a lucide
// name (19.3.1), and neither is a mark the apps use for something of their
// own: a globe for discover, a list for the requests.
func appsSectionDoc() *appsSection {
	// A card or a row of a title opens the app's own title page where the
	// library holds it, and acquire's page of it otherwise.
	opens := func() *appsOpen {
		return &appsOpen{Item: "{libraryId}",
			Else: &appsOpen{Key: "title", With: map[string]string{"kind": "{kind}", "tmdb": "{tmdb}"}}}
	}
	card := func() *appsCard {
		return &appsCard{Title: "{title}", Line: "{line}", Picture: "{poster}",
			Badge: &appsBadge{Text: "{state}", Values: stateWords, Tones: stateTones}, Open: opens()}
	}
	status := func() *appsStatus {
		return &appsStatus{Text: "{state}", Values: stateWords, States: stateStates}
	}
	notHeld := func() *appsWhen { return &appsWhen{Path: "held", Is: []any{false}} }
	// A page's facts (19.5.4): bare values on one line, so only those that
	// explain themselves without a name, the title's own.
	pageFacts := func() []appsFact {
		return []appsFact{
			{Label: "kind", Text: "{kind}"},
			{Label: "year", Text: "{year}"},
			{Label: "length", Text: "{length}"},
			{Label: "genres", Text: "{genres}"}}
	}
	// A library title's section is the request there is for it, and only
	// while there is one: its six facts (19.3.5), each left out while the
	// answer gives it no value or the state is not one it belongs to.
	// Whatever the app draws of the title itself, it draws alone.
	inState := func(states ...string) *appsWhen {
		is := make([]any, 0, len(states))
		for _, s := range states {
			is = append(is, s)
		}
		return &appsWhen{Path: "requested", Is: is}
	}
	sectionFacts := func() []appsFact {
		counting := []string{app.StateAsked, app.StateComing, app.StatePreparing}
		return []appsFact{
			{Label: "status", Text: "{requested}", Values: stateWords},
			{Label: "episodes", Text: "{episodes}", When: inState(counting...)},
			{Label: "held", Text: "{heldEpisodes}", When: inState(counting...)},
			{Label: "time left", Text: "{timeLeft}", When: inState(app.StateComing)},
			{Label: "reason", Text: "{reason}", When: inState(app.StateFailed)},
			{Label: "asked by", Text: "{askedBy}"}}
	}
	// How far a request on its way is (app.AppsProgress): shown while the
	// answer gives one.
	progress := func() *appsProgress {
		yes := true
		return &appsProgress{Share: "progress.share", Done: "progress.done", Total: "progress.total",
			Episodes: &appsEpisodes{Done: "progress.episodes", Of: "progress.of"},
			Speed:    "progress.speed", Left: "progress.left",
			Failed: "progress.failed", LastReport: "progress.lastReport", Text: "{progress.words}",
			State: &appsProgressState{Text: "{progress.step}", States: progressStates},
			When:  &appsWhen{Path: "progress", Set: &yes}}
	}
	ofTitle := func() []appsValue {
		return []appsValue{
			{Name: "kind", In: "path", From: "title.kind"},
			{Name: "tmdb", In: "path", Type: "int", From: "title.tmdb"}}
	}
	request := appsAction{Key: "request", Label: "request", When: &appsWhen{Path: "canAsk", Is: []any{true}},
		Params: []appsValue{{Name: "kind", In: "body", Values: titleKinds}, {Name: "tmdb", In: "body", Type: "int"}},
		With:   map[string]string{"kind": "{kind}", "tmdb": "{tmdb}"},
		Call:   appsCall{Method: "POST", Path: appsRequestsPath, Body: map[string]any{"kind": "{kind}", "tmdb": "{tmdb}"}},
		Done:   &appsDone{Toast: app.ToastRequested}}
	// Taking back one's own ask (app.AppsWithdraw): offered where the person
	// asked for the title, asked first, as it takes something away.
	withdraw := appsAction{Key: "withdraw", Label: "withdraw", When: &appsWhen{Path: "canWithdraw", Is: []any{true}}, Danger: true,
		Params:  []appsValue{{Name: "kind", In: "body", Values: titleKinds}, {Name: "tmdb", In: "body", Type: "int"}},
		With:    map[string]string{"kind": "{kind}", "tmdb": "{tmdb}"},
		Call:    appsCall{Method: "POST", Path: appsWithdrawPath, Body: map[string]any{"kind": "{kind}", "tmdb": "{tmdb}"}},
		Confirm: &appsConfirm{Text: "Take back your request for {title}?"},
		Done:    &appsDone{Toast: app.ToastWithdrawn}}

	return &appsSection{Schema: 1, Pictures: app.AppsPictures, Contributions: []contribution{
		{Key: "find", Slot: "search.group", Title: "not in the library",
			Params: []appsValue{{Name: "q", In: "query", From: "search.words"}},
			Read:   &appsRead{Path: appsFindPath},
			Show:   appsShow{Template: "cards", Items: "titles", When: notHeld(), Card: card()}},
		{Key: "this-title", Slot: "title.section", Title: "this title", Ord: 10,
			Params: ofTitle(), Read: &appsRead{Path: appsLibraryPath},
			Show: appsShow{Template: "facts", Facts: sectionFacts()}},
		{Key: "similar", Slot: "title.section", Title: "similar, not in the library", Ord: 20,
			Params: ofTitle(), Read: &appsRead{Path: appsLibraryPath},
			Show: appsShow{Template: "cards", Items: "similar", When: notHeld(), Card: card()}},
		{Key: "discover", Slot: "page", Title: "discover", Icon: "globe", Ord: 10,
			Show: appsShow{Template: "rows", Rows: []appsRow{
				{Title: "trending this week", Read: &appsRead{Path: appsDiscoverPath + app.ListTrending}, Items: "titles", Card: card()},
				{Title: "new releases", Read: &appsRead{Path: appsDiscoverPath + app.ListNew}, Items: "titles", Card: card()},
				{Title: "coming soon", Read: &appsRead{Path: appsDiscoverPath + app.ListSoon}, Items: "titles", Card: card()}}}},
		{Key: "requests", Slot: "page", Title: "requests", Icon: "list-video", Ord: 20,
			Read: &appsRead{Path: appsRequestsPath},
			Show: appsShow{Template: "list", Items: "requests",
				Empty: "A title you ask for on its page is listed here.",
				Row: &appsItem{Title: "{title}", Line: "{line}", Picture: "{poster}", Note: "{note}",
					Status: status(), Time: "{askedAt}", Progress: progress(), More: "more", Open: opens()}}},
		{Key: "title", Slot: "detail",
			Params: []appsValue{
				{Name: "kind", In: "path", Values: titleKinds},
				{Name: "tmdb", In: "path", Type: "int"}},
			Read: &appsRead{Path: appsTitlePath},
			Show: appsShow{Template: "detail", Title: "{title}", Picture: "{poster}",
				Facts: pageFacts(),
				Text:  "{about}", Status: status(), Progress: progress(), Actions: []appsAction{request, withdraw},
				Sections: []appsCardsGroup{{Title: "similar", Items: "similar", Card: card()}}}},
	}}
}

// capabilityV2 is the descriptor of version 2: version 1's, the version, and
// what acquire adds to the apps.
type capabilityV2 struct {
	CapabilityVersion int `json:"capabilityVersion"`
	capability
	Extends capExtends `json:"extends"`
}

type capExtends struct {
	Chino *appsSection `json:"chino"`
}

func capabilityDocV2(cfg config.Config) capabilityV2 {
	return capabilityV2{CapabilityVersion: 2, capability: capabilityDoc(cfg), Extends: capExtends{Chino: appsSectionDoc()}}
}

// capabilityV2Handler serves the descriptor of version 2, beside version
// 1's and never in its place: a platform that knows version 1 alone reads
// that one, and never sees what acquire adds to the apps. Unauthenticated,
// as version 1's.
func (s *Server) capabilityV2Handler(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, capabilityDocV2(s.cfg))
}
