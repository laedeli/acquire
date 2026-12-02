// Package sitedef runs site definitions: the YAML format the community
// maintains to describe a torrent site's search — its links, its settings,
// how to log in, which requests a search sends, how the rows of an answer are
// read and how a release file is fetched.
//
// A definition is data. Parse reads one and says, without asking anything of
// the site, whether the engine can run it; a definition that needs what the
// engine refuses to do — solve a captcha, pass a bot challenge, imitate a
// browser — or that uses a part of the format the engine does not know is
// still read, and CannotRun says why it is not run. A Site is one source's
// definition with its settings, its chosen link and its session: it logs in,
// searches and fetches release files, at a pace the site can bear.
//
// The format's templates are Go text/template with a few extra functions and
// variables; its regular expressions are .NET's, which RE2 cannot read
// (look-arounds, back references), so they run on a backtracking engine with
// a time limit; its dates are written in .NET's custom format.
package sitedef

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// maxDefinitionBytes bounds a definition: the largest in the community's
// collection is well under 100 KiB.
const maxDefinitionBytes = 512 << 10

// Definition is a parsed site definition.
type Definition struct {
	ID              string    `yaml:"id"`
	Replaces        []string  `yaml:"replaces"`
	Name            string    `yaml:"name"`
	Description     string    `yaml:"description"`
	Language        string    `yaml:"language"`
	Type            string    `yaml:"type"` // public | semi-private | private
	Encoding        string    `yaml:"encoding"`
	FollowRedirect  bool      `yaml:"followredirect"`
	TestLinkTorrent bool      `yaml:"testlinktorrent"`
	RequestDelay    float64   `yaml:"requestDelay"`
	Links           []string  `yaml:"links"`
	LegacyLinks     []string  `yaml:"legacylinks"`
	Certificates    []string  `yaml:"certificates"`
	Caps            Caps      `yaml:"caps"`
	Settings        []Setting `yaml:"settings"`
	Login           *Login    `yaml:"login"`
	Search          Search    `yaml:"search"`
	Download        *Download `yaml:"download"`

	// cannotRun are the reasons the engine does not run it; none when it can.
	cannotRun []string
	// paged: a search template reads .Query.Offset, so a later page of the
	// newest releases can be asked for.
	paged bool
	// json: every search path answers JSON.
	json bool
	// hosts are the hosts the definition's text names in an absolute
	// address (its links among them), in lower case without www.: besides
	// the chosen link's, the only ones its headers and secret settings may
	// go to.
	hosts []string
}

// Caps is what the definition says the site offers.
type Caps struct {
	Categories        Pairs             `yaml:"categories"`
	CategoryMappings  []CategoryMapping `yaml:"categorymappings"`
	Modes             map[string][]string
	AllowRawSearch    bool `yaml:"allowrawsearch"`
	AllowTVSearchIMDB bool `yaml:"allowtvsearchimdb"`
}

// UnmarshalYAML reads caps, its modes as lists of parameters.
func (c *Caps) UnmarshalYAML(n *yaml.Node) error {
	var raw struct {
		Categories        Pairs             `yaml:"categories"`
		CategoryMappings  []CategoryMapping `yaml:"categorymappings"`
		Modes             map[string]Words  `yaml:"modes"`
		AllowRawSearch    bool              `yaml:"allowrawsearch"`
		AllowTVSearchIMDB bool              `yaml:"allowtvsearchimdb"`
	}
	if err := n.Decode(&raw); err != nil {
		return err
	}
	c.Categories, c.CategoryMappings = raw.Categories, raw.CategoryMappings
	c.AllowRawSearch, c.AllowTVSearchIMDB = raw.AllowRawSearch, raw.AllowTVSearchIMDB
	c.Modes = map[string][]string{}
	for k, v := range raw.Modes {
		c.Modes[k] = v
	}
	return nil
}

// CategoryMapping maps one of the site's categories to a standard one.
type CategoryMapping struct {
	ID      Scalar `yaml:"id"`
	Cat     string `yaml:"cat"`
	Desc    string `yaml:"desc"`
	Default bool   `yaml:"default"`
}

// Setting is one field of the source's settings form.
type Setting struct {
	Name     string   `yaml:"name"`
	Label    string   `yaml:"label"`
	Type     string   `yaml:"type"`
	Default  Scalar   `yaml:"default"`
	Options  Pairs    `yaml:"options"`
	Defaults []string `yaml:"defaults"`
}

