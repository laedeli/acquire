package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/laedeli/acquire/internal/endpoint"
	"github.com/laedeli/acquire/internal/indexer"
	"github.com/laedeli/acquire/internal/indexer/sitedef"
	"github.com/laedeli/acquire/internal/store"
)

// Search sources from site definitions: a site acquire searches by the
// definition an operator supplies, rather than through a newznab or torznab
// API. The definition is stored with the source; the values of its settings
// beside it, each secret one sealed on its own. A source whose definition the
// engine cannot run is kept, disabled, and says why.

// SettingInput is one setting's value in a write. Omitted keeps the stored
// value; a string, a boolean or a number sets it; {"clear":true} removes it —
// a secret is gone, any other setting is back to its default.
type SettingInput struct {
	Present bool
	Value   string
	Clear   bool
}

func (s *SettingInput) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch x := v.(type) {
	case nil:
		*s = SettingInput{}
	case string:
		*s = SettingInput{Present: true, Value: x}
	case bool:
		*s = SettingInput{Present: true, Value: strconv.FormatBool(x)}
	case float64:
		*s = SettingInput{Present: true, Value: strconv.FormatFloat(x, 'f', -1, 64)}
	case map[string]any:
		if c, _ := x["clear"].(bool); c {
			*s = SettingInput{Present: true, Clear: true}
			return nil
		}
		return errors.New(`a setting is a string, a boolean, a number or {"clear":true}`)
	default:
		return errors.New(`a setting is a string, a boolean, a number or {"clear":true}`)
	}
	return nil
}

// DefinitionView is a definition source's definition as the API shows it: what
// it is, its links, its settings form, and whether the engine runs it.
type DefinitionView struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Type        string        `json:"type"`
	Language    string        `json:"language"`
	Links       []string      `json:"links"`
	Link        string        `json:"link"`
	Login       string        `json:"login"`
	Settings    []SettingView `json:"settings"`
	// CannotRun says why the engine does not run it; "" when it does.
	CannotRun string   `json:"cannotRun,omitempty"`
	Reasons   []string `json:"reasons,omitempty"`
}

// SettingView is one field of a definition's settings form. A secret's value
// is never shown: Set says whether one is stored.
type SettingView struct {
	Name      string          `json:"name"`
	Label     string          `json:"label"`
	Type      string          `json:"type"`
	Options   []SettingOption `json:"options,omitempty"`
	Default   string          `json:"default,omitempty"`
	Secret    bool            `json:"secret"`
	Value     *string         `json:"value,omitempty"`
	Set       bool            `json:"set"`
	UpdatedAt *time.Time      `json:"updatedAt,omitempty"`
}

// SettingOption is one choice of a select setting.
type SettingOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// DefinitionError is a definition that cannot be read at all (HTTP 400).
type DefinitionError struct {
	Problems []string
}

func (e *DefinitionError) Error() string {
	return "the site definition is not valid: " + strings.Join(e.Problems, "; ")
}

// ── the definitions and sessions of the sources ────────────────────────────

// siteCache keeps each definition source's parsed definition and its site —
// the session a login opened — for as long as the source is not changed: a
// write moves its revision, and the next use starts afresh.
type siteCache struct {
	mu      sync.Mutex
	entries map[int64]*siteEntry
}

type siteEntry struct {
	revision int64
	updated  time.Time
	def      *sitedef.Definition
	site     *sitedef.Site
}

func (c *siteCache) get(ix store.Indexer) *siteEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[int64]*siteEntry{}
	}
	e := c.entries[ix.ID]
	if e == nil || e.revision != ix.Revision || !e.updated.Equal(ix.UpdatedAt) {
		e = &siteEntry{revision: ix.Revision, updated: ix.UpdatedAt}
		c.entries[ix.ID] = e
	}
	return e
}

func (c *siteCache) drop(id int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, id)
}

