package sitedef

import (
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/dlclark/regexp2"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// The filters a value can go through, by name.
var filterNames = map[string]bool{
	"querystring": true, "timeparse": true, "dateparse": true, "regexp": true, "re_replace": true,
	"split": true, "replace": true, "trim": true, "prepend": true, "append": true,
	"tolower": true, "toupper": true, "urldecode": true, "urlencode": true,
	"htmldecode": true, "htmlencode": true, "timeago": true, "reltime": true, "fuzzytime": true,
	"validfilename": true, "diacritics": true, "jsonjoinarray": true, "hexdump": true,
	"strdump": true, "validate": true,
}

func knownFilter(name string) bool { return filterNames[name] }

// regexTimeout bounds one match: the format's expressions run on a
// backtracking engine, and one written badly could otherwise take a site's
// answer hostage. A search's matches together are bounded too (regexBudget).
const regexTimeout = time.Second

var (
	regexMu    sync.Mutex
	regexCache = map[string]*regexp2.Regexp{}
)

// compileRegex compiles an expression of the format (.NET's syntax) once.
func compileRegex(pattern string) (*regexp2.Regexp, error) {
	regexMu.Lock()
	defer regexMu.Unlock()
	if re, ok := regexCache[pattern]; ok {
		return re, nil
	}
	re, err := regexp2.Compile(unicodeBlocks(pattern), regexp2.None)
	if err != nil {
		return nil, fmt.Errorf("the expression %q does not compile: %v", clip(pattern, 80), err)
	}
	re.MatchTimeout = regexTimeout
	if len(regexCache) > 4096 {
		regexCache = map[string]*regexp2.Regexp{}
	}
	regexCache[pattern] = re
	return re, nil
}

// namedBlocks are the Unicode blocks the format's expressions name as
// \p{IsName} — .NET's spelling, which the expression engine does not read —
// as ranges of code points.
var namedBlocks = map[string]string{
	"BasicLatin": `\u0000-\u007F`, "Latin1Supplement": `\u0080-\u00FF`, "LatinExtended-A": `\u0100-\u017F`,
	"LatinExtended-B": `\u0180-\u024F`, "GreekandCoptic": `\u0370-\u03FF`, "Greek": `\u0370-\u03FF`,
	"Cyrillic": `\u0400-\u04FF`, "CyrillicSupplement": `\u0500-\u052F`, "Armenian": `\u0530-\u058F`,
	"Hebrew": `\u0590-\u05FF`, "Arabic": `\u0600-\u06FF`, "Devanagari": `\u0900-\u097F`, "Thai": `\u0E00-\u0E7F`,
	"Georgian": `\u10A0-\u10FF`, "HangulJamo": `\u1100-\u11FF`, "GeneralPunctuation": `\u2000-\u206F`,
	"CJKSymbolsandPunctuation": `\u3000-\u303F`, "Hiragana": `\u3040-\u309F`, "Katakana": `\u30A0-\u30FF`,
	"CJKUnifiedIdeographsExtensionA": `\u3400-\u4DBF`, "CJKUnifiedIdeographs": `\u4E00-\u9FFF`,
	"HangulSyllables": `\uAC00-\uD7AF`, "CJKCompatibilityIdeographs": `\uF900-\uFAFF`,
	"HalfwidthandFullwidthForms": `\uFF00-\uFFEF`,
}

var namedBlockRE = regexp.MustCompile(`\\([pP])\{Is([A-Za-z0-9-]+)\}`)

// unicodeBlocks writes an expression's \p{IsBlock} as the block's range: in a
// character class the range itself, outside one a class of it (\P negated).
func unicodeBlocks(pattern string) string {
	if !strings.Contains(pattern, "{Is") {
		return pattern
	}
	var b strings.Builder
	inClass := false
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		if c == '\\' && i+1 < len(pattern) {
			if m := namedBlockRE.FindStringSubmatchIndex(pattern[i:]); m != nil && m[0] == 0 {
				name := pattern[i+m[4] : i+m[5]]
				if r, ok := namedBlocks[name]; ok {
					neg := pattern[i+m[2]] == 'P'
					switch {
					case inClass && !neg:
						b.WriteString(r)
					case !inClass && !neg:
						b.WriteString("[" + r + "]")
					case !inClass && neg:
						b.WriteString("[^" + r + "]")
					default:
						b.WriteString(pattern[i : i+m[1]])
					}
					i += m[1] - 1
					continue
				}
			}
			b.WriteByte(c)
			b.WriteByte(pattern[i+1])
			i++
			continue
		}
		switch c {
		case '[':
			inClass = true
		case ']':
			inClass = false
		}
		b.WriteByte(c)
	}
	return b.String()
}

// applyFilters runs a value through filters in order. An argument that is a
// template is rendered first: append " ({{ .Result.year }})".
func applyFilters(value string, filters []Filter, v *Vars) (string, error) {
	for _, f := range filters {
		args := make([]string, len(f.Args))
		for i, a := range f.Args {
			r, err := render(a, v)
			if err != nil {
				return "", err
			}
			args[i] = r
		}
		var run *runState
		if v != nil {
			run = v.run
		}
		out, err := applyFilter(f.Name, value, args, run)
		if err != nil {
			return "", fmt.Errorf("filter %s: %w", f.Name, err)
		}
		value = out
	}
	return value, nil
}