// Login says how a session is opened.
type Login struct {
	Method            string         `yaml:"method"`
	Path              string         `yaml:"path"`
	SubmitPath        string         `yaml:"submitpath"`
	Form              string         `yaml:"form"`
	Cookies           []string       `yaml:"cookies"`
	Captcha           *yaml.Node     `yaml:"captcha"`
	Inputs            Pairs          `yaml:"inputs"`
	Selectors         bool           `yaml:"selectors"`
	SelectorInputs    NamedSelectors `yaml:"selectorinputs"`
	GetSelectorInputs NamedSelectors `yaml:"getselectorinputs"`
	Error             []ErrorBlock   `yaml:"error"`
	Test              *PageTest      `yaml:"test"`
	Headers           Headers        `yaml:"headers"`
}

// PageTest is a page that shows a selector only to someone logged in.
type PageTest struct {
	Path     string `yaml:"path"`
	Selector string `yaml:"selector"`
}

// ErrorBlock is a selector whose presence on a page means the request failed.
type ErrorBlock struct {
	Path     string    `yaml:"path"`
	Selector string    `yaml:"selector"`
	Message  *Selector `yaml:"message"`
}

// Search says which requests a search sends and how the answers are read.
type Search struct {
	Path                 string       `yaml:"path"`
	Paths                []SearchPath `yaml:"paths"`
	AllowEmptyInputs     bool         `yaml:"allowEmptyInputs"`
	Inputs               Pairs        `yaml:"inputs"`
	Headers              Headers      `yaml:"headers"`
	KeywordsFilters      []Filter     `yaml:"keywordsfilters"`
	Error                []ErrorBlock `yaml:"error"`
	PreprocessingFilters []Filter     `yaml:"preprocessingfilters"`
	Rows                 Rows         `yaml:"rows"`
	Fields               Fields       `yaml:"fields"`
}

// SearchPath is one request of a search.
type SearchPath struct {
	Path           string    `yaml:"path"`
	Method         string    `yaml:"method"`
	FollowRedirect bool      `yaml:"followredirect"`
	Categories     []string  `yaml:"categories"`
	Inputs         Pairs     `yaml:"inputs"`
	InheritInputs  *bool     `yaml:"inheritinputs"`
	QuerySeparator string    `yaml:"queryseparator"`
	Response       *Response `yaml:"response"`
}

// Response names what a path answers: html (the default), json or xml.
type Response struct {
	Type             string `yaml:"type"`
	NoResultsMessage string `yaml:"noResultsMessage"`
}

// Rows says where the results are in an answer.
type Rows struct {
	Selector                        string    `yaml:"selector"`
	Attribute                       string    `yaml:"attribute"`
	After                           int       `yaml:"after"`
	DateHeaders                     *Selector `yaml:"dateheaders"`
	Optional                        bool      `yaml:"optional"`
	Multiple                        bool      `yaml:"multiple"`
	MissingAttributeEqualsNoResults bool      `yaml:"missingAttributeEqualsNoResults"`
	Case                            Pairs     `yaml:"case"`
	Remove                          string    `yaml:"remove"`
	Text                            Scalar    `yaml:"text"`
	Filters                         []Filter  `yaml:"filters"`
	Count                           *Selector `yaml:"count"`
}

// Selector is how one value is read: by a selector (CSS for a page, a path
// for JSON), from an attribute or the text, or from a template; then filtered.
type Selector struct {
	Selector          string   `yaml:"selector"`
	Attribute         string   `yaml:"attribute"`
	Optional          bool     `yaml:"optional"`
	Default           Scalar   `yaml:"default"`
	Case              Pairs    `yaml:"case"`
	Remove            string   `yaml:"remove"`
	Text              Scalar   `yaml:"text"`
	Filters           []Filter `yaml:"filters"`
	UseBeforeResponse bool     `yaml:"usebeforeresponse"`
}

// Download says how a release file is fetched when its link is not the file.
type Download struct {
	Method    string     `yaml:"method"`
	Before    *Before    `yaml:"before"`
	Selectors []Selector `yaml:"selectors"`
	InfoHash  *InfoHash  `yaml:"infohash"`
	Headers   Headers    `yaml:"headers"`
}

