package sitedef

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"github.com/laedeli/acquire/internal/indexer"
)

// LoginFailed starts the message of every login the site refused: the
// source's state reads it as "logging in failed".
const LoginFailed = "logging in failed"

// loginStrikes is how many logins in a row the site must refuse before the
// source is turned off: one refusal may be the site's hiccup; several are the
// settings, and more only get an account locked.
const loginStrikes = 3

// loginFailed is a login the site refused, explicitly: the definition's error
// selector matched its answer, its test page shows no session right after
// it, it answered the login request 401, or the settings it needs are not
// there. The first ones back the source off; the third in a row is rejected
// credentials, which turns it off, saying which settings to check.
func (s *Site) loginFailed(format string, args ...any) error {
	why := fmt.Sprintf(format, args...)
	s.mu.Lock()
	s.loginFails++
	n := s.loginFails
	s.mu.Unlock()
	if n >= loginStrikes {
		return &indexer.Error{Kind: indexer.KindCredentials, Msg: s.Redact(fmt.Sprintf("%s %d times in a row: %s — check the %s",
			LoginFailed, n, why, s.loginSettingsWords()))}
	}
	return &indexer.Error{Kind: indexer.KindUnavailable, Msg: s.Redact(fmt.Sprintf("%s (%d of %d before the source is turned off): %s — backing off",
		LoginFailed, n, loginStrikes, why))}
}

// loginTrouble is a login that could not be tried: the login page is not
// what the definition expects (no form, a value missing) — the site is down,
// in maintenance or changed. It backs the source off; it says nothing of the
// settings.
func (s *Site) loginTrouble(format string, args ...any) error {
	return &indexer.Error{Kind: indexer.KindUnavailable, Msg: s.Redact("the site's login could not be used: " + fmt.Sprintf(format, args...) + " — backing off")}
}

// definitionFault is a login the definition itself cannot build (a template
// that fails): recorded, nothing to back off from.
func (s *Site) definitionFault(err error) error {
	return &indexer.Error{Kind: indexer.KindOther, Msg: s.Redact("the definition's login: " + err.Error())}
}

var configRef = regexp.MustCompile(`\.Config\.([A-Za-z0-9_-]+)|index \.Config "([^"]+)"`)