// definitionOf is a definition source's parsed definition.
func (s *Service) definitionOf(ix store.Indexer) (*sitedef.Definition, error) {
	e := s.sites.get(ix)
	s.sites.mu.Lock()
	def := e.def
	s.sites.mu.Unlock()
	if def != nil {
		return def, nil
	}
	def, err := sitedef.Parse([]byte(ix.Definition))
	if err != nil {
		return nil, err
	}
	s.sites.mu.Lock()
	e.def = def
	s.sites.mu.Unlock()
	return def, nil
}

// cannotRun says why a source's definition is not run; "" for a source that
// is no definition, or one the engine runs.
func (s *Service) cannotRun(ix store.Indexer) string {
	if ix.Kind != store.KindDefinition {
		return ""
	}
	def, err := s.definitionOf(ix)
	if err != nil {
		return err.Error()
	}
	return def.CannotRun()
}

// openSettings are a definition source's settings with its secrets opened.
func (s *Service) openSettings(ix store.Indexer) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range ix.Settings {
		out[k] = v
	}
	for name, sealed := range ix.Secrets {
		table, id, field := store.IndexerSettingAAD(ix.ID, name)
		plain, err := s.box.Open(table, id, field, sealed.CT, sealed.KID)
		if err != nil {
			return nil, fmt.Errorf("the secret setting %s cannot be opened: %w", name, err)
		}
		out[name] = string(plain)
	}
	return out, nil
}

// newSite prepares a definition to run with settings at a link, through
// acquire's address policy.
func (s *Service) newSite(def *sitedef.Definition, settings map[string]string, link string) (*sitedef.Site, error) {
	return sitedef.NewSite(sitedef.Config{
		Definition: def, Settings: settings, Link: link,
		HTTP:        s.sitePolicy.HTTPClient(2 * typedPerSource),
		Check:       s.sitePolicy.Check,
		UserAgent:   userAgent(s.cfg.Version),
		MinInterval: s.siteInterval,
		Now:         s.now,
	})
}

// openDefinitionSource fills in what a definition source needs to be asked:
// its site, with the session it has, as the source's runner.
func (s *Service) openDefinitionSource(ix store.Indexer, src *indexer.Source) error {
	def, err := s.definitionOf(ix)
	if err != nil {
		return err
	}
	e := s.sites.get(ix)
	s.sites.mu.Lock()
	site := e.site
	s.sites.mu.Unlock()
	if site == nil {
		settings, err := s.openSettings(ix)
		if err != nil {
			return err
		}
		if site, err = s.newSite(def, settings, ix.BaseURL); err != nil {
			return err
		}
		s.sites.mu.Lock()
		if e.site == nil {
			e.site = site
		} else {
			site = e.site
		}
		s.sites.mu.Unlock()
	}
	src.Protocol = sitedef.Protocol
	src.Caps = def.SourceCaps()
	src.Runner = sitedef.Runner{Site: site, ID: ix.ID, Name: ix.Name}
	return nil
}

// linkRedactor cuts credentials out of links before they are shown or
// stored: what any link carries (endpoint.Redact), and of a definition
// source the values of its secret settings — opened from the source as it is
// stored, so it holds after an edit and a restart, whatever session the
// process has. It reads each source once.
type linkRedactor struct {
	s       *Service
	ctx     context.Context
	sources map[int64]*redactSource
}

type redactSource struct {
	definition bool
	// unknown: the source could not be read (gone, or the store or the key
	// failing): nothing of a definition's release is shown then.
	unknown bool
	secrets []string
}

func (s *Service) redactor(ctx context.Context) *linkRedactor {
	return &linkRedactor{s: s, ctx: ctx, sources: map[int64]*redactSource{}}
}

func (r *linkRedactor) source(id int64) *redactSource {
	if src, ok := r.sources[id]; ok {
		return src
	}
	src := &redactSource{}
	r.sources[id] = src
	if id <= 0 || r.s.st == nil {
		src.unknown = true
		return src
	}
	ix, err := r.s.st.GetIndexer(r.ctx, id)
	if err != nil {
		src.unknown = true
		return src
	}
	if ix.Kind != store.KindDefinition {
		return src
	}
	src.definition = true
	def, err := r.s.definitionOf(ix)
	if err != nil {
		src.unknown = true
		return src
	}
	values, err := r.s.openSettings(ix)
	if err != nil {
		src.unknown = true
		return src
	}
	for _, st := range def.Settings {
		if v := values[st.Name]; sitedef.IsSecret(st) && len(v) >= 4 {
			src.secrets = append(src.secrets, v)
		}
	}
	return src
}