func arg(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

func applyFilter(name, value string, args []string, run *runState) (string, error) {
	if value == "" && name != "append" && name != "prepend" && name != "re_replace" {
		// A filter leaves nothing as nothing — an optional part that was
		// not there stays empty and fails nothing. Append and prepend add
		// their text, and an expression may match the empty value, as the
		// format's reference has them.
		return "", nil
	}
	switch name {
	case "querystring":
		u, err := url.Parse(strings.TrimSpace(value))
		if err != nil {
			return "", nil
		}
		return u.Query().Get(arg(args, 0)), nil
	case "dateparse", "timeparse":
		if strings.TrimSpace(value) == "" {
			return "", nil
		}
		t, err := parseWithLayout(value, arg(args, 0))
		if err != nil {
			// What the layout does not read goes on as it was, as the
			// format's reference passes it on: the date field reads it as
			// any date, or leaves the row without one.
			return value, nil
		}
		return t.Format(dateOut), nil
	case "timeago", "reltime":
		if strings.TrimSpace(value) == "" {
			return "", nil
		}
		t, err := timeAgo(value)
		if err != nil {
			return "", err
		}
		return t.Format(dateOut), nil
	case "fuzzytime":
		if strings.TrimSpace(value) == "" {
			return "", nil
		}
		t, err := fuzzyTime(value)
		if err != nil {
			return "", err
		}
		return t.Format(dateOut), nil
	case "regexp":
		re, err := compileRegex(arg(args, 0))
		if err != nil {
			return "", err
		}
		var m *regexp2.Match
		if err := run.regex(func() (e error) { m, e = re.FindStringMatch(value); return e }); err != nil {
			return "", err
		}
		if m == nil || len(m.Groups()) < 2 {
			return "", nil
		}
		return m.Groups()[1].String(), nil
	case "re_replace":
		re, err := compileRegex(arg(args, 0))
		if err != nil {
			return "", err
		}
		var out string
		err = run.regex(func() (e error) { out, e = re.Replace(value, arg(args, 1), -1, -1); return e })
		return out, err
	case "split":
		sep := arg(args, 0)
		if sep == "" {
			return value, nil
		}
		parts := strings.Split(value, sep)
		i, err := strconv.Atoi(strings.TrimSpace(arg(args, 1)))
		if err != nil {
			return "", fmt.Errorf("the position %q is not a number", arg(args, 1))
		}
		if i < 0 {
			i += len(parts)
		}
		if i < 0 || i >= len(parts) {
			return "", nil
		}
		return parts[i], nil
	case "replace":
		return strings.ReplaceAll(value, arg(args, 0), arg(args, 1)), nil
	case "trim":
		if len(args) > 0 && args[0] != "" {
			return strings.Trim(value, args[0]), nil
		}
		return strings.TrimSpace(value), nil
	case "prepend":
		return arg(args, 0) + value, nil
	case "append":
		return value + arg(args, 0), nil
	case "tolower":
		return strings.ToLower(value), nil
	case "toupper":
		return strings.ToUpper(value), nil
	case "urldecode":
		out, err := url.QueryUnescape(value)
		if err != nil {
			return value, nil
		}
		return out, nil
	case "urlencode":
		return url.QueryEscape(value), nil
	case "htmldecode":
		return html.UnescapeString(value), nil
	case "htmlencode":
		return html.EscapeString(value), nil
	case "validfilename":
		return validFileName(value), nil
	case "diacritics":
		if strings.EqualFold(arg(args, 0), "replace") || len(args) == 0 {
			return stripDiacritics(value), nil
		}
		return value, nil
	case "jsonjoinarray":
		if strings.TrimSpace(value) == "" {
			return "", nil
		}
		return jsonJoinArray(value, arg(args, 0), arg(args, 1))
	case "validate":
		return validate(value, arg(args, 0)), nil
	case "hexdump", "strdump":
		// Debugging aids of the format: they write the value to a log and
		// leave it as it is.
		return value, nil
	}
	return "", fmt.Errorf("the engine does not know this filter")
}

// validFileName replaces what a file name cannot hold.
func validFileName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r < 0x20, strings.ContainsRune(`<>:"/\|?*`, r):
			return '_'
		}
		return r
	}, s)
}

func stripDiacritics(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		return s
	}
	return out
}

// jsonJoinArray reads value as JSON, takes what path selects and joins its
// items with sep.
func jsonJoinArray(value, path, sep string) (string, error) {
	var doc any
	dec := json.NewDecoder(strings.NewReader(value))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return "", fmt.Errorf("the value is not JSON")
	}
	tok, ok := jsonPath(doc, nil, strings.TrimPrefix(path, "$"))
	if !ok {
		return "", nil
	}
	list, isList := tok.([]any)
	if !isList {
		return jsonText(tok), nil
	}
	parts := make([]string, 0, len(list))
	for _, it := range list {
		parts = append(parts, jsonText(it))
	}
	return strings.Join(parts, sep), nil
}

var validateSeparators = func(r rune) bool { return strings.ContainsRune(",  /)(.;[]\"|:", r) }

// validate keeps the words of a value that a list allows, in the list's
// order: a site's tags reduced to the genres the format knows.
func validate(value, allowed string) string {
	have := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(value), validateSeparators) {
		have[w] = true
	}
	var out []string
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(allowed), validateSeparators) {
		if have[w] && !seen[w] {
			out = append(out, w)
			seen[w] = true
		}
	}
	return strings.Join(out, ",")
}
