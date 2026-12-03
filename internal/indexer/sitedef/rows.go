package sitedef

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/html"

	"github.com/laedeli/acquire/internal/release"
)

// Row is one result as the definition reads it: every field the format
// gives a meaning to, before it becomes acquire's release.
type Row struct {
	Title, Description           string
	Details, Download, Magnet    string
	InfoHash                     string
	Size                         int64
	Files, Grabs                 int
	Seeders, Leechers            int
	Date                         time.Time
	Categories                   []int
	IMDBID                       string
	TVDBID, TMDBID               int64
	DownloadFactor, UploadFactor float64
	MinimumRatio                 float64
	MinimumSeedTime              int64
	Poster                       string
}

// Protocol is what the format's sites hand out: torrents. The format has no
// word for another; a site whose file turns out to be an NZB is told by the
// file itself when it is fetched.
const Protocol = "torrent"

// Release is a row as acquire's release. Peers are seeders and leechers
// together, as torznab counts them. The guid is the release's page when the
// definition reads one; else a hash (SHA-256, hex) of its file's link — or of
// its magnet, or its info hash —, never the link itself, which may carry the
// source's passkey.
func (row Row) Release(id int64, name string) release.Release {
	r := release.Release{
		Protocol: Protocol, Title: strings.TrimSpace(row.Title), Indexer: name, IndexerID: id,
		Size: row.Size, Seeders: row.Seeders, Peers: row.Seeders + row.Leechers,
		InfoHash: row.InfoHash, Link: row.Download, Magnet: row.Magnet, PubDate: row.Date,
		IMDBID: row.IMDBID, TVDBID: row.TVDBID, TMDBID: row.TMDBID,
		Categories: append([]int(nil), row.Categories...),
	}
	if r.InfoHash == "" && r.Magnet != "" {
		r.InfoHash = infoHash(r.Magnet)
	}
	r.Details = row.Details
	r.FromDefinition = true
	switch {
	case row.Details != "":
		r.GUID = row.Details
	case row.Download != "":
		r.GUID = hashOf(row.Download)
	case row.Magnet != "":
		r.GUID = hashOf(row.Magnet)
	default:
		r.GUID = hashOf(row.InfoHash)
	}
	return r
}

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// errNotFound is a field whose selector picked nothing.
var errNotFound = errors.New("its selector matched nothing")

// blockValue reads one selector block: its text template, or what raw reads
// off the row; a block that finds nothing gives its default when optional.
// Either goes through the block's filters.
func blockValue(b *Selector, v *Vars, raw func(sel string) (string, bool, error)) (string, bool, error) {
	if b.Text.Set {
		s, err := render(b.Text.Value, v)
		if err != nil {
			return "", false, err
		}
		s, err = applyFilters(s, b.Filters, v)
		return s, err == nil, err
	}
	sel := ""
	if b.Selector != "" {
		s, err := render(b.Selector, v)
		if err != nil {
			return "", false, err
		}
		sel = s
	}
	val, found, err := raw(sel)
	if err != nil {
		return "", false, err
	}
	if !found {
		if !b.Default.Set {
			return "", false, nil
		}
		d, err := render(b.Default.Value, v)
		if err != nil {
			return "", false, err
		}
		val = d
	}
	val, err = applyFilters(normalizeSpace(val), b.Filters, v)
	return val, err == nil, err
}

// htmlValue reads a block off a page node.
func htmlValue(n *html.Node, b *Selector, v *Vars) (string, bool, error) {
	return blockValue(b, v, func(sel string) (string, bool, error) {
		node := n
		if sel != "" {
			m, err := queryFirst(n, sel)
			if err != nil {
				return "", false, err
			}
			if m == nil {
				return "", false, nil
			}
			node = m
		}
		if b.Remove != "" {
			node = cloneTree(node)
			if err := removeMatching(node, b.Remove); err != nil {
				return "", false, err
			}
		}
		if len(b.Case) > 0 {
			for _, kv := range b.Case {
				ok := kv.Key == "*"
				if !ok {
					var err error
					if ok, err = matchesOrHolds(node, kv.Key); err != nil {
						return "", false, err
					}
				}
				if ok {
					s, err := render(kv.Value, v)
					return s, err == nil, err
				}
			}
			return "", false, nil
		}
		if b.Attribute != "" {
			a, ok := attrOf(node, b.Attribute)
			return a, ok, nil
		}
		return textOf(node), true, nil
	})
}

// jsonValue reads a block off a JSON row (parent: the row it came from, for a
// row of rows.multiple).
func jsonValue(tok, parent any, b *Selector, v *Vars) (string, bool, error) {
	return blockValue(b, v, func(sel string) (string, bool, error) {
		cur := tok
		if sel != "" {
			js, err := parseJSONSel(sel)
			if err != nil {
				return "", false, err
			}
			val, ok := js.selectOne(tok, parent)
			if !ok {
				return "", false, nil
			}
			cur = val
		}
		s := jsonText(cur)
		if len(b.Case) > 0 {
			for _, kv := range b.Case {
				if kv.Key == "*" || kv.Key == s {
					out, err := render(kv.Value, v)
					return out, err == nil, err
				}
			}
			return "", false, nil
		}
		return s, true, nil
	})
}