// Before is a request sent before the release file is fetched.
type Before struct {
	Path           string    `yaml:"path"`
	PathSelector   *Selector `yaml:"pathselector"`
	Method         string    `yaml:"method"`
	Inputs         Pairs     `yaml:"inputs"`
	QuerySeparator string    `yaml:"queryseparator"`
}

// InfoHash builds a magnet from an info hash and a title read off a page.
type InfoHash struct {
	Hash              *Selector `yaml:"hash"`
	Title             *Selector `yaml:"title"`
	UseBeforeResponse bool      `yaml:"usebeforeresponse"`
}

// Filter is one step a value goes through.
type Filter struct {
	Name string
	Args []string
}

// UnmarshalYAML reads a filter whose args are one scalar or a list of them.
func (f *Filter) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: a filter is a mapping with name and args", n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		switch k.Value {
		case "name":
			f.Name = v.Value
		case "args":
			switch v.Kind {
			case yaml.ScalarNode:
				if v.Tag != "!!null" {
					f.Args = []string{v.Value}
				}
			case yaml.SequenceNode:
				for _, a := range v.Content {
					if a.Kind != yaml.ScalarNode {
						return fmt.Errorf("line %d: a filter's args are plain values", a.Line)
					}
					f.Args = append(f.Args, a.Value)
				}
			default:
				return fmt.Errorf("line %d: a filter's args are a value or a list of values", v.Line)
			}
		}
	}
	return nil
}

// Arg is the filter's i-th argument, "" when it has none.
func (f Filter) Arg(i int) string {
	if i < len(f.Args) {
		return f.Args[i]
	}
	return ""
}

// Scalar is a plain YAML value of any type, kept as written; Set says it was
// there at all.
type Scalar struct {
	Set   bool
	Value string
}

// UnmarshalYAML keeps a scalar's text.
func (s *Scalar) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode {
		return fmt.Errorf("line %d: expected a plain value", n.Line)
	}
	*s = Scalar{Set: n.Tag != "!!null", Value: n.Value}
	return nil
}

// Words is a list of words written as a YAML list (or one word alone).
type Words []string

// UnmarshalYAML reads a list of scalars, or a single one.
func (w *Words) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Tag != "!!null" {
			*w = Words{n.Value}
		}
		return nil
	case yaml.SequenceNode:
		for _, c := range n.Content {
			if c.Kind != yaml.ScalarNode {
				return fmt.Errorf("line %d: expected a plain value", c.Line)
			}
			*w = append(*w, c.Value)
		}
		return nil
	}
	return fmt.Errorf("line %d: expected a list", n.Line)
}

// Pair is one entry of a mapping.
type Pair struct {
	Key, Value string
}

// Pairs is a mapping of plain values in the order it is written: inputs, case
// blocks and options are read in order.
type Pairs []Pair

// UnmarshalYAML reads a mapping of scalars in order.
func (p *Pairs) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!null" {
		return nil
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: expected a mapping", n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if v.Kind != yaml.ScalarNode {
			return fmt.Errorf("line %d: %s takes a plain value", v.Line, k.Value)
		}
		val := v.Value
		if v.Tag == "!!null" {
			val = ""
		}
		*p = append(*p, Pair{Key: k.Value, Value: val})
	}
	return nil
}

// Get is the value of key and whether it is there.
func (p Pairs) Get(key string) (string, bool) {
	for _, kv := range p {
		if kv.Key == key {
			return kv.Value, true
		}
	}
	return "", false
}

// Headers are request headers, each with one or more templated values.
type Headers []HeaderValues

// HeaderValues is one header's values.
type HeaderValues struct {
	Name   string
	Values []string
}

// UnmarshalYAML reads a mapping of header names to a list of values (or one).
func (h *Headers) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: headers are a mapping", n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		var w Words
		if err := n.Content[i+1].Decode(&w); err != nil {
			return err
		}
		*h = append(*h, HeaderValues{Name: n.Content[i].Value, Values: w})
	}
	return nil
}

// NamedSelector is a selector block under a name: a field, or a login input
// read off the login page.
type NamedSelector struct {
	Name  string
	Block Selector
}

// NamedSelectors are selector blocks in the order they are written.
type NamedSelectors []NamedSelector