// link is a link of source id without its credentials.
func (r *linkRedactor) link(id int64, link string) string {
	if link == "" {
		return ""
	}
	out := endpoint.Redact(link)
	if r == nil {
		return out
	}
	for _, sec := range r.source(id).secrets {
		for _, form := range []string{sec, url.QueryEscape(sec), url.PathEscape(sec)} {
			out = strings.ReplaceAll(out, form, "…")
		}
	}
	return out
}

// definitionRelease reports whether a release of source id is a site
// definition's: its reference says so, or the stored source is one.
func (r *linkRedactor) definitionRelease(id int64, definition bool) bool {
	return definition || (r != nil && r.source(id).definition)
}

// shown is what is shown and stored of where a release comes from: its link
// without credentials — and of a definition source's release never the
// download link, which is the site's to keep, but the release's page
// (details, or a guid that is one), or nothing; nothing at all when its
// source cannot be read, its secrets then unknown.
func (r *linkRedactor) shown(id int64, definition bool, link, details string) string {
	if r.definitionRelease(id, definition) {
		if r == nil || r.source(id).unknown || !isHTTP(details) {
			return ""
		}
		return r.link(id, details)
	}
	return r.link(id, link)
}

// guid is what is shown and stored of a release's guid: without credentials;
// of a definition source's release whose source cannot be read, only a guid
// that is a hash (no link at all).
func (r *linkRedactor) guid(id int64, definition bool, guid string) string {
	if r.definitionRelease(id, definition) && (r == nil || r.source(id).unknown) {
		if isHash(guid) {
			return guid
		}
		return ""
	}
	return r.link(id, guid)
}

// isHash reports whether s is a SHA-256 in hex: a guid that holds no link.
func isHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// AllowSiteAddresses lets definition sources reach addresses that are not
// public, as "host:port" — for tests, whose sites run on the loopback.
func (s *Service) AllowSiteAddresses(allow func(hostport string) bool) {
	s.sitePolicy.Allow = allow
}

// ── views ──────────────────────────────────────────────────────────────────

// definitionView is a definition source's definition and settings form.
func (s *Service) definitionView(ix store.Indexer) *DefinitionView {
	def, err := s.definitionOf(ix)
	if err != nil {
		return &DefinitionView{Link: ix.BaseURL, CannotRun: err.Error(), Settings: []SettingView{}, Links: []string{}}
	}
	v := &DefinitionView{
		ID: def.ID, Name: def.Name, Description: def.Description, Type: def.Type, Language: def.Language,
		Links: append([]string{}, def.Links...), Link: ix.BaseURL, Login: "none",
		CannotRun: def.CannotRun(), Reasons: def.Reasons(), Settings: settingsForm(def, ix.Settings, ix.Secrets),
	}
	if def.HasLogin() {
		v.Login = strings.ToLower(def.Login.Method)
	}
	return v
}

// settingsForm is a definition's settings as a form, with the values stored:
// the plain ones shown, the secret ones only said to be set.
func settingsForm(def *sitedef.Definition, plain map[string]string, secrets map[string]store.SealedSetting) []SettingView {
	out := []SettingView{}
	for _, st := range def.Settings {
		v := SettingView{Name: st.Name, Label: st.Label, Type: st.Type, Default: st.Default.Value, Secret: sitedef.IsSecret(st)}
		if v.Label == "" {
			v.Label = st.Name
		}
		for _, o := range st.Options {
			v.Options = append(v.Options, SettingOption{Value: o.Key, Label: o.Value})
		}
		switch {
		case v.Secret:
			if sealed, ok := secrets[st.Name]; ok {
				at := sealed.UpdatedAt
				v.Set, v.UpdatedAt = true, &at
			}
		case strings.HasPrefix(st.Type, "info"):
			// Text to read, not a value: its default is the text.
		default:
			val, ok := plain[st.Name]
			v.Set = ok
			if !ok {
				val = st.Default.Value
			}
			v.Value = &val
		}
		out = append(out, v)
	}
	return out
}

