package sitedef

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// JSON answers are read with paths, as the format writes them:
//
//	data.torrents          a key, then a key
//	files[0].name          an item of a list
//	$[0].id, $.total       from the answer's root
//	..title                the parent row's key (a row of rows.multiple)
//
// and a path may carry filters, which keep or drop what it selects:
//
//	data:not(promo.factor:contains(1))   the rows whose promo.factor lacks 1
//	$:has(user:contains(name))           the rows whose user holds name
//
// A value is read as text: a string as it is, a number as written, a boolean
// as True or False, null as nothing, a list or an object as its JSON.

// jsonSel is a parsed JSON selector: a path and its filters.
type jsonSel struct {
	path    string
	filters []jsonFilter
}

type jsonFilter struct {
	name string // has | not | contains
	arg  string
	sel  *jsonSel // has, not
}

// parseJSONSel reads a JSON selector.
func parseJSONSel(s string) (*jsonSel, error) {
	s = strings.TrimSpace(s)
	i := strings.IndexByte(s, ':')
	if i < 0 {
		return &jsonSel{path: s}, nil
	}
	out := &jsonSel{path: s[:i]}
	rest := s[i:]
	for rest != "" {
		if rest[0] != ':' {
			return nil, fmt.Errorf("the JSON selector %q has %q where a filter should start", s, clip(rest, 20))
		}
		open := strings.IndexByte(rest, '(')
		if open < 0 {
			return nil, fmt.Errorf("the JSON selector %q has a filter without parentheses", s)
		}
		name := rest[1:open]
		depth, end := 0, -1
		for j := open; j < len(rest); j++ {
			switch rest[j] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					end = j
				}
			}
			if end >= 0 {
				break
			}
		}
		if end < 0 {
			return nil, fmt.Errorf("the JSON selector %q has an unclosed filter", s)
		}
		arg := rest[open+1 : end]
		f := jsonFilter{name: name, arg: arg}
		switch name {
		case "has", "not":
			sub, err := parseJSONSel(arg)
			if err != nil {
				return nil, err
			}
			f.sel = sub
		case "contains":
			f.arg = strings.Trim(arg, `"'`)
		default:
			return nil, fmt.Errorf("the JSON selector %q uses :%s, which the engine does not know", s, name)
		}
		out.filters = append(out.filters, f)
		rest = rest[end+1:]
	}
	return out, nil
}

// selectOne resolves the selector from a token (parent is the row a
// rows.multiple row came from); ok is false when it selects nothing or a
// filter drops it.
func (s *jsonSel) selectOne(tok, parent any) (any, bool) {
	v, ok := jsonPath(tok, parent, s.path)
	if !ok {
		return nil, false
	}
	return v, s.keeps(v, parent)
}

// keeps reports whether every filter keeps a token.
func (s *jsonSel) keeps(v, parent any) bool {
	for _, f := range s.filters {
		switch f.name {
		case "contains":
			if !strings.Contains(jsonText(v), f.arg) {
				return false
			}
		case "has":
			if _, ok := f.sel.selectOne(v, parent); !ok {
				return false
			}
		case "not":
			if _, ok := f.sel.selectOne(v, parent); ok {
				return false
			}
		}
	}
	return true
}

var indexRE = regexp.MustCompile(`^([^\[]*)((?:\[\d+\])*)$`)

// jsonPath resolves a dotted path from tok; ".." at its start reads the
// parent row; "$" is tok itself.
func jsonPath(tok, parent any, path string) (any, bool) {
	path = strings.TrimSpace(path)
	if strings.HasPrefix(path, "..") {
		if parent == nil {
			return nil, false
		}
		return jsonPath(parent, nil, path[2:])
	}
	path = strings.TrimPrefix(path, "$")
	path = strings.TrimPrefix(path, ".")
	cur := tok
	if path == "" {
		return cur, true
	}
	for _, seg := range strings.Split(path, ".") {
		m := indexRE.FindStringSubmatch(seg)
		if m == nil {
			return nil, false
		}
		if m[1] != "" {
			obj, ok := cur.(map[string]any)
			if !ok {
				return nil, false
			}
			if cur, ok = obj[m[1]]; !ok {
				return nil, false
			}
		}
		for _, idx := range strings.Split(strings.Trim(m[2], "[]"), "][") {
			if idx == "" {
				continue
			}
			n, _ := strconv.Atoi(idx)
			list, ok := cur.([]any)
			if !ok || n >= len(list) {
				return nil, false
			}
			cur = list[n]
		}
	}
	return cur, true
}

// isoDateRE is a JSON string the format's original reader took for a date: an
// ISO 8601 time with a T.
var isoDateRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})?$`)

// jsonText is a token as text. An ISO time is written month/day/year
// hours:minutes:seconds, in UTC: definitions read JSON times in that form —
// how the reader the format grew up with printed a time it parsed — and parse
// them with MM/dd/yyyy HH:mm:ss.
func jsonText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		if isoDateRE.MatchString(x) {
			layout := "2006-01-02T15:04:05.999999999"
			if strings.HasSuffix(x, "Z") || strings.LastIndexAny(x, "+-") > 10 {
				layout += "Z07:00"
			}
			if t, err := time.Parse(layout, x); err == nil {
				return t.UTC().Format("01/02/2006 15:04:05")
			}
		}
		return x
	case json.Number:
		return x.String()
	case bool:
		if x {
			return "True"
		}
		return "False"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}
