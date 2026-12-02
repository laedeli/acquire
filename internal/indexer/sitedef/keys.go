package sitedef

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// shape is what the format allows at one place of a definition: the keys of a
// mapping and the shape of each value, or the shape of every value of a
// mapping whose keys are free (fields, inputs), or of every item of a list.
type shape struct {
	keys map[string]*shape
	free *shape
	item *shape
}

// any is a value the walk does not look into.
var anyValue = &shape{}

func object(kv ...any) *shape {
	s := &shape{keys: map[string]*shape{}}
	for i := 0; i+1 < len(kv); i += 2 {
		v, _ := kv[i+1].(*shape)
		if v == nil {
			v = anyValue
		}
		s.keys[kv[i].(string)] = v
	}
	return s
}

func listOf(item *shape) *shape { return &shape{item: item} }
func mapOf(value *shape) *shape { return &shape{free: value} }

// The format's keys, as its schema lists them. A key outside them is a part of
// the format the engine does not know: the definition is not run, and the
// reason names the key and its line.
var definitionShape = func() *shape {
	filter := object("name", nil, "args", nil)
	filters := listOf(filter)
	sel := object("selector", nil, "attribute", nil, "optional", nil, "default", nil, "case", nil,
		"remove", nil, "text", nil, "filters", filters, "usebeforeresponse", nil)
	errBlock := object("path", nil, "selector", nil, "message", sel)
	return object(
		"id", nil, "replaces", nil, "name", nil, "description", nil, "language", nil, "type", nil,
		"encoding", nil, "followredirect", nil, "testlinktorrent", nil, "requestDelay", nil,
		"links", nil, "legacylinks", nil, "certificates", nil,
		"caps", object(
			"categories", nil,
			"categorymappings", listOf(object("id", nil, "cat", nil, "desc", nil, "default", nil)),
			"modes", object("search", nil, "tv-search", nil, "movie-search", nil, "music-search", nil, "book-search", nil),
			"allowrawsearch", nil, "allowtvsearchimdb", nil),
		"settings", listOf(object("name", nil, "label", nil, "type", nil, "default", nil, "options", nil, "defaults", nil)),
		"login", object(
			"method", nil, "cookies", nil, "path", nil, "submitpath", nil, "form", nil,
			"captcha", object("type", nil, "selector", nil, "input", nil),
			"inputs", nil, "selectors", nil,
			"selectorinputs", mapOf(sel), "getselectorinputs", mapOf(sel),
			"error", listOf(errBlock),
			"test", object("path", nil, "selector", nil),
			"headers", nil),
		"search", object(
			"path", nil,
			"paths", listOf(object("path", nil, "method", nil, "followredirect", nil, "categories", nil,
				"inputs", nil, "inheritinputs", nil, "queryseparator", nil,
				"response", object("type", nil, "noResultsMessage", nil))),
			"allowEmptyInputs", nil, "inputs", nil, "headers", nil,
			"keywordsfilters", filters, "error", listOf(errBlock), "preprocessingfilters", filters,
			"rows", object("after", nil, "dateheaders", sel, "selector", nil, "attribute", nil, "optional", nil,
				"multiple", nil, "missingAttributeEqualsNoResults", nil, "case", nil, "remove", nil, "text", nil,
				"filters", filters, "count", sel),
			"fields", mapOf(sel)),
		"download", object(
			"method", nil,
			"before", object("path", nil, "pathselector", sel, "method", nil, "inputs", nil, "queryseparator", nil),
			"selectors", listOf(sel),
			"infohash", object("hash", sel, "title", sel, "usebeforeresponse", nil),
			"headers", nil),
	)
}()

// unknownKeys names every key of a definition the format does not have.
func unknownKeys(root *yaml.Node) []string {
	var out []string
	var walk func(n *yaml.Node, s *shape, path string)
	walk = func(n *yaml.Node, s *shape, path string) {
		if s == nil || s == anyValue {
			return
		}
		switch n.Kind {
		case yaml.MappingNode:
			for i := 0; i+1 < len(n.Content); i += 2 {
				k, v := n.Content[i], n.Content[i+1]
				at := strings.TrimPrefix(path+"."+k.Value, ".")
				switch {
				case s.free != nil:
					walk(v, s.free, at)
				case s.keys != nil:
					next, ok := s.keys[k.Value]
					if !ok {
						out = append(out, fmt.Sprintf("it uses %s (line %d), which the engine does not know", at, k.Line))
						continue
					}
					walk(v, next, at)
				}
			}
		case yaml.SequenceNode:
			if s.item != nil {
				for _, c := range n.Content {
					walk(c, s.item, path)
				}
			}
		}
	}
	walk(root, definitionShape, "")
	return out
}

// mentions reports whether any value of the definition contains text.
func mentions(n *yaml.Node, text string) bool {
	if n.Kind == yaml.ScalarNode {
		return strings.Contains(n.Value, text)
	}
	for _, c := range n.Content {
		if mentions(c, text) {
			return true
		}
	}
	return false
}

var absoluteURL = regexp.MustCompile(`(?i)\bhttps?://([a-z0-9.-]+)`)

// namedHosts are the hosts the definition's values name in an absolute
// address, in lower case without www.; a host a template builds is none.
func namedHosts(n *yaml.Node) []string {
	seen := map[string]bool{}
	var out []string
	var walk func(*yaml.Node)
	walk = func(n *yaml.Node) {
		if n.Kind == yaml.ScalarNode {
			for _, m := range absoluteURL.FindAllStringSubmatch(n.Value, -1) {
				h := strings.TrimPrefix(strings.Trim(strings.ToLower(m[1]), "."), "www.")
				if h != "" && strings.Contains(h, ".") && !seen[h] {
					seen[h] = true
					out = append(out, h)
				}
			}
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(n)
	return out
}

// templates are every value of the definition that is a template.
func templates(n *yaml.Node) []*yaml.Node {
	var out []*yaml.Node
	if n.Kind == yaml.ScalarNode && strings.Contains(n.Value, "{{") {
		return []*yaml.Node{n}
	}
	for _, c := range n.Content {
		out = append(out, templates(c)...)
	}
	return out
}
