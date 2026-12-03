package sitedef

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/laedeli/acquire/internal/indexer"
)

// Search runs a query against the site and returns its rows.
//
// It logs in first when the definition has a login and no session is open,
// and again — once — when an answer comes back logged out. Each of the
// definition's paths is one request; the rows of all of them are returned,
// a row found twice once.
func (s *Site) Search(ctx context.Context, q indexer.Query) (_ []Row, err error) {
	defer s.guard(&err)
	if why := s.def.CannotRun(); why != "" {
		return nil, &indexer.Error{Kind: indexer.KindOther, Msg: "cannot run here: " + why}
	}
	if q.Offset > 0 && !s.def.paged {
		// The definition asks for no later page: the first is all there is.
		return nil, nil
	}
	if err := s.ensureLogin(ctx); err != nil {
		return nil, err
	}
	gen := s.session()
	rows, out, err := s.searchOnce(ctx, q)
	if out {
		if err := s.relogin(ctx, gen); err != nil {
			return nil, err
		}
		rows, out, err = s.searchOnce(ctx, q)
		if out {
			// The login itself succeeded — its test page showed a session
			// —, so this says nothing of the settings: the site, or the
			// definition's test, is off.
			s.mu.Lock()
			s.loggedIn = false
			s.mu.Unlock()
			return nil, &indexer.Error{Kind: indexer.KindUnavailable, Msg: "the site's search page shows no session right after a login that succeeded — backing off"}
		}
	}
	return rows, err
}

