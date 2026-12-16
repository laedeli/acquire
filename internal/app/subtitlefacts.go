package app

import (
	"github.com/laedeli/acquire/internal/store"
)

// The facts of a subtitles item, each apart: fixed lists, written once. The
// console reads these; the item's `detail` line is the same facts in one string
// and goes with the next minor version of the API.

// Where the subtitle a title has came from (SubtitleItem.Source).
const (
	SubSourceAcquire    = "acquire"    // acquire downloaded and attached it
	SubSourceFile       = "file"       // it came with the file
	SubSourceSeparately = "separately" // it was added to the title on its own
	SubSourceAI         = "ai"         // the title's own, made by AI
)

// What a found match waits for (SubtitleItem.Queue).
const (
	SubQueueToday         = "today"          // it is in today's downloads
	SubQueueDailyLimit    = "daily limit"    // it waits for a later day's downloads
	SubQueueDownloadsOff  = "downloads off"  // nothing is downloaded on its own
	SubQueueNotAttachable = "not attachable" // the title can't take a subtitle yet
)

// The state of a wanted row's search where nothing else says it
// (SubtitleItem.Search).
const (
	SubSearchAsked       = "asked"        // an admin asked for it to be searched next
	SubSearchNotSearched = "not searched" // it was never searched
)

// The kind of the next try of a failed want (SubtitleItem.Retry).
const (
	SubRetrySame    = store.SubtitleRetrySame
	SubRetryAnother = store.SubtitleRetryAnother
	SubRetryNone    = store.SubtitleRetryNone
)

// The script of a subtitle the title has in the other characters
// (SubtitleItem.OtherScript).
const (
	SubScriptHans = "hans"
	SubScriptHant = "hant"
)

// What keeps a language from a title, as a short term of a fixed list
// (SubtitleItem.Trouble). Only these go to the client: the source's and the
// catalog's words are the want's detail, and go no further than `why`.
const (
	TroubleNothingFound   = "nothing found"
	TroubleOnlyMachine    = "machine translations only"
	TroubleNothingUsable  = "nothing usable"
	TroubleSearchFailed   = "search failed"
	TroubleResultUnread   = "result unreadable"
	TroubleSourceRefused  = "refused by source"
	TroubleFileUnusable   = "file unusable"
	TroubleLinkFailed     = "link failed"
	TroubleFileUnreadable = "file unreadable"
	TroubleCatalogRefused = "refused by catalog"
	TroubleNotListed      = "not in catalog"
	TroubleFailed         = "failed"
)

// TroubleWords is the whole list a trouble is one of.
var TroubleWords = []string{TroubleNothingFound, TroubleOnlyMachine, TroubleNothingUsable, TroubleSearchFailed,
	TroubleResultUnread, TroubleSourceRefused, TroubleFileUnusable, TroubleLinkFailed, TroubleFileUnreadable,
	TroubleCatalogRefused, TroubleNotListed, TroubleFailed}

// oldTroubles are the sentences a trouble was stored as before it became a
// term. A row written then still holds one; it is read as its term. No row is
// rewritten.
var oldTroubles = map[string]string{
	"nothing found":                    TroubleNothingFound,
	"only machine translations":        TroubleOnlyMachine,
	"nothing usable found":             TroubleNothingUsable,
	"the search failed":                TroubleSearchFailed,
	"the last result couldn't be read": TroubleResultUnread,
	"the source refused the file":      TroubleSourceRefused,
	"the file can't be used":           TroubleFileUnusable,
	"the file's link didn't work":      TroubleLinkFailed,
	"can't read the file":              TroubleFileUnreadable,
	"the catalog refused it":           TroubleCatalogRefused,
	"the catalog doesn't list it":      TroubleNotListed,
	"it failed":                        TroubleFailed,
}

// troubleTerm is a stored trouble as a term: an old sentence is mapped to its
// term, a term and any other text stay as they are.
func troubleTerm(t string) string {
	if term, ok := oldTroubles[t]; ok {
		return term
	}
	return t
}

// maxTrouble is the most characters a trouble has.
const maxTrouble = 120

var troubles = map[string]bool{
	TroubleNothingFound: true, TroubleOnlyMachine: true, TroubleNothingUsable: true, TroubleSearchFailed: true,
	TroubleResultUnread: true, TroubleSourceRefused: true, TroubleFileUnusable: true, TroubleLinkFailed: true,
	TroubleFileUnreadable: true, TroubleCatalogRefused: true, TroubleNotListed: true, TroubleFailed: true,
}

// troubleWords is a want's trouble as it goes to the client: acquire's own
// words from the list above, at most maxTrouble characters, or empty. Anything
// else stored in the column is not sent.
func troubleWords(t string) string {
	if !troubles[t] {
		return ""
	}
	if r := []rune(t); len(r) > maxTrouble {
		return string(r[:maxTrouble])
	}
	return t
}

// hasSource says where the subtitle a title has came from.
func hasSource(w store.SubtitleWant) string {
	switch {
	case w.SubtitleID != "":
		return SubSourceAcquire
	case w.HasKind == "ai":
		return SubSourceAI
	case w.HasKind == "attached":
		return SubSourceSeparately
	}
	return SubSourceFile
}

// otherScript is the want's other script from the fixed list, or empty.
func otherScript(s string) string {
	if s == SubScriptHans || s == SubScriptHant {
		return s
	}
	return ""
}