// loginSettingsWords names the settings a login sends, for a message: "the
// settings username and password".
func (s *Site) loginSettingsWords() string {
	var texts []string
	l := s.def.Login
	for _, kv := range l.Inputs {
		texts = append(texts, kv.Value)
	}
	texts = append(texts, l.Cookies...)
	hs := l.Headers
	if len(hs) == 0 {
		hs = s.def.Search.Headers
	}
	for _, h := range hs {
		texts = append(texts, h.Values...)
	}
	known := map[string]bool{}
	for _, st := range s.def.Settings {
		known[st.Name] = true
	}
	var names []string
	seen := map[string]bool{}
	for _, t := range texts {
		for _, m := range configRef.FindAllStringSubmatch(t, -1) {
			n := m[1] + m[2]
			if known[n] && !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
	}
	switch len(names) {
	case 0:
		return "source's settings"
	case 1:
		return "setting " + names[0]
	}
	return "settings " + strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// lockLogin waits for the login under way, if any, as long as ctx lets it.
func (s *Site) lockLogin(ctx context.Context) error {
	select {
	case s.loginLock <- struct{}{}:
		return nil
	case <-ctx.Done():
		return errNotSent("its time ran out while another login of this site was under way")
	}
}

func (s *Site) unlockLogin() { <-s.loginLock }

// ensureLogin opens a session when the definition has a login and none is
// open.
func (s *Site) ensureLogin(ctx context.Context) error {
	if !s.def.HasLogin() || s.LoggedIn() {
		return nil
	}
	if err := s.lockLogin(ctx); err != nil {
		return err
	}
	defer s.unlockLogin()
	if s.LoggedIn() {
		return nil
	}
	return s.login(ctx)
}

// session is the number of the session a request went out under.
func (s *Site) session() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

// relogin opens a new session after a request under session gen came back
// logged out, unless another request did so meanwhile.
func (s *Site) relogin(ctx context.Context, gen int) error {
	if err := s.lockLogin(ctx); err != nil {
		return err
	}
	defer s.unlockLogin()
	s.mu.Lock()
	if s.loggedIn && s.gen != gen {
		s.mu.Unlock()
		return nil
	}
	s.loggedIn = false
	s.mu.Unlock()
	return s.login(ctx)
}

// LoggedIn reports whether the site has an open session (or needs none).
func (s *Site) LoggedIn() bool {
	if !s.def.HasLogin() {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loggedIn
}

// login opens a session by the definition's method. The caller holds
// loginLock.
func (s *Site) login(ctx context.Context) error {
	l := s.def.Login
	v := newVars(s.config)
	if err := s.setCookies(l.Cookies); err != nil {
		return s.definitionFault(err)
	}
	hdr, err := headers(s.loginHeaders(), v)
	if err != nil {
		return s.definitionFault(err)
	}
	var landing *answer
	switch strings.ToLower(l.Method) {
	case "cookie":
		cookie, err := render(inputOr(l.Inputs, "cookie"), v)
		if err != nil {
			return s.definitionFault(err)
		}
		if strings.TrimSpace(cookie) == "" {
			return s.loginFailed("no cookie is set — copy one from a browser that is logged in to the site")
		}
		if err := s.setCookies(strings.Split(cookie, ";")); err != nil {
			return s.loginFailed("%v", err)
		}
	case "post", "get":
		q, err := s.query(l.Inputs, v, true, "")
		if err != nil {
			return s.definitionFault(err)
		}
		secret := s.secretPairs(l.Inputs) || s.secretTemplate(l.Path)
		r := request{method: http.MethodPost, url: s.resolve(l.Path), form: q, headers: hdr, follow: true, purpose: forLogin, secret: secret}
		if strings.EqualFold(l.Method, "get") {
			r = request{method: http.MethodGet, url: withQuery(s.resolve(l.Path), q), headers: hdr, follow: true, purpose: forLogin, secret: secret}
		}
		landing, err = s.do(ctx, r, maxPageBytes, false)
		if err != nil {
			return s.loginAnswerError(err)
		}
	case "form":
		landing, err = s.formLogin(ctx, v, hdr)
		if err != nil {
			return err
		}
	default:
		return &indexer.Error{Kind: indexer.KindOther, Msg: fmt.Sprintf("the login method %q is not one the engine knows", l.Method)}
	}
	if landing != nil {
		if msg, failed := s.errorOn(landing, l.Error, v); failed {
			return s.loginFailed("the site says: %s", msg)
		}
	}
	if err := s.testLogin(ctx, hdr); err != nil {
		return err
	}
	s.mu.Lock()
	s.loggedIn = true
	s.gen++
	s.loginFails = 0
	s.mu.Unlock()
	return nil
}

// loginAnswerError says what a failed login request means: a 401 to it is a
// login the site refused; a refusal of another kind, an outage or a challenge
// stays what it is.
func (s *Site) loginAnswerError(err error) error {
	if indexer.KindOf(err) == indexer.KindCredentials {
		return s.loginFailed("%s", err.Error())
	}
	return err
}

// loginHeaders are the login's own headers, else the search's: an API key the
// search sends is what a login by request checks.
func (s *Site) loginHeaders() Headers {
	if len(s.def.Login.Headers) > 0 {
		return s.def.Login.Headers
	}
	return s.def.Search.Headers
}

func inputOr(p Pairs, key string) string {
	v, _ := p.Get(key)
	return v
}

// setCookies puts name=value pairs into the session for the site's link.
func (s *Site) setCookies(pairs []string) error {
	var cs []*http.Cookie
	for _, p := range pairs {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		name, value, ok := strings.Cut(p, "=")
		if !ok || strings.TrimSpace(name) == "" {
			return fmt.Errorf("the cookie %q is not name=value", clip(s.Redact(p), 40))
		}
		// Sent over https alone when the site is reached so: a cookie
		// copied from a browser is a session.
		cs = append(cs, &http.Cookie{Name: strings.TrimSpace(name), Value: strings.TrimSpace(value), Path: "/",
			Secure: s.link.Scheme == "https"})
	}
	if len(cs) > 0 {
		s.client.Jar.SetCookies(s.link, cs)
	}
	return nil
}

// formLogin fills in the login page's form and sends it.
func (s *Site) formLogin(ctx context.Context, v *Vars, hdr http.Header) (*answer, error) {
	l := s.def.Login
	page, err := s.do(ctx, request{method: http.MethodGet, url: s.resolve(l.Path), headers: hdr, follow: true, purpose: forLogin}, maxPageBytes, false)
	if err != nil {
		return nil, s.loginAnswerError(err)
	}
	doc, err := parseHTML(page.body)
	if err != nil {
		return nil, s.loginTrouble("the login page could not be read")
	}
	formSel := l.Form
	if formSel == "" {
		formSel = "form"
	}
	form, err := queryFirst(doc, formSel)
	if err != nil {
		return nil, s.definitionFault(err)
	}
	if form == nil {
		return nil, s.loginTrouble("the login page has no form %q", formSel)
	}
	fields := formFields(form)
	for _, si := range l.SelectorInputs {
		val, found, err := htmlValue(doc, &si.Block, v)
		if err != nil || (!found && !si.Block.Optional) {
			return nil, s.loginTrouble("the login page has no value for %s", si.Name)
		}
		fields = fields.set(si.Name, val)
	}
	var getFields Pairs
	for _, si := range l.GetSelectorInputs {
		val, found, err := htmlValue(doc, &si.Block, v)
		if err != nil || (!found && !si.Block.Optional) {
			return nil, s.loginTrouble("the login page has no value for %s", si.Name)
		}
		getFields = getFields.set(si.Name, val)
	}
	for _, kv := range l.Inputs {
		val, err := render(kv.Value, v)
		if err != nil {
			return nil, s.definitionFault(err)
		}
		fields = fields.set(kv.Key, val)
	}
	target := page.url.String()
	if action, ok := attrOf(form, "action"); ok && strings.TrimSpace(action) != "" {
		target = resolve(page.url, action)
	}
	if l.SubmitPath != "" {
		target = s.resolve(l.SubmitPath)
	}
	var plain Pairs
	for _, kv := range fields {
		plain = append(plain, Pair{Key: kv.Key, Value: kv.Value})
	}
	body, _ := s.query(plain, nil, true, "")
	getQ, _ := s.query(getFields, nil, true, "")
	target = withQuery(target, getQ)
	method, _ := attrOf(form, "method")
	secret := s.secretPairs(l.Inputs) || len(l.SelectorInputs) > 0 || len(l.GetSelectorInputs) > 0
	r := request{method: http.MethodPost, url: target, form: body, headers: hdr, follow: true, purpose: forLogin, secret: secret}
	if strings.EqualFold(strings.TrimSpace(method), "get") {
		r = request{method: http.MethodGet, url: withQuery(target, body), headers: hdr, follow: true, purpose: forLogin, secret: secret}
	}
	landing, err := s.do(ctx, r, maxPageBytes, false)
	if err != nil {
		return nil, s.loginAnswerError(err)
	}
	return landing, nil
}

// set replaces a key's value, or adds it.
func (p Pairs) set(key, value string) Pairs {
	for i := range p {
		if p[i].Key == key {
			p[i].Value = value
			return p
		}
	}
	return append(p, Pair{Key: key, Value: value})
}

// formFields are what a form would send as it stands: its named inputs with
// their values (a box only when ticked), its selects' chosen options, its
// text areas.
func formFields(form *html.Node) Pairs {
	var out Pairs
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			name, _ := attrOf(n, "name")
			switch n.Data {
			case "input":
				typ, _ := attrOf(n, "type")
				typ = strings.ToLower(typ)
				val, _ := attrOf(n, "value")
				_, checked := attrOf(n, "checked")
				switch {
				case name == "":
				case typ == "submit" || typ == "button" || typ == "image" || typ == "reset" || typ == "file":
				case (typ == "checkbox" || typ == "radio") && !checked:
				case typ == "checkbox" && val == "":
					out = out.set(name, "on")
				default:
					out = out.set(name, val)
				}
			case "select":
				if name != "" {
					out = out.set(name, selectedOption(n))
				}
				return
			case "textarea":
				if name != "" {
					out = out.set(name, textOf(n))
				}
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(form)
	return out
}

func selectedOption(sel *html.Node) string {
	var first, chosen *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "option" {
			if first == nil {
				first = n
			}
			if _, ok := attrOf(n, "selected"); ok && chosen == nil {
				chosen = n
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(sel)
	if chosen == nil {
		chosen = first
	}
	if chosen == nil {
		return ""
	}
	if v, ok := attrOf(chosen, "value"); ok {
		return v
	}
	return normalizeSpace(textOf(chosen))
}

// errorOn reads a page for the error blocks: the message of the first that
// matches, from its message block or its own text.
func (s *Site) errorOn(a *answer, blocks []ErrorBlock, v *Vars) (string, bool) {
	if len(blocks) == 0 || a == nil {
		return "", false
	}
	doc, err := parseHTML(a.body)
	if err != nil {
		return "", false
	}
	for _, e := range blocks {
		if e.Path != "" && a.url != nil && !strings.HasSuffix(a.url.Path, strings.TrimPrefix(e.Path, "/")) {
			continue
		}
		hit, err := queryFirst(doc, e.Selector)
		if err != nil || hit == nil {
			continue
		}
		msg := normalizeSpace(textOf(hit))
		if e.Message != nil {
			if m, ok, err := htmlValue(doc, e.Message, v); err == nil && ok {
				msg = m
			}
		}
		if msg == "" {
			msg = "an error the page does not spell out"
		}
		return clip(s.Redact(msg), 200), true
	}
	return "", false
}

// testLogin asks the login's test page: a session is open when it comes
// back where it was asked and shows the test's selector.
func (s *Site) testLogin(ctx context.Context, hdr http.Header) error {
	t := s.def.Login.Test
	if t == nil || t.Path == "" {
		return nil
	}
	a, err := s.do(ctx, request{method: http.MethodGet, url: s.resolve(t.Path), headers: hdr, purpose: forLogin}, maxPageBytes, false)
	if err != nil {
		return s.loginAnswerError(err)
	}
	if a.redirect {
		if strings.EqualFold(s.def.Login.Method, "cookie") {
			return s.loginFailed("the cookie does not open a session (the site sends its pages to another) — copy a fresh one from a browser")
		}
		return s.loginFailed("the site still sends its pages elsewhere after logging in")
	}
	if t.Selector == "" {
		return nil
	}
	doc, err := parseHTML(a.body)
	if err != nil {
		return s.loginTrouble("the test page could not be read")
	}
	hit, err := queryFirst(doc, t.Selector)
	if err != nil {
		return s.definitionFault(err)
	}
	if hit == nil {
		if strings.EqualFold(s.def.Login.Method, "cookie") {
			return s.loginFailed("the cookie does not open a session — copy a fresh one from a browser")
		}
		return s.loginFailed("the site does not show a logged-in page")
	}
	return nil
}

// loggedOut reports whether a search's answer is the site asking to log in:
// sent elsewhere, or a page without the login test's selector.
func (s *Site) loggedOut(a *answer, doc *html.Node) bool {
	if !s.def.HasLogin() {
		return false
	}
	if a.redirect {
		return true
	}
	t := s.def.Login.Test
	if t == nil || t.Selector == "" || doc == nil {
		return false
	}
	hit, err := queryFirst(doc, t.Selector)
	return err == nil && hit == nil
}