// readRow reads a row's fields in order into a Row; read reads one block.
// Each field's value is the variable .Result.<name> for the fields after it.
// A field that cannot be read — its selector matched nothing, an attribute
// is not there, a filter failed — is empty, as the format's reference reads
// it, optional or not: the row stands or falls by what a release cannot do
// without (essential).
func (d *Definition) readRow(read func(b *Selector, v *Vars) (string, bool, error), v *Vars, base *url.URL) (*Row, error) {
	r := &Row{DownloadFactor: 1, UploadFactor: 1}
	var why map[string]error
	for i := range d.Search.Fields {
		if err := v.run.stopped(); err != nil {
			return nil, err
		}
		f := &d.Search.Fields[i]
		name := fieldName(f.Name)
		val, found, err := read(&f.Block, v)
		if err != nil && stopError(err) {
			return nil, err
		}
		if err != nil || !found {
			if err == nil {
				err = errNotFound
			}
			if why == nil {
				why = map[string]error{}
			}
			if why[name] == nil {
				why[name] = fmt.Errorf("field %s: %w", f.Name, err)
			}
			val = ""
		}
		v.Result[name] = val
		r.set(d, name, fieldModifiers(f.Name), val, base)
	}
	if err := r.essential(why); err != nil {
		return nil, err
	}
	return r, nil
}

// essential says why a row is no release, or nil: it has no title, or
// nothing to fetch — no file, magnet or info hash. why tells what kept a
// field empty.
func (r *Row) essential(why map[string]error) error {
	lacks := func(what string, fields ...string) error {
		for _, f := range fields {
			if why[f] != nil {
				return fmt.Errorf("%s: %w", what, why[f])
			}
		}
		return errors.New(what)
	}
	if strings.TrimSpace(r.Title) == "" {
		return lacks("no title", "title")
	}
	if r.Download == "" && r.Magnet == "" && r.InfoHash == "" {
		return lacks("nothing to fetch (no file, magnet or info hash)", "download", "magnet", "infohash")
	}
	return nil
}

// set gives a field's value its meaning.
func (r *Row) set(d *Definition, name string, mods []string, val string, base *url.URL) {
	appendMod := false
	noAppend := false
	for _, m := range mods {
		appendMod = appendMod || m == "append"
		noAppend = noAppend || m == "noappend"
	}
	switch name {
	case "title":
		if appendMod {
			r.Title += val
		} else {
			r.Title = val
		}
	case "description":
		if appendMod {
			r.Description += val
		} else {
			r.Description = val
		}
	case "details", "comments":
		if val != "" && (name == "details" || r.Details == "") {
			r.Details = resolve(base, val)
		}
	case "download":
		if val == "" {
			return
		}
		if strings.HasPrefix(strings.ToLower(val), "magnet:") {
			r.Magnet = val
			return
		}
		r.Download = resolve(base, val)
	case "magnet":
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(val)), "magnet:") {
			r.Magnet = strings.TrimSpace(val)
		}
	case "infohash":
		r.InfoHash = infoHash(val)
	case "size":
		r.Size = parseSize(val)
	case "files":
		r.Files = parseCount(val)
	case "grabs":
		r.Grabs = parseCount(val)
	case "seeders":
		r.Seeders = parseCount(val)
	case "leechers":
		r.Leechers = parseCount(val)
	case "date", "publishdate":
		if t, ok := parseDate(val); ok {
			r.Date = t
		}
	case "category", "categorydesc":
		cats := d.standardOf(val, name == "categorydesc")
		if len(cats) == 0 {
			return
		}
		if noAppend || r.Categories == nil {
			r.Categories = cats
			return
		}
		for _, c := range cats {
			if !containsInt(r.Categories, c) {
				r.Categories = append(r.Categories, c)
			}
		}
	case "imdb", "imdbid":
		if id := imdbID(val); id != "" {
			r.IMDBID = id
		}
	case "tvdbid":
		r.TVDBID = numericID(val)
	case "tmdbid":
		r.TMDBID = numericID(val)
	case "downloadvolumefactor":
		if val != "" {
			r.DownloadFactor = parseFactor(val)
		}
	case "uploadvolumefactor":
		if val != "" {
			r.UploadFactor = parseFactor(val)
		}
	case "minimumratio":
		r.MinimumRatio = parseFactor(val)
	case "minimumseedtime":
		r.MinimumSeedTime = int64(parseCount(val))
	case "poster":
		if val != "" {
			r.Poster = resolve(base, val)
		}
	}
}