// ── writes ─────────────────────────────────────────────────────────────────

// CreateDefinitionSource adds a source from a site definition. The name and
// the link default to the definition's; a definition that cannot be read is
// a *DefinitionError, one the engine cannot run is stored disabled.
func (s *Service) CreateDefinitionSource(ctx context.Context, in SourceInput, actor string) (SourceWriteResult, error) {
	def, err := parseDefinition(in.Definition)
	if err != nil {
		return SourceWriteResult{}, err
	}
	existing, err := s.st.ListIndexers(ctx)
	if err != nil {
		return SourceWriteResult{}, err
	}
	ix, secrets, fe := s.validateDefinitionSource(ctx, in, def, existing, nil)
	if len(fe) > 0 {
		return SourceWriteResult{}, &ValidationError{Fields: fe}
	}
	if len(secrets) > 0 && !s.box.Enabled() {
		return SourceWriteResult{}, ErrNoKey
	}
	id, err := s.st.NextIndexerID(ctx)
	if err != nil {
		return SourceWriteResult{}, err
	}
	ix.ID = id
	if ix.Secrets, err = s.sealSettings(id, secrets, nil); err != nil {
		return SourceWriteResult{}, err
	}
	stored, err := s.st.CreateIndexer(ctx, ix, store.SecretWrite{}, actor)
	if err != nil {
		return SourceWriteResult{}, err
	}
	stored, _ = s.refreshCaps(ctx, stored, false)
	return SourceWriteResult{SourceView: s.sourceView(stored)}, nil
}

// parseDefinition reads a definition sent in a write.
func parseDefinition(text string) (*sitedef.Definition, error) {
	if strings.TrimSpace(text) == "" {
		return nil, &DefinitionError{Problems: []string{"no definition was sent"}}
	}
	def, err := sitedef.Parse([]byte(text))
	var ie *sitedef.InvalidError
	if errors.As(err, &ie) {
		return nil, &DefinitionError{Problems: ie.Problems}
	}
	return def, err
}

// updateDefinitionSource replaces a definition source's editable fields: its
// name, link, settings, priority, categories, limits and whether it is on —
// and its definition, when a new one is sent.
func (s *Service) updateDefinitionSource(ctx context.Context, current store.Indexer, in SourceInput, ifRevision int64, actor string) (SourceWriteResult, error) {
	var def *sitedef.Definition
	var err error
	if strings.TrimSpace(in.Definition) != "" {
		if def, err = parseDefinition(in.Definition); err != nil {
			return SourceWriteResult{}, err
		}
	} else if def, err = s.definitionOf(current); err != nil {
		return SourceWriteResult{}, err
	}
	existing, err := s.st.ListIndexers(ctx)
	if err != nil {
		return SourceWriteResult{}, err
	}
	ix, secrets, fe := s.validateDefinitionSource(ctx, in, def, existing, &current)
	if len(fe) > 0 {
		return SourceWriteResult{}, &ValidationError{Fields: fe}
	}
	if len(secrets) > 0 && !s.box.Enabled() {
		return SourceWriteResult{}, ErrNoKey
	}
	ix.ID = current.ID
	if ix.Secrets, err = s.sealSettings(current.ID, secrets, current.Secrets); err != nil {
		return SourceWriteResult{}, err
	}
	for name := range ix.Secrets {
		if !isSecretSetting(def, name) {
			delete(ix.Secrets, name)
		}
	}
	// Changed how the site is reached or logged in to, or turned back on:
	// its old failures describe what no longer is.
	reset := ix.BaseURL != current.BaseURL || ix.Definition != current.Definition ||
		len(secrets) > 0 || !sameSettings(ix.Settings, current.Settings) || (ix.Enabled && !current.Enabled)
	stored, err := s.st.UpdateIndexer(ctx, ix, store.SecretWrite{}, ifRevision, reset, actor)
	if err != nil {
		return SourceWriteResult{}, err
	}
	s.sites.drop(current.ID)
	stored, _ = s.refreshCaps(ctx, stored, false)
	return SourceWriteResult{SourceView: s.sourceView(stored)}, nil
}

