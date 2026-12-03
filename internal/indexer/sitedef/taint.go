package sitedef

import (
	"strings"
)

// A secret setting a template changes — escapes it again, encodes it — is
// no longer its value, and a match of the value would miss it. So the
// engine knows which of its requests were built from a secret setting at
// all: a template that reads one, or reads a field whose own templates do,
// taints what it builds. A tainted request goes to the site's hosts alone.

// secretTemplate reports whether a template reads a secret setting, or the
// settings as a whole.
func (s *Site) secretTemplate(text string) bool {
	if !strings.Contains(text, ".Config") {
		return false
	}
	refs := configRef.FindAllStringSubmatch(text, -1)
	for _, m := range refs {
		if s.secretNames[m[1]+m[2]] {
			return true
		}
	}
	// .Config read whole (range .Config, index .Config $name): any of them.
	return strings.Count(text, ".Config") > len(refs)
}

// secretPairs reports whether any value of inputs reads a secret setting.
func (s *Site) secretPairs(p Pairs) bool {
	for _, kv := range p {
		if s.secretTemplate(kv.Value) {
			return true
		}
	}
	return false
}

// blockTexts are every template text of a selector block.
func blockTexts(b *Selector) []string {
	if b == nil {
		return nil
	}
	out := []string{b.Selector, b.Text.Value, b.Default.Value}
	for _, kv := range b.Case {
		out = append(out, kv.Value)
	}
	for _, f := range b.Filters {
		out = append(out, f.Args...)
	}
	return out
}

// secretFields are the fields whose value is built from a secret setting: a
// field whose templates read one, or read (.Result) a field that is.
func (s *Site) secretFields() map[string]bool {
	out := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for i := range s.def.Search.Fields {
			f := &s.def.Search.Fields[i]
			name := fieldName(f.Name)
			if out[name] {
				continue
			}
			for _, t := range blockTexts(&f.Block) {
				if s.secretTemplate(t) || readsField(t, out) {
					out[name], changed = true, true
					break
				}
			}
		}
	}
	return out
}

// readsField reports whether a template reads one of fields.
func readsField(text string, fields map[string]bool) bool {
	for name := range fields {
		if strings.Contains(text, ".Result."+name) || strings.Contains(text, `.Result "`+name+`"`) {
			return true
		}
	}
	return false
}

// secretDownloadBlock reports whether the download block builds a request
// from a secret setting: its request before the file, its selectors.
func (s *Site) secretDownloadBlock() bool {
	d := s.def.Download
	if d == nil {
		return false
	}
	var texts []string
	if b := d.Before; b != nil {
		texts = append(texts, b.Path)
		for _, kv := range b.Inputs {
			texts = append(texts, kv.Value)
		}
		texts = append(texts, blockTexts(b.PathSelector)...)
	}
	for i := range d.Selectors {
		texts = append(texts, blockTexts(&d.Selectors[i])...)
	}
	for _, t := range texts {
		if s.secretTemplate(t) {
			return true
		}
	}
	return false
}
