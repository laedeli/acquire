package sitedef

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"text/template"
	"text/template/parse"
	"time"
)

// Vars are what a template sees. Every value is a string — the format's
// values are text — and a value that is not set is "", which is also what
// .False is: a definition tests "not given" as eq .Query.IMDBID .False.
type Vars struct {
	Config     map[string]string
	Query      map[string]string
	Result     map[string]string
	Keywords   string
	Categories []string
	Today      map[string]string
	True       string
	False      string
	// DownloadUri is the release's link, for the download block's templates:
	// AbsoluteUri, AbsolutePath, PathAndQuery, Host, Scheme, Query (its
	// parameters by name).
	DownloadUri *DownloadURI

	// run is what the search these variables are of may still spend.
	run *runState
}

// DownloadURI is a link as the download block's templates read it.
type DownloadURI struct {
	AbsoluteUri  string
	AbsolutePath string
	PathAndQuery string
	Host         string
	Scheme       string
	Query        map[string]string
}

// newVars are the variables every template starts from.
func newVars(config map[string]string) *Vars {
	return &Vars{
		Config: config, Query: map[string]string{}, Result: map[string]string{},
		Today: map[string]string{"Year": strconv.Itoa(time.Now().UTC().Year())},
		True:  "True", Categories: []string{},
	}
}

// withResult is a copy whose Result is fresh: one row's fields.
func (v *Vars) withResult() *Vars {
	c := *v
	c.Result = map[string]string{}
	return &c
}

// ── rendering ──────────────────────────────────────────────────────────────

// render runs a template over v; text without an action is returned as is.
func render(text string, v *Vars) (string, error) {
	if !strings.Contains(text, "{{") {
		return text, nil
	}
	t, err := compileTemplate(text)
	if err != nil {
		return "", err
	}
	if v != nil && v.run != nil && strings.Contains(text, "re_replace") {
		// re_replace in a template spends the search's budget too.
		if t, err = t.Clone(); err != nil {
			return "", err
		}
		run := v.run
		t.Funcs(template.FuncMap{"re_replace": func(input, pattern, replacement string) (string, error) {
			re, err := compileRegex(pattern)
			if err != nil {
				return "", err
			}
			var out string
			err = run.regex(func() (e error) { out, e = re.Replace(input, replacement, -1, -1); return e })
			return out, err
		}})
	}
	b := &cappedWriter{}
	if err := t.Execute(b, v); err != nil {
		return "", fmt.Errorf("template %q: %s", clip(text, 80), templateError(err))
	}
	return b.String(), nil
}

// maxTemplateOutput bounds what one template writes: a value of a row, an
// input, a path. A few bytes of template could otherwise write hundreds of
// megabytes.
const maxTemplateOutput = 64 << 10

// cappedWriter is a builder that refuses to grow past maxTemplateOutput,
// stopping the template that writes into it.
type cappedWriter struct{ strings.Builder }

var errTemplateOutput = fmt.Errorf("it writes more than %d KiB", maxTemplateOutput>>10)

func (w *cappedWriter) Write(p []byte) (int, error) {
	if w.Len()+len(p) > maxTemplateOutput {
		return 0, errTemplateOutput
	}
	return w.Builder.Write(p)
}

var (
	templateMu    sync.Mutex
	templateCache = map[string]*template.Template{}
)

// compileTemplate parses a template once; the same text is the same template
// for every source.
func compileTemplate(text string) (*template.Template, error) {
	templateMu.Lock()
	defer templateMu.Unlock()
	if t, ok := templateCache[text]; ok {
		return t, nil
	}
	t, err := template.New("t").Option("missingkey=zero").Funcs(templateFuncs).Parse(rewriteTemplate(text))
	if err != nil {
		return nil, fmt.Errorf("template %q does not parse: %s", clip(text, 80), templateError(err))
	}
	if why := unbounded(t.Tree.Root); why != "" {
		return nil, fmt.Errorf("template %q %s", clip(text, 80), why)
	}
	if len(templateCache) > 4096 {
		templateCache = map[string]*template.Template{}
	}
	templateCache[text] = t
	return t, nil
}

func templateError(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i >= 0 && strings.HasPrefix(s, "template: ") {
		return s[i+2:]
	}
	return s
}

