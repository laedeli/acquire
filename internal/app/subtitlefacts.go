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

// What keeps a language from a title, in acquire's own words
// (SubtitleItem.Trouble). Only these go to the client: the source's and the
// catalog's words are the want's detail, and go no further than `why`.
const (
	TroubleNothingFound   = "nothing found"
	TroubleOnlyMachine    = "only machine translations"
	TroubleNothingUsable  = "nothing usable found"
	TroubleSearchFailed   = "the search failed"
	TroubleResultUnread   = "the last result couldn't be read"
	TroubleSourceRefused  = "the source refused the file"
	TroubleFileUnusable   = "the file can't be used"
	TroubleLinkFailed     = "the file's link didn't work"
	TroubleFileUnreadable = "can't read the file"
	TroubleCatalogRefused = "the catalog refused it"
	TroubleNotListed      = "the catalog doesn't list it"
	TroubleFailed         = "it failed"
)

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