// queryVars are the variables a search's templates read.
func (s *Site) queryVars(q indexer.Query) (*Vars, error) {
	v := newVars(s.config)
	kind := q.Kind
	if kind == "" {
		kind = "search"
	}
	v.Query["Type"] = kind
	v.Query["Q"] = q.Term
	episode := ""
	if q.Season != nil {
		v.Query["Season"] = strconv.Itoa(*q.Season)
		episode = fmt.Sprintf("S%02d", *q.Season)
		if q.Episode != nil {
			v.Query["Ep"] = strconv.Itoa(*q.Episode)
			episode += fmt.Sprintf("E%02d", *q.Episode)
		}
	}
	v.Query["Episode"] = episode
	if id := imdbID(q.IMDBID); id != "" {
		v.Query["IMDBID"] = id
		v.Query["IMDBIDShort"] = strings.TrimPrefix(id, "tt")
	}
	if q.TVDBID > 0 {
		v.Query["TVDBID"] = strconv.FormatInt(q.TVDBID, 10)
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	v.Query["Limit"] = strconv.Itoa(limit)
	v.Query["Offset"] = strconv.Itoa(q.Offset)
	var words []string
	for _, w := range []string{q.Term, episode} {
		if strings.TrimSpace(w) != "" {
			words = append(words, strings.TrimSpace(w))
		}
	}
	v.Query["Keywords"] = strings.Join(words, " ")
	kw, err := applyFilters(v.Query["Keywords"], s.def.Search.KeywordsFilters, v)
	if err != nil {
		return nil, err
	}
	v.Keywords = kw
	v.Categories = s.def.siteCategories(q.Cats)
	return v, nil
}

// searchOnce sends the definition's requests once. out reports an answer
// that asks to log in.
func (s *Site) searchOnce(ctx context.Context, q indexer.Query) (rows []Row, out bool, err error) {
	v, err := s.queryVars(q)
	if err != nil {
		return nil, false, &indexer.Error{Kind: indexer.KindOther, Msg: s.Redact(err.Error())}
	}
	v.run = newRun(ctx)
	seen := map[string]bool{}
	asked := 0
	var firstErr error
	for _, p := range s.def.paths() {
		if !pathTakes(p, v.Categories) {
			continue
		}
		asked++
		got, loggedOut, err := s.searchPath(ctx, p, v, q)
		if loggedOut {
			return nil, true, nil
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			if indexer.KindOf(err) != indexer.KindOther {
				// The site is refusing, limiting or out of reach: the next
				// path would only meet the same.
				break
			}
			continue
		}
		for _, r := range got {
			key := r.Download + "|" + r.Magnet + "|" + r.InfoHash + "|" + r.Details
			if seen[key] {
				continue
			}
			seen[key] = true
			rows = append(rows, r)
		}
	}
	if firstErr != nil && len(rows) == 0 {
		return nil, false, firstErr
	}
	if asked == 0 {
		return nil, false, nil
	}
	return rows, false, nil
}

// pathTakes reports whether a path is asked for a search of these site
// categories: a path that names categories is asked only for one of them.
func pathTakes(p SearchPath, cats []string) bool {
	if len(p.Categories) == 0 || len(cats) == 0 {
		return true
	}
	for _, pc := range p.Categories {
		for _, c := range cats {
			if pc == c {
				return true
			}
		}
	}
	return false
}

// searchPath sends one path's request and reads its rows.
func (s *Site) searchPath(ctx context.Context, p SearchPath, v *Vars, q indexer.Query) ([]Row, bool, error) {
	fail := func(err error) error {
		var ie *indexer.Error
		if errors.As(err, &ie) {
			ie.Msg = s.Redact(ie.Msg)
			return ie
		}
		return &indexer.Error{Kind: indexer.KindOther, Msg: s.Redact(err.Error())}
	}
	path, err := render(p.Path, v)
	if err != nil {
		return nil, false, fail(err)
	}
	method, err := render(p.Method, v)
	if err != nil {
		return nil, false, fail(err)
	}
	inputs := p.Inputs
	if p.InheritInputs == nil || *p.InheritInputs {
		inputs = append(Pairs(nil), s.def.Search.Inputs...)
		for _, kv := range p.Inputs {
			inputs = inputs.set(kv.Key, kv.Value)
		}
	}
	query, err := s.query(inputs, v, s.def.Search.AllowEmptyInputs, p.QuerySeparator)
	if err != nil {
		return nil, false, fail(err)
	}
	// A path that renders to nothing — "{{ if .Keywords }}…{{ else }}{{ end }}"
	// without search words — is the site's own page, as the format's
	// reference reads it: the link itself.
	target := s.link.String()
	if strings.TrimSpace(path) != "" {
		target = escapeSpaces(s.resolve(path))
	}
	var hdr http.Header
	if s.sameSite(target) {
		if hdr, err = headers(s.def.Search.Headers, v); err != nil {
			return nil, false, fail(err)
		}
	}
	follow := p.FollowRedirect || s.def.FollowRedirect || !s.def.HasLogin()
	secret := s.secretTemplate(p.Path) || s.secretTemplate(p.Method) || s.secretPairs(inputs)
	r := request{method: http.MethodGet, url: withQuery(target, query), headers: hdr, follow: follow, secret: secret}
	if strings.EqualFold(strings.TrimSpace(method), "post") {
		r = request{method: http.MethodPost, url: target, form: query, headers: hdr, follow: follow, secret: secret}
	}
	a, err := s.do(ctx, r, maxPageBytes, false)
	if err != nil {
		return nil, false, fail(err)
	}
	if a.redirect {
		if s.def.HasLogin() {
			return nil, true, nil
		}
		return nil, false, fail(fmt.Errorf("the site sent the search to another page (HTTP %d)", a.status))
	}
	body := a.body
	if len(s.def.Search.PreprocessingFilters) > 0 {
		out, err := applyFilters(string(body), s.def.Search.PreprocessingFilters, v)
		if err != nil {
			return nil, false, fail(err)
		}
		body = []byte(out)
	}
	typ := ""
	if p.Response != nil {
		typ = strings.ToLower(p.Response.Type)
		if m := p.Response.NoResultsMessage; m != "" && bytes.Contains(body, []byte(m)) {
			return nil, false, nil
		}
	}
	var rows []Row
	switch typ {
	case "json":
		rows, err = s.jsonResults(body, v)
	default:
		var doc *html.Node
		if typ == "xml" {
			doc, err = parseXML(body)
		} else {
			doc, err = parseHTML(body)
		}
		if err != nil {
			return nil, false, fail(err)
		}
		if typ != "xml" && s.loggedOut(a, doc) {
			return nil, true, nil
		}
		if msg, failed := s.errorOn(a, s.def.Search.Error, v); failed {
			return nil, false, fail(fmt.Errorf("the site says: %s", msg))
		}
		rows, err = s.htmlResults(doc, v)
	}
	if err != nil {
		return nil, false, fail(err)
	}
	return s.filterRows(rows, v, q), false, nil
}

// rowFailure is what a search says when rows were found but none read.
func rowFailure(n int, first error) error {
	return fmt.Errorf("%d row(s) found, none could be read: %v", n, first)
}

// htmlResults reads the rows of a page or an XML answer.
func (s *Site) htmlResults(doc *html.Node, v *Vars) ([]Row, error) {
	rows := s.def.Search.Rows
	if rows.Count != nil {
		if n, ok, err := htmlValue(doc, rows.Count, v); err == nil && ok && parseCount(n) == 0 && strings.TrimSpace(n) != "" {
			return nil, nil
		}
	}
	nodes, err := htmlRows(doc, rows, v)
	if err != nil {
		return nil, err
	}
	var headers map[*html.Node]time.Time
	if rows.DateHeaders != nil {
		headers = dateHeaders(nodes, rows.DateHeaders, v)
	}
	var out []Row
	var first error
	for _, n := range nodes {
		if err := v.run.stopped(); err != nil {
			if len(out) > 0 {
				break
			}
			return nil, err
		}
		rv := v.withResult()
		r, err := s.def.readRow(func(b *Selector, v *Vars) (string, bool, error) { return htmlValue(n, b, v) }, rv, s.link)
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		if t, ok := headers[n]; ok && r.Date.IsZero() {
			r.Date = t
		}
		out = append(out, *r)
	}
	if len(out) == 0 && first != nil {
		return nil, rowFailure(len(nodes), first)
	}
	return out, nil
}

// jsonResults reads the rows of a JSON answer.
func (s *Site) jsonResults(body []byte, v *Vars) ([]Row, error) {
	var root any
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return nil, errors.New("the answer is not JSON")
	}
	rows := s.def.Search.Rows
	if rows.Count != nil {
		if n, ok, err := jsonValue(root, nil, rows.Count, v); err == nil && ok && parseCount(n) == 0 {
			return nil, nil
		}
	}
	items, err := jsonRows(root, rows, v)
	if err != nil {
		return nil, err
	}
	var out []Row
	var first error
	for _, it := range items {
		if err := v.run.stopped(); err != nil {
			if len(out) > 0 {
				break
			}
			return nil, err
		}
		rv := v.withResult()
		r, err := s.def.readRow(func(b *Selector, v *Vars) (string, bool, error) { return jsonValue(it.tok, it.parent, b, v) }, rv, s.link)
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		out = append(out, *r)
	}
	if len(out) == 0 && first != nil {
		return nil, rowFailure(len(items), first)
	}
	return out, nil
}

