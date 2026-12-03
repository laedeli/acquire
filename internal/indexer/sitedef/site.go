package sitedef

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/net/publicsuffix"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"

	"github.com/laedeli/acquire/internal/endpoint"
	"github.com/laedeli/acquire/internal/indexer"
)

// Response size caps: a page of results is well under a megabyte, a release
// file at most what acquire takes of one.
const (
	maxPageBytes     = 2 << 20
	maxDownloadBytes = 50 << 20
)

// DefaultMinInterval is the least time between two requests to one site,
// whatever the definition's requestDelay says.
const DefaultMinInterval = time.Second

// Config is one source's definition, ready to run.
type Config struct {
	Definition *Definition
	// Settings are the source's values by setting name, secrets opened. A
	// checkbox is "true" or "false"; a setting not given takes its default.
	Settings map[string]string
	// Link is the one of the definition's links the source uses.
	Link string
	// HTTP is the client whose transport and redirect rules every request
	// goes through: acquire's address policy at dial time.
	HTTP *http.Client
	// Check is the address policy for a URL before it is asked; nil allows
	// every http and https address.
	Check func(raw string) error
	// UserAgent names acquire to the site, unless the definition's own
	// headers name something else.
	UserAgent string
	// MinInterval is the least time between two requests to one site;
	// DefaultMinInterval when zero.
	MinInterval time.Duration
	// Now is the clock strikes are told by; time.Now when nil.
	Now func() time.Time
}

// Site is one source's definition with its session: the cookies of a login
// live here, in memory, as long as the source is not changed.
type Site struct {
	def      *Definition
	config   map[string]string
	link     *url.URL
	client   *http.Client
	check    func(string) error
	ua       string
	interval time.Duration
	enc      encoding.Encoding
	secrets  []string
	// secretNames are the definition's secret settings by name;
	// secretLinks is set when a release's link is built from one (its
	// download field), secretBlock when the download block's requests are.
	secretNames map[string]bool
	secretLinks bool
	secretBlock bool

	// loginLock is held by the one login under way: a channel, so a
	// request that waits for it still watches its context. mu guards the
	// session's state.
	loginLock chan struct{}
	mu        sync.Mutex
	loggedIn  bool
	gen       int // the session's number: one more for every login
	// loginFails counts the logins in a row the site refused, firstStrike
	// is when the first of them was; now is the clock.
	loginFails  int
	firstStrike time.Time
	now         func() time.Time
}

