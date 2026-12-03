package sitedef

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"

	"github.com/laedeli/acquire/internal/indexer"
)

// Payload is what a release's link gave: the file, or a magnet.
type Payload struct {
	Body []byte
	// Name is the file name the site gave the file, "" when it gave none.
	Name   string
	Magnet string
}

// Download fetches a release file with the source's session: the link a
// search returned, or — with the definition's download block — the link a
// page names, after the request the block says to send first; or a magnet
// built from an info hash the page shows. A link answered as if logged out
// logs in again, once.
func (s *Site) Download(ctx context.Context, link string) (_ Payload, err error) {
	defer s.guard(&err)
	if why := s.def.CannotRun(); why != "" {
		return Payload{}, &indexer.Error{Kind: indexer.KindOther, Msg: "cannot run here: " + why}
	}
	if strings.HasPrefix(strings.ToLower(link), "magnet:") {
		return Payload{Magnet: link}, nil
	}
	if err := s.ensureLogin(ctx); err != nil {
		return Payload{}, err
	}
	gen := s.session()
	p, out, err := s.downloadOnce(ctx, link)
	if out {
		if err := s.relogin(ctx, gen); err != nil {
			return Payload{}, err
		}
		p, out, err = s.downloadOnce(ctx, link)
		if out {
			// Logged in afresh, and still a page where the file should be:
			// the release's, not the settings'.
			return Payload{}, &indexer.Error{Kind: indexer.KindOther, Msg: "the site answered the release's link with a page, not a file, after a new login"}
		}
	}
	if err != nil {
		var ie *indexer.Error
		if errors.As(err, &ie) {
			ie.Msg = s.Redact(ie.Msg)
		}
	}
	return p, err
}