// UnmarshalYAML reads a mapping of names to selector blocks in order.
func (s *NamedSelectors) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!null" {
		return nil
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: expected a mapping of names to selectors", n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		var b Selector
		if err := n.Content[i+1].Decode(&b); err != nil {
			return err
		}
		*s = append(*s, NamedSelector{Name: n.Content[i].Value, Block: b})
	}
	return nil
}

// Fields are a search's fields, read in the order they are written: a field's
// template may use the fields before it.
type Fields = NamedSelectors

// ── parsing ────────────────────────────────────────────────────────────────

// InvalidError is a definition that cannot be read at all, with every reason.
type InvalidError struct {
	Problems []string
}

func (e *InvalidError) Error() string {
	return "the site definition is not valid: " + strings.Join(e.Problems, "; ")
}

// Parse reads a definition. A definition that cannot be read — not YAML, or
// without what every search needs — is an *InvalidError. One the engine can
// read but not run is returned with CannotRun set.
func Parse(data []byte) (*Definition, error) {
	if len(data) > maxDefinitionBytes {
		return nil, &InvalidError{Problems: []string{fmt.Sprintf("it is larger than %d KiB", maxDefinitionBytes>>10)}}
	}
	var root yaml.Node
	if err := yaml.Unmarshal(lenientYAML(data), &root); err != nil {
		return nil, &InvalidError{Problems: []string{"it is not YAML: " + yamlMessage(err)}}
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 || root.Content[0].Kind != yaml.MappingNode {
		return nil, &InvalidError{Problems: []string{"it is not a mapping of the format's keys"}}
	}
	d := &Definition{}
	if err := root.Content[0].Decode(d); err != nil {
		return nil, &InvalidError{Problems: []string{"it does not have the format's shape: " + yamlMessage(err)}}
	}
	if problems := d.problems(); len(problems) > 0 {
		return nil, &InvalidError{Problems: problems}
	}
	d.paged = mentions(root.Content[0], ".Query.Offset")
	d.json = true
	for _, p := range d.paths() {
		if p.Response == nil || !strings.EqualFold(p.Response.Type, "json") {
			d.json = false
		}
	}
	d.hosts = namedHosts(root.Content[0])
	d.cannotRun = append(unknownKeys(root.Content[0]), d.unsupported()...)
	d.cannotRun = append(d.cannotRun, compileChecks(d, root.Content[0])...)
	return d, nil
}

// lenientYAML reads what the format's definitions write that the YAML reader
// refuses: a byte order mark before the document, and \/ — JSON's escaped
// slash, which YAML 1.2 allows in a double-quoted string — as a slash. A
// backslash written twice before a slash stays.
func lenientYAML(data []byte) []byte {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !bytes.Contains(data, []byte(`\/`)) {
		return data
	}
	out := make([]byte, 0, len(data))
	run := 0
	for _, c := range data {
		if c == '/' && run%2 == 1 {
			out = out[:len(out)-1]
		}
		if c == '\\' {
			run++
		} else {
			run = 0
		}
		out = append(out, c)
	}
	return out
}

func yamlMessage(err error) string {
	var te *yaml.TypeError
	if errors.As(err, &te) && len(te.Errors) > 0 {
		return strings.Join(te.Errors, "; ")
	}
	return strings.TrimPrefix(err.Error(), "yaml: ")
}

// problems are what makes a definition unreadable: without them nothing can
// be searched.
func (d *Definition) problems() []string {
	var out []string
	if strings.TrimSpace(d.ID) == "" {
		out = append(out, "it has no id")
	} else if len(d.ID) > 100 || strings.ContainsAny(d.ID, " \t\r\n/\\") {
		out = append(out, "its id is not a short word")
	}
	if strings.TrimSpace(d.Name) == "" {
		out = append(out, "it has no name")
	}
	if len(d.Links) == 0 {
		out = append(out, "it has no links")
	}
	for _, l := range d.Links {
		if u, err := url.Parse(l); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			out = append(out, fmt.Sprintf("its link %q is not an http or https address", l))
		}
	}
	if len(d.paths()) == 0 {
		out = append(out, "its search has no path")
	}
	if strings.TrimSpace(d.Search.Rows.Selector) == "" {
		out = append(out, "its search names no rows selector")
	}
	have := map[string]bool{}
	for _, f := range d.Search.Fields {
		have[fieldName(f.Name)] = true
	}
	if !have["title"] {
		out = append(out, "its search reads no title")
	}
	if !have["download"] && !have["magnet"] && !have["infohash"] {
		out = append(out, "its search reads no download, magnet or infohash")
	}
	seen := map[string]bool{}
	for _, s := range d.Settings {
		switch {
		case s.Name == "":
			out = append(out, "a setting has no name")
		case seen[s.Name]:
			out = append(out, fmt.Sprintf("the setting %q is there twice", s.Name))
		}
		seen[s.Name] = true
	}
	return out
}

