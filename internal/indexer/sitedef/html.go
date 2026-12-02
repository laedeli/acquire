package sitedef

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
)

// Pages are read with CSS selectors. A field's selector is matched among the
// row's descendants, as a page's own querySelector would; a selector that
// starts with :root is matched from the top of the document instead, the row
// notwithstanding — the format's way to read something outside the rows.

var (
	selectorMu    sync.Mutex
	selectorCache = map[string]cascadia.SelectorGroup{}
)

// compileCSS compiles a selector once.
func compileCSS(sel string) (cascadia.SelectorGroup, error) {
	selectorMu.Lock()
	defer selectorMu.Unlock()
	if s, ok := selectorCache[sel]; ok {
		return s, nil
	}
	s, err := cascadia.ParseGroup(cssRewrite(sel))
	if err != nil {
		return nil, fmt.Errorf("the selector %q does not parse: %v", clip(sel, 80), err)
	}
	if len(selectorCache) > 4096 {
		selectorCache = map[string]cascadia.SelectorGroup{}
	}
	selectorCache[sel] = s
	return s, nil
}

// scopeAttr marks the node a :scope selector is matched from.
const scopeAttr = "acquire-scope"

var unquotedContains = regexp.MustCompile(`:(contains|containsOwn)\(\s*([^"'\s)][^)]*?)\s*\)`)

// cssRewrite turns what the format's selectors write beyond what the selector
// engine reads into what it reads: :scope, the node the selector is matched
// from, is that node marked; :contains(two words) unquoted is quoted.
func cssRewrite(sel string) string {
	sel = strings.ReplaceAll(sel, ":scope", "["+scopeAttr+"]")
	return unquotedContains.ReplaceAllString(sel, `:$1("$2")`)
}

// withScope runs f with n marked as the :scope of sel, when sel has one.
func withScope(n *html.Node, sel string, f func()) {
	if !strings.Contains(sel, ":scope") {
		f()
		return
	}
	n.Attr = append(n.Attr, html.Attribute{Key: scopeAttr})
	defer func() {
		for i, a := range n.Attr {
			if a.Key == scopeAttr {
				n.Attr = append(n.Attr[:i], n.Attr[i+1:]...)
				break
			}
		}
	}()
	f()
}

// docOf is the document n is in: its topmost node.
func docOf(n *html.Node) *html.Node {
	for n.Parent != nil {
		n = n.Parent
	}
	return n
}

// queryFirst is the first node a selector picks from n's descendants, or
// from the whole document for a :root selector; nil when there is none.
func queryFirst(n *html.Node, sel string) (*html.Node, error) {
	sel = strings.TrimSpace(sel)
	g, err := compileCSS(sel)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(sel, ":root") {
		n = docOf(n)
	}
	var out *html.Node
	withScope(n, sel, func() { out = cascadia.Query(n, g) })
	return out, nil
}

// queryAll are every node a selector picks from n's descendants, or from the
// whole document for a :root selector.
func queryAll(n *html.Node, sel string) ([]*html.Node, error) {
	sel = strings.TrimSpace(sel)
	g, err := compileCSS(sel)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(sel, ":root") {
		n = docOf(n)
	}
	var out []*html.Node
	withScope(n, sel, func() { out = cascadia.QueryAll(n, g) })
	return out, nil
}

// matchesOrHolds reports whether n matches a selector or holds a node that
// does: a case block's test.
func matchesOrHolds(n *html.Node, sel string) (bool, error) {
	g, err := compileCSS(strings.TrimSpace(sel))
	if err != nil {
		return false, err
	}
	if g.Match(n) {
		return true, nil
	}
	m, err := queryFirst(n, sel)
	return m != nil, err
}

// textOf is every text below n, in order: what a page shows of it, scripts
// included, as the format reads it.
func textOf(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// attrOf is an attribute's value, its name in any case; ok is false when n
// has no such attribute.
func attrOf(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val, true
		}
	}
	return "", false
}

// cloneTree copies n and everything below it, detached: a field that removes
// parts of its selection must not change what the next field reads.
func cloneTree(n *html.Node) *html.Node {
	c := &html.Node{Type: n.Type, DataAtom: n.DataAtom, Data: n.Data, Namespace: n.Namespace, Attr: append([]html.Attribute(nil), n.Attr...)}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		c.AppendChild(cloneTree(ch))
	}
	return c
}

// removeMatching drops every node below n that a selector picks.
func removeMatching(n *html.Node, sel string) error {
	nodes, err := queryAll(n, sel)
	if err != nil {
		return err
	}
	for _, m := range nodes {
		if m.Parent != nil {
			m.Parent.RemoveChild(m)
		}
	}
	return nil
}

// parseHTML reads a page.
func parseHTML(body []byte) (*html.Node, error) {
	return html.Parse(bytes.NewReader(body))
}

// parseXML reads an XML answer into the same tree a page makes, so the same
// selectors read it: element and attribute names by their local name in lower
// case — a selector's names are matched in lower case — and character data as
// text.
func parseXML(body []byte) (*html.Node, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	// Lenient about entities and stray ampersands, which feeds carry; not
	// about elements: an XML <link> holds text, unlike an HTML one.
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	doc := &html.Node{Type: html.DocumentNode}
	cur := doc
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if doc.FirstChild == nil {
				return nil, fmt.Errorf("the answer is not XML: %v", err)
			}
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &html.Node{Type: html.ElementNode, Data: strings.ToLower(t.Name.Local)}
			for _, a := range t.Attr {
				n.Attr = append(n.Attr, html.Attribute{Key: strings.ToLower(a.Name.Local), Val: a.Value})
			}
			cur.AppendChild(n)
			cur = n
		case xml.EndElement:
			if cur.Parent != nil {
				cur = cur.Parent
			}
		case xml.CharData:
			cur.AppendChild(&html.Node{Type: html.TextNode, Data: string(t)})
		}
	}
	return doc, nil
}