func (s *Site) downloadOnce(ctx context.Context, link string) (Payload, bool, error) {
	d := s.def.Download
	v := newVars(s.config)
	v.run = newRun(ctx)
	v.DownloadUri = downloadURI(link)
	// The release's link: built from a secret setting when its field is.
	linkSecret := s.secretLinks
	var hdr http.Header
	if d != nil && len(d.Headers) > 0 {
		h, err := headers(d.Headers, v)
		if err != nil {
			return Payload{}, false, &indexer.Error{Kind: indexer.KindOther, Msg: err.Error()}
		}
		hdr = h
	} else if s.sameSite(link) {
		h, err := headers(s.def.Search.Headers, v)
		if err != nil {
			return Payload{}, false, &indexer.Error{Kind: indexer.KindOther, Msg: err.Error()}
		}
		hdr = h
	}

	var before *answer
	if d != nil && d.Before != nil {
		a, out, err := s.before(ctx, link, v, hdr)
		if out || err != nil {
			return Payload{}, out, err
		}
		before = a
	}
	if d != nil && d.InfoHash != nil {
		page := before
		if page == nil || !d.InfoHash.UseBeforeResponse {
			a, err := s.do(ctx, request{method: http.MethodGet, url: link, headers: hdr, follow: true, purpose: forFile, secret: s.secretLinks}, maxPageBytes, false)
			if err != nil {
				return Payload{}, false, err
			}
			page = a
		}
		return s.magnetFrom(page, v)
	}
	if d != nil && len(d.Selectors) > 0 {
		page, err := s.do(ctx, request{method: http.MethodGet, url: link, headers: hdr, follow: true, purpose: forFile, secret: s.secretLinks}, maxPageBytes, false)
		if err != nil {
			return Payload{}, false, err
		}
		doc, err := parseHTML(page.body)
		if err != nil {
			return Payload{}, false, &indexer.Error{Kind: indexer.KindOther, Msg: "the release's page could not be read"}
		}
		found := ""
		for i := range d.Selectors {
			val, ok, err := htmlValue(doc, &d.Selectors[i], v)
			if err == nil && ok && strings.TrimSpace(val) != "" {
				found = resolve(page.url, val)
				break
			}
		}
		if found == "" {
			if s.loggedOut(page, doc) {
				return Payload{}, true, nil
			}
			return Payload{}, false, &indexer.Error{Kind: indexer.KindOther, Msg: "the release's page names no download link"}
		}
		if strings.HasPrefix(strings.ToLower(found), "magnet:") {
			return Payload{Magnet: found}, false, nil
		}
		link = found
		// A link the page names: built from a secret setting when the
		// block's selectors are.
		linkSecret = s.secretBlock
		if !s.sameSite(link) {
			hdr = nil
		}
	}
	method := http.MethodGet
	if d != nil && strings.EqualFold(d.Method, "post") {
		method = http.MethodPost
	}
	r := request{method: method, url: link, headers: hdr, follow: true, purpose: forFile, secret: linkSecret}
	if method == http.MethodPost {
		u, err := url.Parse(link)
		if err == nil {
			r.form = u.RawQuery
			u.RawQuery = ""
			r.url = u.String()
		}
	}
	a, err := s.do(ctx, r, maxDownloadBytes, true)
	var mr *errMagnet
	if errors.As(err, &mr) {
		return Payload{Magnet: mr.magnet}, false, nil
	}
	if err != nil {
		return Payload{}, false, err
	}
	if isFile(a.body) {
		return Payload{Body: a.body, Name: fileName(a)}, false, nil
	}
	if m := magnetIn(a.body); m != "" {
		return Payload{Magnet: m}, false, nil
	}
	if isPage(a) {
		doc, err := parseHTML(s.decode(a.body))
		if err == nil && s.def.HasLogin() && (a.moved || loginForm(doc)) {
			// Sent elsewhere, or to a login form: the session is gone.
			return Payload{}, true, nil
		}
		what := "a page"
		if t := titleRE.FindSubmatch(a.body); t != nil {
			what = fmt.Sprintf("a page (%q)", clip(normalizeSpace(string(t[1])), 60))
		} else if err == nil {
			what = fmt.Sprintf("a page (%q)", clip(normalizeSpace(textOf(doc)), 60))
		}
		return Payload{}, false, &indexer.Error{Kind: indexer.KindOther, Msg: "the site answered this release's link with " + what + ", not a file"}
	}
	return Payload{Body: a.body, Name: fileName(a)}, false, nil
}

// before sends the download block's request before the file is fetched.
func (s *Site) before(ctx context.Context, link string, v *Vars, hdr http.Header) (*answer, bool, error) {
	b := s.def.Download.Before
	path := b.Path
	if b.PathSelector != nil {
		page, err := s.do(ctx, request{method: http.MethodGet, url: link, headers: hdr, follow: true, purpose: forFile, secret: s.secretLinks}, maxPageBytes, false)
		if err != nil {
			return nil, false, err
		}
		doc, err := parseHTML(page.body)
		if err != nil {
			return nil, false, &indexer.Error{Kind: indexer.KindOther, Msg: "the release's page could not be read"}
		}
		val, ok, err := htmlValue(doc, b.PathSelector, v)
		if err != nil || !ok || val == "" {
			if s.loggedOut(page, doc) {
				return nil, true, nil
			}
			return nil, false, &indexer.Error{Kind: indexer.KindOther, Msg: "the release's page does not name the request to send before the file"}
		}
		path = resolve(page.url, val)
	} else {
		p, err := render(path, v)
		if err != nil {
			return nil, false, &indexer.Error{Kind: indexer.KindOther, Msg: err.Error()}
		}
		path = s.resolve(p)
	}
	q, err := s.query(b.Inputs, v, true, b.QuerySeparator)
	if err != nil {
		return nil, false, &indexer.Error{Kind: indexer.KindOther, Msg: err.Error()}
	}
	r := request{method: http.MethodGet, url: withQuery(path, q), headers: hdr, follow: true, secret: s.secretBlock}
	if strings.EqualFold(b.Method, "post") {
		r = request{method: http.MethodPost, url: path, form: q, headers: hdr, follow: true, secret: s.secretBlock}
	}
	a, err := s.do(ctx, r, maxPageBytes, false)
	return a, false, err
}