// paths are the search's requests: paths, or the single path of older
// definitions.
func (d *Definition) paths() []SearchPath {
	if len(d.Search.Paths) > 0 {
		return d.Search.Paths
	}
	if d.Search.Path != "" {
		return []SearchPath{{Path: d.Search.Path}}
	}
	return nil
}

// CannotRun says why the engine does not run the definition, "" when it can.
func (d *Definition) CannotRun() string {
	if len(d.cannotRun) == 0 {
		return ""
	}
	return strings.Join(d.cannotRun, "; ")
}

// Reasons are the reasons CannotRun joins.
func (d *Definition) Reasons() []string { return append([]string(nil), d.cannotRun...) }

// Paged reports whether a search can ask for a later page (.Query.Offset).
func (d *Definition) Paged() bool { return d.paged }

// HasLogin reports whether a session must be opened before searching.
func (d *Definition) HasLogin() bool { return d.Login != nil && d.Login.Method != "" }

// plainSettings are the names of text settings that are plainly no
// credential: an account's name, a site's address, a sort order, a language.
var plainSettings = map[string]bool{
	"username": true, "user": true, "user_name": true, "login": true, "email": true, "mail": true,
	"sort": true, "order": true, "type": true, "category": true, "cat": true, "freeleech": true,
	"apiurl": true, "api_url": true, "url": true, "uploader": true, "useragent": true, "thankyou": true,
	"lang": true, "language": true, "sub_lang": true, "audio_lang": true, "fansub_lang": true,
	"group": true, "group_id": true,
}

// IsSecret reports whether a setting holds a credential: every password and
// text field but the few plainly no credential (plainSettings) — a name that
// does not say is taken for a secret. A checkbox or a select holds a choice,
// never a secret. A secret is stored encrypted and never shown again.
func IsSecret(st Setting) bool {
	switch st.Type {
	case "password":
		return true
	case "text":
		return !plainSettings[strings.ReplaceAll(strings.ToLower(strings.TrimSpace(st.Name)), "-", "_")]
	}
	return false
}

// Supported login methods.
var loginMethods = map[string]bool{"form": true, "post": true, "get": true, "cookie": true}

// unsupported are the parts of the definition the engine refuses or does not
// know, as reasons an operator reads.
func (d *Definition) unsupported() []string {
	var out []string
	if d.Login != nil {
		if d.Login.Captcha != nil {
			out = append(out, "its login asks for a captcha, which acquire does not solve")
		}
		// A login without a method opens no session: nothing is sent.
		if m := strings.ToLower(strings.TrimSpace(d.Login.Method)); m != "" && !loginMethods[m] {
			out = append(out, fmt.Sprintf("its login method %q is not one the engine knows (form, post, get, cookie)", d.Login.Method))
		}
	}
	for _, s := range d.Settings {
		switch s.Type {
		case "info_flaresolverr":
			out = append(out, "the site sits behind a bot challenge that needs a browser to pass, which acquire does not run")
		case "info_useragent":
			out = append(out, "the site ties its session to a browser's user agent, which acquire does not imitate")
		case "text", "password", "checkbox", "select", "info", "info_cookie", "info_category_8000":
		default:
			out = append(out, fmt.Sprintf("its setting %q has the type %q, which the engine does not know", s.Name, s.Type))
		}
	}
	for _, p := range d.paths() {
		if p.Response != nil {
			switch strings.ToLower(p.Response.Type) {
			case "", "html", "json", "xml":
			default:
				out = append(out, fmt.Sprintf("a search path answers %q, which the engine does not read", p.Response.Type))
			}
		}
	}
	for _, f := range d.Search.Fields {
		name, mods := fieldName(f.Name), fieldModifiers(f.Name)
		for _, m := range mods {
			if m != "append" && m != "noappend" {
				out = append(out, fmt.Sprintf("the field %q has the modifier %q, which the engine does not know", f.Name, m))
			}
		}
		if !knownField(name) && !f.Block.Optional {
			out = append(out, fmt.Sprintf("its field %q is not one the engine knows", f.Name))
		}
	}
	unknown := map[string]bool{}
	for _, f := range d.allFilters() {
		if !knownFilter(f.Name) {
			unknown[f.Name] = true
		}
	}
	for _, f := range d.Search.Rows.Filters {
		if f.Name != "andmatch" && f.Name != "strdump" {
			unknown[f.Name] = true
		}
	}
	names := make([]string, 0, len(unknown))
	for n := range unknown {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		out = append(out, fmt.Sprintf("it uses the filter %q, which the engine does not know", n))
	}
	if d.Download != nil && d.Download.Method != "" {
		switch strings.ToLower(d.Download.Method) {
		case "get", "post":
		default:
			out = append(out, fmt.Sprintf("its download method %q is not get or post", d.Download.Method))
		}
	}
	return out
}