// filterRows drops the rows that cannot be a release — no title, nothing to
// fetch — and those the rows' filters drop.
func (s *Site) filterRows(rows []Row, v *Vars, q indexer.Query) []Row {
	out := rows[:0]
	for _, r := range rows {
		if strings.TrimSpace(r.Title) == "" || (r.Download == "" && r.Magnet == "" && r.InfoHash == "") {
			continue
		}
		keep := true
		for _, f := range s.def.Search.Rows.Filters {
			if f.Name != "andmatch" || q.IMDBID != "" {
				continue
			}
			limit, _ := strconv.Atoi(f.Arg(0))
			keep = keep && andMatch(r.Title, v.Keywords, limit)
		}
		if keep {
			out = append(out, r)
		}
	}
	return out
}

// escapeSpaces escapes the spaces a path's template left in an address — in
// its path and in a query it writes itself ("?q={{ .Keywords }}") — as the
// format's reference sends them: %20. Anything else stays as written.
func escapeSpaces(target string) string {
	if !strings.Contains(target, " ") {
		return target
	}
	u, err := url.Parse(target)
	if err != nil {
		return strings.ReplaceAll(target, " ", "%20")
	}
	u.RawQuery = strings.ReplaceAll(u.RawQuery, " ", "%20")
	return u.String()
}