// unbounded says why a template could run without bound, "" when it cannot:
// a range over anything but a list a variable holds (range 20000000 is a loop
// of twenty million).
func unbounded(n parse.Node) string {
	switch x := n.(type) {
	case *parse.ListNode:
		if x == nil {
			return ""
		}
		for _, c := range x.Nodes {
			if why := unbounded(c); why != "" {
				return why
			}
		}
	case *parse.RangeNode:
		ok := len(x.Pipe.Cmds) == 1 && len(x.Pipe.Cmds[0].Args) == 1
		if ok {
			switch x.Pipe.Cmds[0].Args[0].(type) {
			case *parse.FieldNode, *parse.VariableNode, *parse.ChainNode, *parse.DotNode:
			default:
				ok = false
			}
		}
		if !ok {
			return "ranges over something that is not a list a variable holds (" + clip(x.Pipe.String(), 40) + ")"
		}
		if why := unbounded(x.List); why != "" {
			return why
		}
		return unbounded(x.ElseList)
	case *parse.IfNode:
		if why := unbounded(x.List); why != "" {
			return why
		}
		return unbounded(x.ElseList)
	case *parse.WithNode:
		if why := unbounded(x.List); why != "" {
			return why
		}
		return unbounded(x.ElseList)
	}
	return ""
}

var printfWidth = regexp.MustCompile(`%[-+# 0]*(\*|\d+)?(?:\.(\*|\d+))?`)

// boundedPrintf is printf refusing a width or precision past four digits (or
// one taken from an argument): "%020000000d" is twenty megabytes, written
// before any writer can refuse it.
func boundedPrintf(format string, args ...any) (string, error) {
	for _, m := range printfWidth.FindAllStringSubmatch(format, -1) {
		for _, n := range m[1:] {
			if n == "*" || len(n) > 4 {
				return "", fmt.Errorf("printf %q asks for too wide a value", clip(format, 40))
			}
		}
	}
	return fmt.Sprintf(format, args...), nil
}

// templateFuncs are the format's functions beyond Go's own. eq and ne compare
// as text: a definition compares a value with a number written bare
// (eq .Config.sort 1), which Go's eq refuses across types.
var templateFuncs = template.FuncMap{
	"printf": boundedPrintf,
	"re_replace": func(input, pattern, replacement string) (string, error) {
		re, err := compileRegex(pattern)
		if err != nil {
			return "", err
		}
		return re.Replace(input, replacement, -1, -1)
	},
	"join": func(list any, sep string) string {
		switch l := list.(type) {
		case []string:
			return strings.Join(l, sep)
		case string:
			return l
		}
		return fmt.Sprint(list)
	},
	"eq": func(a any, bs ...any) bool {
		for _, b := range bs {
			if text(a) == text(b) {
				return true
			}
		}
		return false
	},
	"ne": func(a, b any) bool { return text(a) != text(b) },
}

func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return ""
	}
	return fmt.Sprint(v)
}

// rewriteTemplate turns the format's template text into Go's. Two things
// differ: a string literal is written as the format reads it — backslashes
// kept, \" an escaped quote — where Go would read \d as an invalid escape; and
// a setting or field name may hold a hyphen or start with a digit, which Go
// reads as an expression, so .Config.filter-id becomes (index .Config
// "filter-id").
func rewriteTemplate(src string) string {
	var b strings.Builder
	for {
		open := strings.Index(src, "{{")
		if open < 0 {
			b.WriteString(src)
			return b.String()
		}
		b.WriteString(src[:open+2])
		src = src[open+2:]
		end := actionEnd(src)
		if end < 0 {
			b.WriteString(src)
			return b.String()
		}
		b.WriteString(rewriteAction(src[:end]))
		b.WriteString("}}")
		src = src[end+2:]
	}
}

// actionEnd is where the action's closing }} is, outside its string
// literals; -1 when there is none.
func actionEnd(s string) int {
	inString := false
	for i := 0; i < len(s); i++ {
		switch {
		case inString && s[i] == '\\' && i+1 < len(s) && s[i+1] == '"':
			i++
		case s[i] == '"':
			inString = !inString
		case !inString && strings.HasPrefix(s[i:], "}}"):
			return i
		}
	}
	return -1
}

var oddName = regexp.MustCompile(`\.(Config|Result)\.([A-Za-z0-9_]*[-][A-Za-z0-9_-]*|[0-9][A-Za-z0-9_-]*)`)

func rewriteAction(a string) string {
	var b strings.Builder
	for {
		q := strings.IndexByte(a, '"')
		if q < 0 {
			b.WriteString(oddName.ReplaceAllString(a, `(index .$1 "$2")`))
			return b.String()
		}
		b.WriteString(oddName.ReplaceAllString(a[:q], `(index .$1 "$2")`))
		a = a[q+1:]
		var lit strings.Builder
		closed := false
		for i := 0; i < len(a); i++ {
			if a[i] == '\\' && i+1 < len(a) && a[i+1] == '"' {
				lit.WriteByte('"')
				i++
				continue
			}
			if a[i] == '"' {
				a = a[i+1:]
				closed = true
				break
			}
			lit.WriteByte(a[i])
		}
		if !closed {
			a = ""
		}
		b.WriteString(strconv.Quote(lit.String()))
	}
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut] + "…"
}