// selectorBlocks are every selector block of the definition with where it is,
// for the checks that read them all.
func (d *Definition) selectorBlocks() []placed {
	var out []placed
	add := func(where string, b *Selector) {
		if b != nil {
			out = append(out, placed{where, b})
		}
	}
	for i := range d.Search.Fields {
		add("field "+d.Search.Fields[i].Name, &d.Search.Fields[i].Block)
	}
	add("rows dateheaders", d.Search.Rows.DateHeaders)
	add("rows count", d.Search.Rows.Count)
	if d.Login != nil {
		for i := range d.Login.SelectorInputs {
			add("login input "+d.Login.SelectorInputs[i].Name, &d.Login.SelectorInputs[i].Block)
		}
		for i := range d.Login.GetSelectorInputs {
			add("login input "+d.Login.GetSelectorInputs[i].Name, &d.Login.GetSelectorInputs[i].Block)
		}
		for i := range d.Login.Error {
			add("login error message", d.Login.Error[i].Message)
		}
	}
	for i := range d.Search.Error {
		add("search error message", d.Search.Error[i].Message)
	}
	if d.Download != nil {
		for i := range d.Download.Selectors {
			add("download selector", &d.Download.Selectors[i])
		}
		if d.Download.Before != nil {
			add("download before path", d.Download.Before.PathSelector)
		}
		if d.Download.InfoHash != nil {
			add("download infohash hash", d.Download.InfoHash.Hash)
			add("download infohash title", d.Download.InfoHash.Title)
		}
	}
	return out
}

type placed struct {
	where string
	block *Selector
}

// allFilters are every value filter of the definition.
func (d *Definition) allFilters() []Filter {
	out := append([]Filter(nil), d.Search.KeywordsFilters...)
	out = append(out, d.Search.PreprocessingFilters...)
	for _, p := range d.selectorBlocks() {
		out = append(out, p.block.Filters...)
	}
	return out
}

// fieldName is a field key without its modifiers: category|noappend is
// category.
func fieldName(key string) string {
	name, _, _ := strings.Cut(key, "|")
	return name
}

func fieldModifiers(key string) []string {
	parts := strings.Split(key, "|")
	return parts[1:]
}

// The fields the format gives a meaning to. A field named otherwise is a
// variable a later field's template reads: one starting with an underscore,
// or a known name with a suffix (title_phase1, date_added).
var knownFields = map[string]bool{
	"download": true, "magnet": true, "infohash": true, "details": true, "comments": true,
	"title": true, "description": true, "category": true, "categorydesc": true,
	"size": true, "leechers": true, "seeders": true, "date": true, "publishdate": true,
	"files": true, "grabs": true, "downloadvolumefactor": true, "uploadvolumefactor": true,
	"minimumratio": true, "minimumseedtime": true,
	"imdb": true, "imdbid": true, "tmdbid": true, "rageid": true, "tvdbid": true,
	"tvmazeid": true, "traktid": true, "doubanid": true,
	"poster": true, "genre": true, "year": true, "author": true, "booktitle": true,
	"publisher": true, "album": true, "artist": true, "label": true, "track": true,
}

func knownField(name string) bool {
	if knownFields[name] || strings.HasPrefix(name, "_") {
		return true
	}
	if base, _, ok := strings.Cut(name, "_"); ok && knownFields[base] {
		return true
	}
	return false
}