func sameSettings(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

func isSecretSetting(def *sitedef.Definition, name string) bool {
	for _, st := range def.Settings {
		if st.Name == name {
			return sitedef.IsSecret(st)
		}
	}
	return false
}

// sealSettings seals the secret settings a write sets, keeping the stored
// ones it does not touch; a cleared one is given as nil in set.
func (s *Service) sealSettings(id int64, set map[string]*string, stored map[string]store.SealedSetting) (map[string]store.SealedSetting, error) {
	out := map[string]store.SealedSetting{}
	for k, v := range stored {
		out[k] = v
	}
	for name, v := range set {
		if v == nil {
			delete(out, name)
			continue
		}
		table, rowID, field := store.IndexerSettingAAD(id, name)
		ct, kid, err := s.box.Seal(table, rowID, field, []byte(*v))
		if err != nil {
			return nil, err
		}
		out[name] = store.SealedSetting{CT: ct, KID: kid, UpdatedAt: time.Now().UTC()}
	}
	return out, nil
}

// validateDefinitionSource checks a write of a definition source and returns
// the row to store and the secret settings it sets (nil: cleared).
func (s *Service) validateDefinitionSource(ctx context.Context, in SourceInput, def *sitedef.Definition, existing []store.Indexer, current *store.Indexer) (store.Indexer, map[string]*string, []FieldError) {
	var fe []FieldError
	idStr := ""
	if current != nil {
		idStr = strconv.FormatInt(current.ID, 10)
	}
	add := func(field, msg string) {
		fe = append(fe, FieldError{Entity: "source", ID: idStr, Field: field, Message: msg})
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		if current != nil {
			name = current.Name
		} else {
			name = strings.TrimSpace(def.Name)
		}
	}
	switch {
	case name == "":
		add("name", "required")
	case len(name) > 64 || strings.ContainsFunc(name, unicode.IsControl):
		add("name", "at most 64 characters, no control characters")
	default:
		for _, e := range existing {
			if (current == nil || e.ID != current.ID) && strings.EqualFold(e.Name, name) {
				add("name", "a search source with this name already exists")
				break
			}
		}
	}

	link := strings.TrimSpace(in.Link)
	if link == "" && current != nil {
		link = current.BaseURL
	}
	if link == "" && len(def.Links) > 0 {
		link = def.Links[0]
	}
	if !oneOfLinks(link, def.Links) {
		add("link", "one of the definition's links")
	} else if err := s.sitePolicy.Check(link); err != nil {
		add("link", err.Error())
	} else if err := s.policy.CheckResolved(ctx, link); err != nil {
		add("link", err.Error())
	}

	definitionText := in.Definition
	if strings.TrimSpace(definitionText) == "" && current != nil {
		definitionText = current.Definition
	}

	// The settings: the plain ones stored as they are, the secret ones to
	// be sealed.
	plain := map[string]string{}
	if current != nil {
		for k, v := range current.Settings {
			plain[k] = v
		}
	}
	secrets := map[string]*string{}
	known := map[string]sitedef.Setting{}
	for _, st := range def.Settings {
		known[st.Name] = st
	}
	for name, v := range in.Settings {
		st, ok := known[name]
		field := "settings." + name
		switch {
		case !ok:
			add(field, "the definition has no such setting")
			continue
		case !v.Present:
			continue
		case strings.HasPrefix(st.Type, "info"):
			add(field, "this is text to read, not a setting")
			continue
		}
		if v.Clear {
			if sitedef.IsSecret(st) {
				secrets[name] = nil
			} else {
				delete(plain, name)
			}
			continue
		}
		val := v.Value
		switch st.Type {
		case "checkbox":
			b, err := strconv.ParseBool(strings.TrimSpace(val))
			if err != nil {
				add(field, "true or false")
				continue
			}
			val = strconv.FormatBool(b)
		case "select":
			if _, ok := st.Options.Get(val); !ok {
				add(field, "one of the setting's options")
				continue
			}
		default:
			if len(val) > 8192 || strings.ContainsFunc(val, func(r rune) bool { return unicode.IsControl(r) && r != '\t' }) {
				add(field, "at most 8192 characters, no control characters")
				continue
			}
		}
		if sitedef.IsSecret(st) {
			secrets[name] = &val
		} else {
			plain[name] = val
		}
	}
	for name := range plain {
		if st, ok := known[name]; !ok || sitedef.IsSecret(st) || strings.HasPrefix(st.Type, "info") {
			delete(plain, name)
		}
	}
	// A stored secret goes only where it was stored for: to the link and
	// by the definition it was saved with. Kept across a change of either,
	// it would go wherever the change sends it.
	if current != nil && (link != current.BaseURL || definitionText != current.Definition) {
		for name := range current.Secrets {
			if _, written := secrets[name]; !written && isSecretSetting(def, name) {
				add("settings."+name, "enter it again, or clear it: a stored secret is only sent to the link and by the definition it was saved for")
			}
		}
	}

	cats := defaultCategories
	switch {
	case in.Categories != nil:
		cats = indexer.Categories{Movie: cleanCategories(in.Categories.Movie), TV: cleanCategories(in.Categories.TV)}
		if cats.Movie == nil || cats.TV == nil {
			add("categories", "category ids are whole numbers between 1 and 999999, at most 100 per kind")
		}
	case current != nil:
		cats = indexer.Categories{Movie: current.Categories.Movie, TV: current.Categories.TV}
	}
	priority := 0
	if in.Priority != nil {
		priority = *in.Priority
	} else if current != nil {
		priority = current.Priority
	}
	if priority < -1000 || priority > 1000 {
		add("priority", "must be between -1000 and 1000")
	}
	// A new source is on unless the definition logs in and no setting was
	// sent: it could only fail its first login.
	enabled := !def.HasLogin() || len(in.Settings) > 0
	if in.Enabled != nil {
		enabled = *in.Enabled
	} else if current != nil {
		enabled = current.Enabled
	}
	if why := def.CannotRun(); why != "" {
		if in.Enabled != nil && *in.Enabled {
			add("enabled", "cannot run here: "+why)
		}
		enabled = false
	}
	limit := func(field string, o OptionalInt, stored *int) *int {
		v := o.Value
		if !o.Set && current != nil {
			v = stored
		}
		if v != nil && (*v < 1 || *v > 1_000_000) {
			add(field, "leave empty for no limit, or between 1 and 1000000")
		}
		return v
	}
	var storedQ, storedG *int
	if current != nil {
		storedQ, storedG = current.QueryLimitDay, current.GrabLimitDay
	}
	return store.Indexer{
		Kind: store.KindDefinition, Name: name, Protocol: sitedef.Protocol, BaseURL: link, APIPath: "",
		Categories: store.IndexerCategories{Movie: cats.Movie, TV: cats.TV},
		Priority:   priority, Enabled: enabled,
		QueryLimitDay: limit("queryLimitDay", in.QueryLimitDay, storedQ),
		GrabLimitDay:  limit("grabLimitDay", in.GrabLimitDay, storedG),
		Definition:    definitionText, Settings: plain,
	}, secrets, fe
}

// oneOfLinks reports whether link is one of a definition's links.
func oneOfLinks(link string, links []string) bool {
	if _, err := url.Parse(link); err != nil || link == "" {
		return false
	}
	for _, l := range links {
		if sameEndpoint(l, link) {
			return true
		}
	}
	return false
}

// ── tests ──────────────────────────────────────────────────────────────────

// testDefinition logs in to a site afresh (when its definition has a login)
// and runs one search without keywords, saying what happened.
func (s *Service) testDefinition(ctx context.Context, site *sitedef.Site) SourceTestResult {
	done, err := s.slot(ctx)
	if err != nil {
		return SourceTestResult{Error: err.Error()}
	}
	defer done()
	cctx, cancel := context.WithTimeout(ctx, 2*s.timing.manualPerSource)
	defer cancel()
	r := site.Test(cctx)
	caps := site.Definition().SourceCaps()
	return SourceTestResult{
		OK: r.Error == "", Error: r.Error, Items: r.Rows, Caps: caps,
		Login: r.Login, Titles: r.Titles, Message: r.Message, err: r.Err,
	}
}

// testStoredDefinition tests a stored definition source as it is: the test
// counts as a query, and its outcome is the source's health — a failed login
// turns it off, a bot challenge backs it off.
func (s *Service) testStoredDefinition(ctx context.Context, ix store.Indexer) (SourceTestResult, error) {
	if why := s.cannotRun(ix); why != "" {
		return SourceTestResult{Error: "cannot run here: " + why, Message: "cannot run here: " + why}, nil
	}
	src := indexer.Source{ID: ix.ID, Name: ix.Name}
	if err := s.openDefinitionSource(ix, &src); err != nil {
		return SourceTestResult{Error: "the stored secret settings cannot be opened with the configured ACQUIRE_CONFIG_KEY"}, nil
	}
	site := src.Runner.(sitedef.Runner).Site
	res := s.testDefinition(ctx, site)
	_, _ = s.st.ReserveIndexerQuery(ctx, ix.ID, nil)
	if body, err := json.Marshal(res.Caps); err == nil {
		_ = s.st.SetIndexerCaps(ctx, ix.ID, body)
	}
	s.recordOutcome(ctx, src, res.err)
	return res, nil
}

// testUnsavedDefinition tests a definition that is not saved, with the
// settings sent — and, for an edit of a stored source at the same link and
// definition, its stored secrets where none is sent. Nothing is recorded.
func (s *Service) testUnsavedDefinition(ctx context.Context, in SourceInput) (SourceTestResult, error) {
	var current *store.Indexer
	if in.ID > 0 {
		if c, err := s.st.GetIndexer(ctx, in.ID); err == nil && c.Kind == store.KindDefinition {
			current = &c
		}
	}
	text := in.Definition
	if strings.TrimSpace(text) == "" && current != nil {
		text = current.Definition
	}
	def, err := parseDefinition(text)
	if err != nil {
		return SourceTestResult{}, err
	}
	probe := in
	probe.Definition = text
	if strings.TrimSpace(probe.Name) == "" {
		probe.Name = "test"
	}
	ix, secrets, fe := s.validateDefinitionSource(ctx, probe, def, nil, current)
	var blocking []FieldError
	for _, f := range fe {
		if f.Field == "link" || strings.HasPrefix(f.Field, "settings.") {
			blocking = append(blocking, f)
		}
	}
	if len(blocking) > 0 {
		return SourceTestResult{}, &ValidationError{Fields: blocking}
	}
	settings := map[string]string{}
	for k, v := range ix.Settings {
		settings[k] = v
	}
	if current != nil && current.BaseURL == ix.BaseURL && current.Definition == text {
		stored, err := s.openSettings(*current)
		if err != nil {
			return SourceTestResult{}, fmt.Errorf("the stored secret settings cannot be opened: %w", err)
		}
		for name := range current.Secrets {
			settings[name] = stored[name]
		}
	}
	for name, v := range secrets {
		if v == nil {
			delete(settings, name)
		} else {
			settings[name] = *v
		}
	}
	if why := def.CannotRun(); why != "" {
		return SourceTestResult{Error: "cannot run here: " + why, Message: "cannot run here: " + why}, nil
	}
	site, err := s.newSite(def, settings, ix.BaseURL)
	if err != nil {
		return SourceTestResult{}, err
	}
	return s.testDefinition(ctx, site), nil
}

// ── release files ──────────────────────────────────────────────────────────

// definitionSite is the site of a definition source, opened; nil when the
// source is none (or is gone).
func (s *Service) definitionSite(ctx context.Context, indexerID int64) (*sitedef.Site, indexer.Source, error) {
	if indexerID <= 0 || s.st == nil {
		return nil, indexer.Source{}, nil
	}
	ix, err := s.st.GetIndexer(ctx, indexerID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, indexer.Source{}, nil
	}
	if err != nil {
		return nil, indexer.Source{}, err
	}
	if ix.Kind != store.KindDefinition {
		return nil, indexer.Source{}, nil
	}
	src := indexer.Source{ID: ix.ID, Name: ix.Name}
	if why := s.cannotRun(ix); why != "" {
		return nil, src, cannotRunHereErr(why)
	}
	if ix.BackoffUntil != nil && ix.BackoffUntil.After(time.Now()) {
		// Not asked, not logged in to, while it backs off: the grab waits.
		return nil, src, backingOffErr(*ix.BackoffUntil)
	}
	if err := s.openDefinitionSource(ix, &src); err != nil {
		return nil, src, err
	}
	return src.Runner.(sitedef.Runner).Site, src, nil
}

// cannotRunHereText and backingOffText are what a definition source's release cannot be fetched for,
// in the words the reader of a grab not made (store.ClassifyTarget) reads.
func cannotRunHereText(why string) string { return "cannot run here: " + why }

func backingOffText(until time.Time) string {
	return "the source is backing off until " + until.UTC().Format(backingOffClock)
}

// backingOffClock is the time of day a source backs off until, as the sentence says it.
const backingOffClock = "15:04 UTC"

// cannotRunHereErr is a definition source that cannot run here, with its cause.
func cannotRunHereErr(why string) error {
	return because(errors.New(cannotRunHereText(why)), store.TargetCause{Code: store.CauseSourceCannotRun, Text: why})
}

// backingOffErr is a definition source that backs off until a time, with its cause.
func backingOffErr(until time.Time) error {
	at := until.UTC()
	return because(errors.New(backingOffText(until)),
		store.TargetCause{Code: store.CauseSourceBackingOff, Until: at.Format(backingOffClock), UntilAt: &at})
}

// fetchDefinitionRelease fetches a release file with its source's session:
// the file the definition leads to, or a magnet. A login that fails, or a
// site that challenges or refuses, is the source's health as a search's
// would be.
func (s *Service) fetchDefinitionRelease(ctx context.Context, site *sitedef.Site, src indexer.Source, link, title string) (fetched, error) {
	caller := ctx
	ctx, cancel := context.WithTimeout(ctx, definitionFetchLimit)
	defer cancel()
	p, err := site.Download(ctx, link)
	if err != nil {
		// told by the time limit set here, not by the error: what the site returns need not keep the context's error in its chain
		timedOut := ranOutOfTime(caller, ctx)
		switch indexer.KindOf(err) {
		case indexer.KindOther:
			return fetched{}, badRelease{fetchingErrWhen(timedOut, err)}
		default:
			s.recordOutcome(ctx, src, err)
			return fetched{}, unavailable{error: fetchingErrWhen(timedOut, err)}
		}
	}
	if p.Magnet != "" {
		return fetched{Kind: "torrent", Magnet: p.Magnet}, nil
	}
	kind := sniffRelease(p.Body)
	switch kind {
	case "torrent":
		if len(p.Body) > maxTorrentBytes {
			return fetched{}, badRelease{because(fmt.Errorf("the .torrent file is larger than %d MiB", maxTorrentBytes>>20),
				store.TargetCause{Code: store.CauseFileTooLarge, SizeLimit: fmt.Sprintf("%d MiB", maxTorrentBytes>>20)})}
		}
	case "usenet":
	default:
		// Something else where the file should be: this release's link is
		// broken, the source is not.
		return fetched{}, badRelease{notReleaseFileErr("torrent")}
	}
	name := p.Name
	if name == "" {
		name = title
	}
	ext := ".torrent"
	if kind == "usenet" {
		ext = ".nzb"
	}
	base := payloadBase(name)
	if base == "" {
		base = "release"
	}
	return fetched{Kind: kind, Body: p.Body, Name: base + ext}, nil
}
