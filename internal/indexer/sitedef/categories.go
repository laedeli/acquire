package sitedef

import (
	"sort"
	"strings"

	"github.com/laedeli/acquire/internal/indexer"
)

// standardCategories are the newznab standard categories by the names the
// format maps a site's categories to.
var standardCategories = map[string]int{
	"Console": 1000, "Console/NDS": 1010, "Console/PSP": 1020, "Console/Wii": 1030, "Console/XBox": 1040,
	"Console/XBox 360": 1050, "Console/Wiiware": 1060, "Console/XBox 360 DLC": 1070, "Console/PS3": 1080,
	"Console/Other": 1090, "Console/3DS": 1110, "Console/PS Vita": 1120, "Console/WiiU": 1130,
	"Console/XBox One": 1140, "Console/PS4": 1180,
	"Movies": 2000, "Movies/Foreign": 2010, "Movies/Other": 2020, "Movies/SD": 2030, "Movies/HD": 2040,
	"Movies/UHD": 2045, "Movies/BluRay": 2050, "Movies/3D": 2060, "Movies/DVD": 2070, "Movies/WEB-DL": 2080,
	"Audio": 3000, "Audio/MP3": 3010, "Audio/Video": 3020, "Audio/Audiobook": 3030, "Audio/Lossless": 3040,
	"Audio/Other": 3050, "Audio/Foreign": 3060,
	"PC": 4000, "PC/0day": 4010, "PC/ISO": 4020, "PC/Mac": 4030, "PC/Mobile-Other": 4040, "PC/Games": 4050,
	"PC/Mobile-iOS": 4060, "PC/Mobile-Android": 4070,
	"TV": 5000, "TV/WEB-DL": 5010, "TV/Foreign": 5020, "TV/SD": 5030, "TV/HD": 5040, "TV/UHD": 5045,
	"TV/Other": 5050, "TV/Sport": 5060, "TV/Anime": 5070, "TV/Documentary": 5080,
	"XXX": 6000, "XXX/DVD": 6010, "XXX/WMV": 6020, "XXX/XviD": 6030, "XXX/x264": 6040, "XXX/UHD": 6045,
	"XXX/Pack": 6050, "XXX/ImageSet": 6060, "XXX/Other": 6070, "XXX/SD": 6080, "XXX/WEB-DL": 6090,
	"Books": 7000, "Books/Mags": 7010, "Books/EBook": 7020, "Books/Comics": 7030, "Books/Technical": 7040,
	"Books/Other": 7050, "Books/Foreign": 7060,
	"Other": 8000, "Other/Misc": 8010, "Other/Hashed": 8020,
}

// standardName is a standard category's name by its id.
var standardName = func() map[int]string {
	out := map[int]string{}
	for name, id := range standardCategories {
		out[id] = name
	}
	return out
}()

// standardID is a standard category's id by its name, in any case; 0 when the
// name is none of them.
func standardID(name string) int {
	if id, ok := standardCategories[strings.TrimSpace(name)]; ok {
		return id
	}
	for n, id := range standardCategories {
		if strings.EqualFold(n, strings.TrimSpace(name)) {
			return id
		}
	}
	return 0
}

// mapping is one site category and the standard category it is filed under.
type mapping struct {
	site string
	desc string
	std  int
}

// mappings are the definition's category mappings, in either of the format's
// forms.
func (d *Definition) mappings() []mapping {
	var out []mapping
	for _, kv := range d.Caps.Categories {
		if id := standardID(kv.Value); id > 0 {
			out = append(out, mapping{site: kv.Key, desc: kv.Value, std: id})
		}
	}
	for _, m := range d.Caps.CategoryMappings {
		if id := standardID(m.Cat); id > 0 {
			out = append(out, mapping{site: m.ID.Value, desc: m.Desc, std: id})
		}
	}
	return out
}

// siteCategories are the site's categories a search scoped to standard ones
// asks for: those filed under one of them, a parent (5000) taking its
// children (5040) along. None when the scope is empty, or when nothing maps.
func (d *Definition) siteCategories(std []int) []string {
	if len(std) == 0 {
		return []string{}
	}
	want := map[int]bool{}
	for _, c := range std {
		want[c] = true
	}
	seen := map[string]bool{}
	out := []string{}
	for _, m := range d.mappings() {
		if (want[m.std] || want[m.std/1000*1000]) && !seen[m.site] {
			seen[m.site] = true
			out = append(out, m.site)
		}
	}
	return out
}

// standardOf are the standard categories a site's category is filed under;
// byDesc reads it as a category's description (categorydesc).
func (d *Definition) standardOf(value string, byDesc bool) []int {
	value = strings.TrimSpace(value)
	var out []int
	seen := map[int]bool{}
	for _, m := range d.mappings() {
		key := m.site
		if byDesc {
			key = m.desc
		}
		if strings.EqualFold(key, value) && !seen[m.std] {
			seen[m.std] = true
			out = append(out, m.std)
		}
	}
	return out
}

// capsCategories are the standard categories the site files releases under,
// as caps list them: the parents, each with the children the site uses.
func (d *Definition) capsCategories() []indexer.Category {
	used := map[int]bool{}
	for _, m := range d.mappings() {
		used[m.std] = true
		used[m.std/1000*1000] = true
	}
	var parents []int
	for id := range used {
		if id%1000 == 0 {
			parents = append(parents, id)
		}
	}
	sort.Ints(parents)
	out := []indexer.Category{}
	for _, p := range parents {
		c := indexer.Category{ID: p, Name: standardName[p]}
		var subs []int
		for id := range used {
			if id/1000*1000 == p && id != p {
				subs = append(subs, id)
			}
		}
		sort.Ints(subs)
		for _, s := range subs {
			c.Subcats = append(c.Subcats, indexer.Category{ID: s, Name: standardName[s]})
		}
		out = append(out, c)
	}
	return out
}

// SourceCaps is what the definition offers, as caps say it: the typed searches its
// modes take with their parameters, and the categories it files releases
// under.
func (d *Definition) SourceCaps() *indexer.Caps {
	mode := func(name string, always bool) indexer.SearchMode {
		params, ok := d.Caps.Modes[name]
		m := indexer.SearchMode{Available: ok || always, Params: []string{}}
		for _, p := range params {
			m.Params = append(m.Params, strings.ToLower(strings.TrimSpace(p)))
		}
		if m.Available && len(m.Params) == 0 {
			m.Params = []string{"q"}
		}
		return m
	}
	return &indexer.Caps{
		Server:      indexer.CapsServer{Title: clip(d.Name, 120)},
		Search:      mode("search", true),
		TVSearch:    mode("tv-search", false),
		MovieSearch: mode("movie-search", false),
		Categories:  d.capsCategories(),
	}
}