// magnetFrom builds a magnet from the info hash and the title a page shows.
func (s *Site) magnetFrom(page *answer, v *Vars) (Payload, bool, error) {
	ih := s.def.Download.InfoHash
	doc, err := parseHTML(page.body)
	if err != nil || ih.Hash == nil {
		return Payload{}, false, &indexer.Error{Kind: indexer.KindOther, Msg: "the release's page could not be read"}
	}
	hash, ok, err := htmlValue(doc, ih.Hash, v)
	if err != nil || !ok || infoHash(hash) == "" {
		if s.loggedOut(page, doc) {
			return Payload{}, true, nil
		}
		return Payload{}, false, &indexer.Error{Kind: indexer.KindOther, Msg: "the release's page shows no info hash"}
	}
	q := url.Values{"xt": {"urn:btih:" + infoHash(hash)}}
	if ih.Title != nil {
		if title, ok, err := htmlValue(doc, ih.Title, v); err == nil && ok && title != "" {
			q.Set("dn", title)
		}
	}
	return Payload{Magnet: "magnet:?" + q.Encode()}, false, nil
}

// downloadURI is a link as the download block's templates read it.
func downloadURI(link string) *DownloadURI {
	d := &DownloadURI{AbsoluteUri: link, Query: map[string]string{}}
	u, err := url.Parse(link)
	if err != nil {
		return d
	}
	d.AbsolutePath, d.Host, d.Scheme = u.EscapedPath(), u.Host, u.Scheme
	d.PathAndQuery = u.EscapedPath()
	if u.RawQuery != "" {
		d.PathAndQuery += "?" + u.RawQuery
	}
	for k, vs := range u.Query() {
		if len(vs) > 0 {
			d.Query[k] = vs[0]
		}
	}
	return d
}

// isFile reports whether a body is a release file: a .torrent (a bencoded
// dictionary: d, then a length-prefixed key such as 8:announce or 4:info) or
// an NZB.
func isFile(b []byte) bool {
	t := bytes.TrimLeft(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), " \t\r\n")
	if len(t) > 2 && t[0] == 'd' && t[1] >= '1' && t[1] <= '9' {
		if i := bytes.IndexByte(t[:min(len(t), 8)], ':'); i > 1 {
			return true
		}
	}
	return bytes.Contains(bytes.ToLower(t[:min(len(t), 4096)]), []byte("<nzb"))
}

// magnetIn is a magnet a body is, or "".
func magnetIn(b []byte) string {
	t := strings.TrimSpace(string(b[:min(len(b), 64<<10)]))
	if strings.HasPrefix(strings.ToLower(t), "magnet:?") && !strings.ContainsAny(t, " \n<") {
		return t
	}
	return ""
}

// loginForm reports whether a page asks for a password.
func loginForm(doc *html.Node) bool {
	n, _ := queryFirst(doc, `input[type="password" i]`)
	return n != nil
}

// isPage reports whether an answer is a web page rather than a file.
func isPage(a *answer) bool {
	ct := strings.ToLower(a.header.Get("Content-Type"))
	if strings.HasPrefix(ct, "text/html") {
		return true
	}
	head := strings.ToLower(strings.TrimSpace(string(a.body[:min(len(a.body), 512)])))
	return strings.HasPrefix(head, "<!doctype html") || strings.HasPrefix(head, "<html")
}

// fileName is the name the site gave a file it sent.
func fileName(a *answer) string {
	if _, params, err := mime.ParseMediaType(a.header.Get("Content-Disposition")); err == nil {
		return params["filename"]
	}
	return ""
}
