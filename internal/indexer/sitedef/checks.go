package sitedef

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// compileChecks compile what a definition writes before anything is asked:
// every template, every expression of a regexp or re_replace filter, every
// selector that is not a template. What does not compile is a reason the
// definition is not run, rather than a search that fails at its first row.
func compileChecks(d *Definition, root *yaml.Node) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, n := range templates(root) {
		if _, err := compileTemplate(n.Value); err != nil {
			add(fmt.Sprintf("line %d: %v", n.Line, err))
		}
	}
	for _, f := range d.allFilters() {
		if (f.Name == "regexp" || f.Name == "re_replace") && !strings.Contains(f.Arg(0), "{{") {
			if _, err := compileRegex(f.Arg(0)); err != nil {
				add(err.Error())
			}
		}
		if (f.Name == "dateparse" || f.Name == "timeparse") && !strings.Contains(f.Arg(0), "{{") {
			if _, err := dateLayout(f.Arg(0)); err != nil {
				add(err.Error())
			}
		}
	}
	css := func(where, sel string) {
		if sel == "" || strings.Contains(sel, "{{") {
			return
		}
		if _, err := compileCSS(strings.TrimSpace(sel)); err != nil {
			add(where + ": " + err.Error())
		}
	}
	jsonSelector := func(where, sel string) {
		if sel == "" || strings.Contains(sel, "{{") {
			return
		}
		if _, err := parseJSONSel(sel); err != nil {
			add(where + ": " + err.Error())
		}
	}
	// The rows and fields are read as JSON when every path answers JSON.
	rowSel := css
	if d.json {
		rowSel = jsonSelector
	}
	rowSel("rows", d.Search.Rows.Selector)
	for _, f := range d.Search.Fields {
		rowSel("field "+f.Name, f.Block.Selector)
		if !d.json {
			css("field "+f.Name+" remove", f.Block.Remove)
			for _, kv := range f.Block.Case {
				if kv.Key != "*" {
					css("field "+f.Name+" case", kv.Key)
				}
			}
		}
	}
	if d.Search.Rows.Count != nil {
		rowSel("rows count", d.Search.Rows.Count.Selector)
	}
	if d.Search.Rows.DateHeaders != nil {
		css("rows dateheaders", d.Search.Rows.DateHeaders.Selector)
	}
	for _, e := range d.Search.Error {
		css("search error", e.Selector)
	}
	if l := d.Login; l != nil {
		css("login form", l.Form)
		for _, e := range l.Error {
			css("login error", e.Selector)
		}
		if l.Test != nil {
			css("login test", l.Test.Selector)
		}
		for _, si := range append(append(NamedSelectors(nil), l.SelectorInputs...), l.GetSelectorInputs...) {
			css("login input "+si.Name, si.Block.Selector)
		}
	}
	if dl := d.Download; dl != nil {
		for _, sel := range dl.Selectors {
			css("download selector", sel.Selector)
		}
		if dl.InfoHash != nil {
			for _, b := range []*Selector{dl.InfoHash.Hash, dl.InfoHash.Title} {
				if b != nil {
					css("download infohash", b.Selector)
				}
			}
		}
		if dl.Before != nil && dl.Before.PathSelector != nil {
			css("download before", dl.Before.PathSelector.Selector)
		}
	}
	return out
}