func containsInt(list []int, n int) bool {
	for _, x := range list {
		if x == n {
			return true
		}
	}
	return false
}

// resolve makes a link the site wrote absolute, against its chosen link.
func resolve(base *url.URL, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || base == nil {
		return ref
	}
	u, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return base.ResolveReference(u).String()
}

// ── the rows of an answer ──────────────────────────────────────────────────

// htmlRows are the rows of a page (or an XML answer) by the rows selector,
// each joined with the after rows that follow it.
func htmlRows(doc *html.Node, rows Rows, v *Vars) ([]*html.Node, error) {
	sel, err := render(rows.Selector, v)
	if err != nil {
		return nil, err
	}
	found, err := queryAll(doc, sel)
	if err != nil {
		return nil, err
	}
	if len(found) > maxRows*(1+max(rows.After, 0)) {
		found = found[:maxRows*(1+max(rows.After, 0))]
	}
	if rows.After <= 0 {
		return found, nil
	}
	var out []*html.Node
	for i := 0; i < len(found); i += 1 + rows.After {
		row := found[i]
		for j := 1; j <= rows.After && i+j < len(found); j++ {
			next := found[i+j]
			for c := next.FirstChild; c != nil; {
				following := c.NextSibling
				next.RemoveChild(c)
				row.AppendChild(c)
				c = following
			}
		}
		out = append(out, row)
	}
	return out, nil
}

// dateHeaders are the dates of the header rows above the rows
// (rows.dateheaders): for each row, the nearest preceding sibling that is or
// holds the header selector. One pass over the rows' parents, in document
// order — not a walk back from every row, which over a long page of rows
// under one header is quadratic.
func dateHeaders(rows []*html.Node, b *Selector, v *Vars) map[*html.Node]time.Time {
	out := map[*html.Node]time.Time{}
	isRow := map[*html.Node]bool{}
	var parents []*html.Node
	seen := map[*html.Node]bool{}
	for _, r := range rows {
		isRow[r] = true
		if p := r.Parent; p != nil && !seen[p] {
			seen[p] = true
			parents = append(parents, p)
		}
	}
	g, err := compileCSS(strings.TrimSpace(b.Selector))
	if err != nil {
		return out
	}
	for _, p := range parents {
		var current time.Time
		var have bool
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if isRow[c] {
				if have {
					out[c] = current
				}
				continue
			}
			hit, err := matchesOrHolds(c, b.Selector)
			if err != nil || !hit {
				continue
			}
			b2 := *b
			if g.Match(c) {
				b2.Selector = ""
			}
			current, have = time.Time{}, false
			if val, ok, err := htmlValue(c, &b2, v); err == nil && ok {
				current, have = parseDate(val)
			}
		}
	}
	return out
}

// jsonRow is one row of a JSON answer and the row it came from.
type jsonRow struct {
	tok, parent any
}

// jsonRows are the rows of a JSON answer: what the rows selector selects,
// filtered; with rows.attribute, that key of each; with rows.multiple, every
// item of it, each a row of its own whose .. is the row it came from.
func jsonRows(root any, rows Rows, v *Vars) ([]jsonRow, error) {
	sel, err := render(rows.Selector, v)
	if err != nil {
		return nil, err
	}
	js, err := parseJSONSel(sel)
	if err != nil {
		return nil, err
	}
	tok, ok := jsonPath(root, nil, js.path)
	if !ok {
		return nil, nil
	}
	var items []any
	switch x := tok.(type) {
	case []any:
		items = x
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			items = append(items, x[k])
		}
	}
	var out []jsonRow
	for _, it := range items {
		if len(out) >= maxRows {
			break
		}
		if !js.keeps(it, nil) {
			continue
		}
		if rows.Attribute == "" {
			out = append(out, jsonRow{tok: it})
			continue
		}
		obj, _ := it.(map[string]any)
		a, ok := obj[rows.Attribute]
		if !ok || a == nil {
			continue // missing: no result here, whether or not the definition says so
		}
		if rows.Multiple {
			list, _ := a.([]any)
			for _, sub := range list {
				if len(out) >= maxRows {
					break
				}
				out = append(out, jsonRow{tok: sub, parent: it})
			}
			continue
		}
		out = append(out, jsonRow{tok: a, parent: it})
	}
	return out, nil
}

// andMatch reports whether a title holds every word of the keywords (the
// andmatch row filter); limit, when above zero, reads only that many
// characters of the keywords.
func andMatch(title, keywords string, limit int) bool {
	if limit > 0 && len(keywords) > limit {
		keywords = keywords[:limit]
	}
	words := strings.FieldsFunc(strings.ToLower(keywords), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	t := strings.ToLower(title)
	for _, w := range words {
		if !strings.Contains(t, w) {
			return false
		}
	}
	return true
}