// NewSite prepares a source's definition to run. It sends nothing.
func NewSite(c Config) (*Site, error) {
	if c.Definition == nil {
		return nil, errors.New("no definition")
	}
	link, err := url.Parse(strings.TrimSpace(c.Link))
	if err != nil || (link.Scheme != "http" && link.Scheme != "https") || link.Host == "" {
		return nil, fmt.Errorf("the link %q is not an http or https address", c.Link)
	}
	if !strings.HasSuffix(link.Path, "/") {
		link.Path += "/"
	}
	// The public suffix list keeps a site from setting a cookie for every
	// site under the same suffix (co.uk, say), which another source's site
	// would then be sent.
	jar, _ := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	base := c.HTTP
	if base == nil {
		base = &http.Client{Timeout: 60 * time.Second}
	}
	s := &Site{
		def: c.Definition, link: link, check: c.Check, ua: c.UserAgent,
		interval: c.MinInterval, loginLock: make(chan struct{}, 1), now: c.Now,
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.ua == "" {
		s.ua = "acquire"
	}
	if s.interval <= 0 {
		s.interval = DefaultMinInterval
	}
	if d := time.Duration(c.Definition.RequestDelay * float64(time.Second)); d > s.interval {
		s.interval = d
	}
	s.enc = siteEncoding(c.Definition.Encoding)
	s.config, s.secrets = settingValues(c.Definition, c.Settings)
	s.config["sitelink"] = link.String()
	s.secretNames = map[string]bool{}
	for _, st := range c.Definition.Settings {
		if IsSecret(st) {
			s.secretNames[st.Name] = true
		}
	}
	s.secretLinks = s.secretFields()["download"]
	s.secretBlock = s.secretDownloadBlock()
	s.client = &http.Client{
		Transport: base.Transport,
		Jar:       jar,
		Timeout:   base.Timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			rq, _ := req.Context().Value(requestKey{}).(requestInfo)
			if !rq.follow {
				return http.ErrUseLastResponse
			}
			if err := s.redirectAllowed(req, rq); err != nil {
				return err
			}
			if base.CheckRedirect != nil {
				return base.CheckRedirect(req, via)
			}
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
	return s, nil
}

// Definition is the site's definition.
func (s *Site) Definition() *Definition { return s.def }

// Link is the address the site is asked at.
func (s *Site) Link() string { return s.link.String() }

// settingValues are the values templates read as .Config: each setting's, or
// its default; a checkbox is "True" or "" — a template tests it as true or
// not. Secrets are the values of the settings that are secret, to be cut out
// of anything shown.
func settingValues(d *Definition, given map[string]string) (map[string]string, []string) {
	out := map[string]string{}
	var secrets []string
	for _, st := range d.Settings {
		v, ok := given[st.Name]
		if !ok {
			v = st.Default.Value
			if st.Type == "select" && !st.Default.Set && len(st.Options) > 0 {
				v = st.Options[0].Key
			}
		}
		if st.Type == "checkbox" {
			if b, err := strconv.ParseBool(strings.TrimSpace(v)); err == nil && b {
				v = "True"
			} else {
				v = ""
			}
		}
		out[st.Name] = v
		if IsSecret(st) && len(v) >= 4 {
			secrets = append(secrets, v)
		}
	}
	for k, v := range given {
		if _, ok := out[k]; !ok {
			out[k] = v
		}
	}
	// The longest first, so a secret that holds another is cut whole.
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	return out, secrets
}

// Redact cuts every secret setting's value out of s.
func (s *Site) Redact(text string) string {
	for _, sec := range s.secrets {
		if strings.Contains(text, sec) {
			text = strings.ReplaceAll(text, sec, "…")
		}
		if q := url.QueryEscape(sec); q != sec && strings.Contains(text, q) {
			text = strings.ReplaceAll(text, q, "…")
		}
	}
	return text
}

// siteEncoding is the definition's character set; UTF-8 when it names none
// the engine knows.
func siteEncoding(name string) encoding.Encoding {
	if name == "" || strings.EqualFold(name, "utf-8") || strings.EqualFold(name, "utf8") {
		return nil
	}
	e, err := htmlindex.Get(name)
	if err != nil {
		return nil
	}
	return e
}

// decode turns an answer in the site's character set into UTF-8.
func (s *Site) decode(b []byte) []byte {
	if s.enc == nil {
		return b
	}
	out, err := s.enc.NewDecoder().Bytes(b)
	if err != nil {
		return b
	}
	return out
}

// encodeValue writes a request value in the site's character set, escaped
// for a query or a form.
func (s *Site) encodeValue(v string) string {
	if s.enc != nil {
		if b, err := s.enc.NewEncoder().String(v); err == nil {
			v = b
		}
	}
	return url.QueryEscape(v)
}

// ── pacing ─────────────────────────────────────────────────────────────────

// hostPace is when a host was last asked.
type hostPace struct {
	mu   sync.Mutex
	last time.Time
}

var (
	paceMu sync.Mutex
	paces  = map[string]*hostPace{}
)

func paceOf(host string) *hostPace {
	paceMu.Lock()
	defer paceMu.Unlock()
	p := paces[host]
	if p == nil {
		p = &hostPace{}
		paces[host] = p
	}
	return p
}

// errNotSent is a request given up on while it waited its turn: it never
// reached the site, so it says nothing of the site.
func errNotSent(why string) error {
	return &indexer.Error{Kind: indexer.KindNotSent, Msg: "the request was not sent: " + why}
}

// pace waits until a request to host may go: interval after the one before,
// across every source that asks the same site. Nothing is reserved while it
// waits: a request that gives up — its context done, or its deadline before
// its turn — leaves no turn behind it that a later one would wait for.
func pace(ctx context.Context, host string, interval time.Duration) error {
	p := paceOf(host)
	for {
		p.mu.Lock()
		now := time.Now()
		next := p.last.Add(interval)
		if !now.Before(next) {
			p.last = now
			p.mu.Unlock()
			return nil
		}
		wait := next.Sub(now)
		p.mu.Unlock()
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < wait {
			return errNotSent("its time runs out before its turn for this site")
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return errNotSent("its time ran out while it waited its turn for this site")
		}
	}
}

// ── requests ───────────────────────────────────────────────────────────────

// requestKey carries, on a request's context, what its redirects are checked
// by: whether they are followed at all, and the names of the definition's
// headers it carries.
type requestKey struct{}

type requestInfo struct {
	follow  bool
	headers []string
	// referer is the Referer the definition's own headers set, if any.
	referer string
}

// errRefused is a request, or a redirect of one, that would have carried what
// the site was asked with — a header of the definition, a secret setting, a
// form — to a host that is not the site's. It is not sent.
type errRefused struct{ msg string }

func (e *errRefused) Error() string { return e.msg }

// redirectAllowed checks a redirect before it is followed. To a host that is
// not the site's, it goes without the definition's headers; it is refused
// when its address carries a secret setting, or when it would send a form
// again (a 307 or 308 of a POST).
func (s *Site) redirectAllowed(req *http.Request, rq requestInfo) error {
	// No Referer the engine did not choose: on a redirect Go names the
	// address before it — its query, a secret setting in it as often as
	// not. Only the definition's own, and only to the site.
	req.Header.Del("Referer")
	if strings.EqualFold(req.URL.Scheme, "magnet") {
		// A magnet goes to the download client as the site gave it.
		return nil
	}
	if s.trusted(req.URL) {
		if rq.referer != "" {
			req.Header.Set("Referer", rq.referer)
		}
		return nil
	}
	for _, h := range rq.headers {
		req.Header.Del(h)
	}
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		return &errRefused{msg: "the site redirected a form to another host (" + req.URL.Hostname() + "); not sent"}
	}
	if s.carriesSecret(req.URL.String()) {
		return &errRefused{msg: "the site redirected to another host (" + req.URL.Hostname() + ") with a secret setting in the address; not followed"}
	}
	return nil
}

// request is one request a definition builds.
type request struct {
	method  string
	url     string
	form    string // a POST body, form-encoded
	headers http.Header
	follow  bool
	purpose purpose
	// secret: the address or the body was built from a secret setting
	// (a template that reads one): it goes to the site's hosts alone.
	secret bool
}

// purpose is what a request is for, which decides what a refusal of it
// means.
type purpose int

const (
	// forSearch: a refusal backs the source off.
	forSearch purpose = iota
	// forLogin: a request of the login (it backs off as a search does).
	forLogin
	// forFile: a refusal, or a page where the file should be, is the
	// release's: that release is rejected, the source left as it is.
	forFile
)

// answer is what the site sent back.
type answer struct {
	status   int
	header   http.Header
	body     []byte // decoded into UTF-8 for pages; as sent for files
	url      *url.URL
	redirect bool
	// moved: the answer came from another address than the one asked,
	// after redirects followed.
	moved bool
}

// errMagnet is a link that redirected to a magnet.
type errMagnet struct{ magnet string }

func (e *errMagnet) Error() string { return "the link redirects to a magnet" }

// do sends one request at the site's pace and reads its answer, up to max
// bytes. A bot challenge, a refusal, a rate limit or an outage is an
// *indexer.Error of the kind that tells the source's health; the request's
// URL is never part of an error.
func (s *Site) do(ctx context.Context, r request, max int64, raw bool) (*answer, error) {
	u, err := url.Parse(r.url)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, &indexer.Error{Kind: indexer.KindOther, Msg: "the definition built an address that is not http or https"}
	}
	if s.check != nil {
		if err := s.check(r.url); err != nil {
			return nil, &indexer.Error{Kind: indexer.KindOther, Msg: s.Redact("the address is refused: " + err.Error())}
		}
	}
	method := strings.ToUpper(r.method)
	if method == "" {
		method = http.MethodGet
	}
	if !s.trusted(u) {
		// Another host than the site's — one an answer chose: a row's
		// link, a form's action. It gets none of what the site is asked
		// with.
		r.headers = nil
		if method != http.MethodGet && method != http.MethodHead {
			return nil, &indexer.Error{Kind: indexer.KindOther, Msg: "a form would go to another host than the site's (" + u.Hostname() + "); not sent"}
		}
		if r.secret || s.carriesSecret(r.url) || s.carriesSecret(r.form) {
			return nil, &indexer.Error{Kind: indexer.KindOther, Msg: "the address would carry a secret setting to another host than the site's (" + u.Hostname() + "); not sent"}
		}
	}
	if err := pace(ctx, strings.ToLower(u.Host), s.interval); err != nil {
		return nil, err
	}
	var body io.Reader
	if method == http.MethodPost {
		body = strings.NewReader(r.form)
	}
	info := requestInfo{follow: r.follow, referer: r.headers.Get("Referer")}
	for name := range r.headers {
		info.headers = append(info.headers, name)
	}
	ctx = context.WithValue(ctx, requestKey{}, info)
	req, err := http.NewRequestWithContext(ctx, method, r.url, body)
	if err != nil {
		return nil, &indexer.Error{Kind: indexer.KindOther, Msg: "the definition built an address that is not valid"}
	}
	req.Header.Set("User-Agent", s.ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json,application/xml;q=0.9,*/*;q=0.8")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, vs := range r.headers {
		req.Header.Del(k)
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, err := s.client.Do(req)
	if err != nil {
		var mr *endpoint.ErrMagnetRedirect
		if errors.As(err, &mr) {
			return nil, &errMagnet{magnet: mr.Magnet}
		}
		var refused *errRefused
		if errors.As(err, &refused) {
			return nil, &indexer.Error{Kind: indexer.KindOther, Msg: s.Redact(refused.msg)}
		}
		return nil, s.transportError(err)
	}
	defer resp.Body.Close()
	b, readErr := endpoint.ReadCapped(resp.Body, max)
	if errors.Is(readErr, endpoint.ErrTooLarge) {
		return nil, &indexer.Error{Kind: indexer.KindOther, Msg: fmt.Sprintf("the site's answer is larger than %d MiB", max>>20)}
	}
	if readErr != nil {
		return nil, s.transportError(readErr)
	}
	a := &answer{status: resp.StatusCode, header: resp.Header, body: b, url: resp.Request.URL, moved: resp.Request.URL.String() != r.url}
	if challenge(resp, b) {
		return nil, &indexer.Error{Kind: indexer.KindUnavailable,
			Msg: "the site answered with a bot challenge, which acquire does not pass — backing off"}
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		a.redirect = true
		return a, nil
	}
	if title, ok := interstitial(b); ok {
		return nil, &indexer.Error{Kind: indexer.KindUnavailable,
			Msg: s.Redact(fmt.Sprintf("the site answered with a waiting or maintenance page (%q) — backing off", clip(title, 80)))}
	}
	if err := statusError(resp.StatusCode, r.purpose); err != nil {
		return nil, err
	}
	if !raw {
		a.body = s.decode(b)
	}
	return a, nil
}

func (s *Site) transportError(err error) *indexer.Error {
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return &indexer.Error{Kind: indexer.KindUnavailable, Msg: "the site did not answer in time"}
	}
	if errors.Is(err, context.Canceled) {
		return &indexer.Error{Kind: indexer.KindUnavailable, Msg: "the request was cancelled"}
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return &indexer.Error{Kind: indexer.KindUnavailable, Msg: s.Redact("the site could not be reached: " + clip(err.Error(), 200))}
}

// statusError says what a status means for what the request was for. None is
// about the credentials: a refusal of a search or a login backs the source
// off; a refusal of a release file is that release's.
func statusError(code int, p purpose) *indexer.Error {
	switch {
	case code < 400:
		return nil
	case code == 429:
		return &indexer.Error{Kind: indexer.KindRateLimited, Msg: "the site is limiting requests (HTTP 429)"}
	case code >= 500:
		return &indexer.Error{Kind: indexer.KindUnavailable, Msg: fmt.Sprintf("the site answered HTTP %d", code)}
	case p == forFile:
		return &indexer.Error{Kind: indexer.KindOther, Msg: fmt.Sprintf("the site refused this release's file (HTTP %d)", code)}
	case code == 401 || code == 403:
		return &indexer.Error{Kind: indexer.KindUnavailable, Msg: fmt.Sprintf("the site refused access (HTTP %d) — backing off", code)}
	}
	return &indexer.Error{Kind: indexer.KindOther, Msg: fmt.Sprintf("the site answered HTTP %d", code)}
}

var titleRE = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// waitingTitles are what the title of a page says that is the site waiting,
// checking or in maintenance rather than answering.
var waitingTitles = []string{
	"one moment", "just a moment", "please wait", "maintenance", "temporarily unavailable", "service unavailable",
	"be right back", "we'll be back", "under construction", "checking your browser", "ddos protection",
	"attention required", "site is down",
}

// interstitial reports whether an answer is a page the site shows instead of
// its own while it waits, checks or is in maintenance, and its title.
func interstitial(body []byte) (string, bool) {
	head := body
	if len(head) > 16<<10 {
		head = head[:16<<10]
	}
	m := titleRE.FindSubmatch(head)
	if m == nil {
		return "", false
	}
	title := strings.ToLower(normalizeSpace(html.UnescapeString(string(m[1]))))
	for _, w := range waitingTitles {
		if strings.Contains(title, w) {
			return normalizeSpace(html.UnescapeString(string(m[1]))), true
		}
	}
	return "", false
}

// challengeMarks are what the pages of the common bot challenges carry.
var challengeMarks = [][]byte{
	[]byte("cf-browser-verification"), []byte("challenge-platform"), []byte("cf_chl_"),
	[]byte("<title>Just a moment...</title>"), []byte("Checking your browser before accessing"),
	[]byte("DDoS-Guard"), []byte("ddos-guard/js-challenge"), []byte("Attention Required! | Cloudflare"),
}

// challenge reports whether an answer is a bot challenge — a page a browser
// is meant to run to be let through — rather than the site's own.
func challenge(resp *http.Response, body []byte) bool {
	if strings.EqualFold(resp.Header.Get("cf-mitigated"), "challenge") {
		return true
	}
	head := body
	if len(head) > 64<<10 {
		head = head[:64<<10]
	}
	switch resp.StatusCode {
	case 403, 429, 503:
		for _, m := range challengeMarks {
			if bytes.Contains(head, m) {
				return true
			}
		}
	default:
		if bytes.Contains(head, []byte("<title>Just a moment...</title>")) && bytes.Contains(head, []byte("challenge-platform")) {
			return true
		}
	}
	return false
}

// ── building requests ──────────────────────────────────────────────────────

// url resolves a path the definition wrote against the site's link.
func (s *Site) resolve(path string) string {
	return resolve(s.link, path)
}

// query renders inputs as a query string: each value rendered (or taken as
// it is, with no variables), empty ones left out unless keepEmpty, and $raw
// appended as it is.
func (s *Site) query(inputs Pairs, v *Vars, keepEmpty bool, sep string) (string, error) {
	if sep == "" {
		sep = "&"
	}
	var parts []string
	raw := ""
	for _, kv := range inputs {
		val := kv.Value
		if v != nil {
			var err error
			if val, err = render(kv.Value, v); err != nil {
				return "", err
			}
		}
		if kv.Key == "$raw" {
			raw += val
			continue
		}
		if val == "" && !keepEmpty {
			continue
		}
		parts = append(parts, url.QueryEscape(kv.Key)+"="+s.encodeValue(val))
	}
	q := strings.Join(parts, sep)
	if raw != "" {
		raw = strings.TrimPrefix(raw, "&")
		if q != "" {
			q += "&"
		}
		q += raw
	}
	return q, nil
}

// withQuery appends a query to an address that may have one.
func withQuery(u, q string) string {
	if q == "" {
		return u
	}
	if strings.Contains(u, "?") {
		if strings.HasSuffix(u, "?") || strings.HasSuffix(u, "&") {
			return u + q
		}
		return u + "&" + q
	}
	return u + "?" + q
}

// headers renders headers, leaving out the empty ones.
func headers(h Headers, v *Vars) (http.Header, error) {
	out := http.Header{}
	for _, hv := range h {
		for _, val := range hv.Values {
			r, err := render(val, v)
			if err != nil {
				return nil, err
			}
			if r = strings.TrimSpace(r); r != "" && !strings.ContainsFunc(r, unicode.IsControl) {
				out.Add(hv.Name, r)
			}
		}
	}
	return out, nil
}

// sameSite reports whether a link is on one of the site's hosts (trusted).
func (s *Site) sameSite(link string) bool {
	u, err := url.Parse(link)
	return err == nil && s.trusted(u)
}

// trusted reports whether an address is the site's: the chosen link's host
// (on its port) or one of its subdomains (an API at api. of it, say), or a
// host the definition writes out as the address of a request it builds. Only these get
// the definition's headers, its secret settings and its forms; a host an
// answer chooses — a row's link, a redirect, a form's action — gets none.
func (s *Site) trusted(u *url.URL) bool {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	a := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	b := strings.TrimPrefix(strings.ToLower(s.link.Hostname()), "www.")
	if a == b {
		return effectivePort(u) == effectivePort(s.link)
	}
	if strings.HasSuffix(a, "."+b) {
		return true
	}
	for _, h := range s.def.hosts {
		if a == h {
			return true
		}
	}
	return false
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

// carriesSecret reports whether text holds a secret setting's value, as it
// is or escaped for an address or a form.
func (s *Site) carriesSecret(text string) bool {
	for _, sec := range s.secrets {
		if strings.Contains(text, sec) || strings.Contains(text, url.QueryEscape(sec)) || strings.Contains(text, url.PathEscape(sec)) ||
			strings.Contains(text, s.encodeValue(sec)) {
			return true
		}
	}
	return false
}
