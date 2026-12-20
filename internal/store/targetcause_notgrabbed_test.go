package store

import (
	"reflect"
	"strings"
	"testing"
)

// clipped is a writer's clip of a sentence to 300 bytes, as internal/app does it.
func clipped300(s string) string {
	if len(s) <= 300 {
		return s
	}
	cut := 300 - len("…")
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut] + "…"
}

// the three sentences a reason can stand in
func around(inner string) (later, blocked, plain string) {
	return "not grabbed for now: " + inner + "; searched again later",
		"not grabbed: " + inner + "; that release is blocked for it",
		"not grabbed: " + inner
}

const replaceTail = "; a replacement counts twice its 8.0 GB: its copy and the new package, while the old original is kept until the new version is verified"

// Every reason that can stand in the three sentences reads as its code with its
// values, in each of the three; the sentence adds the outcome and nothing else.
func TestTheSentencesOfAGrabNotMade(t *testing.T) {
	for _, c := range []struct {
		inner string
		want  TargetCause // without the outcome
	}{
		// the link and the file
		{"release link refused: the address is in a private range", TargetCause{Code: CauseLinkRefused, Text: "the address is in a private range"}},
		{"release link is not a valid URL", TargetCause{Code: CauseLinkInvalid}},
		{"the source answered HTTP 404 for the release file", TargetCause{Code: CauseSourceRefusedFile, HTTPStatus: n(404)}},
		{"the source answered HTTP 503 for the release file", TargetCause{Code: CauseSourceRefusedFile, HTTPStatus: n(503)}},
		{"the an NZB is larger than 50 MiB", TargetCause{Code: CauseFileTooLarge, SizeLimit: "50 MiB"}},
		{"the a .torrent file is larger than 10 MiB", TargetCause{Code: CauseFileTooLarge, SizeLimit: "10 MiB"}},
		{"the .torrent file is larger than 10 MiB", TargetCause{Code: CauseFileTooLarge, SizeLimit: "10 MiB"}},
		// the request and the title
		{"its request awaits an admin's approval: approve it in the requests view first", TargetCause{Code: CauseAwaitsApproval}},
		{"acquire no longer watches it: nothing of it is grabbed on its own", TargetCause{Code: CauseNotMonitored}},
		{"the releases found are over the limits of the rule that approved its request: it waits for an admin", TargetCause{Code: CauseOverRuleLimit}},
		{"Example Show has no target to grab for", TargetCause{Code: CauseNoTarget}},
		{"Example.Show.2020.1080p-GRP names no episode or season of Example Show", TargetCause{Code: CauseNamesNoEpisode, Release: "Example.Show.2020.1080p-GRP"}},
		{"Example.Show.S02E05.1080p-GRP does not hold S01E02", TargetCause{Code: CauseWrongEpisode, Release: "Example.Show.S02E05.1080p-GRP"}},
		{"Example.Show.S09E01.720p-GRP holds no episode acquire tracks of Example Show", TargetCause{Code: CauseNoTrackedEpisode, Release: "Example.Show.S09E01.720p-GRP"}},
		// downloads at their limit, not counted: the codes of the other sentences
		{"refusing grab: 3 download(s) already in flight (cap 3)", TargetCause{Code: CauseWaitingForSlot, Downloads: n(3), DownloadLimit: n(3)}},
		{"refusing grab: 0 download(s) in flight or on their way (cap 2)", TargetCause{Code: CauseWaitingForSlot, Downloads: n(0), DownloadLimit: n(2)}},
		{"refusing grab: cannot count active downloads: connection refused", TargetCause{Code: CauseSlotsUnknown, Text: "connection refused"}},
		// the volumes
		{"refusing grab: the downloads volume: statfs /downloads: input/output error", TargetCause{Code: CauseVolumeUnreadable, Volume: VolumeDownloads, Text: "statfs /downloads: input/output error"}},
		// the storage guard's sentences do not say which path they measured: no volume
		{"refusing grab: statfs /media: input/output error", TargetCause{Code: CauseVolumeUnreadable, Text: "statfs /media: input/output error"}},
		{"refusing grab: storage guard: no path configured", TargetCause{Code: CauseVolumeUnreadable, Text: "storage guard: no path configured"}},
		{"refusing grab: statfs /media: input/output error" + replaceTail, TargetCause{Code: CauseVolumeUnreadable, Text: "statfs /media: input/output error"}},
		{"waiting for room: the downloads volume keeps a 20.0 GB reserve and has 12.5 GB free", TargetCause{Code: CauseBelowReserve, Volume: VolumeDownloads, Free: "12.5 GB", Reserve: "20.0 GB"}},
		{"waiting for room: this NZB needs 60.0 GB on the downloads volume (twice its 20.0 GB, for the archive and its unpacking, and the 20.0 GB reserve) and 31.0 GB is free",
			TargetCause{Code: CauseNoRoom, Volume: VolumeDownloads, Needed: "60.0 GB", Free: "31.0 GB"}},
		{"waiting for room: this release needs 30.0 GB on the downloads volume (its 10.0 GB and the 20.0 GB reserve) and 1.2 TB is free",
			TargetCause{Code: CauseNoRoom, Volume: VolumeDownloads, Needed: "30.0 GB", Free: "1.2 TB"}},
		{"refusing grab: 40.0 GB free is below the 100.0 GB floor", TargetCause{Code: CauseBelowReserve, Free: "40.0 GB", Reserve: "100.0 GB"}},
		{"refusing grab: 40.0 GB free is below the 100.0 GB floor" + replaceTail, TargetCause{Code: CauseBelowReserve, Free: "40.0 GB", Reserve: "100.0 GB"}},
		{"refusing grab: needs 80.0 GB (30.0 GB + 50.0 GB headroom) but only 70.0 GB free", TargetCause{Code: CauseNoRoom, Needed: "80.0 GB", Free: "70.0 GB"}},
		{"refusing grab: needs 80 MB (30 MB + 50 MB headroom) but only 70 MB free" + replaceTail, TargetCause{Code: CauseNoRoom, Needed: "80 MB", Free: "70 MB"}},
		// the clients and the sources
		{"no download client is enabled — add one under download clients", TargetCause{Code: CauseNoClient}},
		{"no download client handles usenet — add one under download clients", TargetCause{Code: CauseNoClient, Protocol: "usenet"}},
		{`no download client "Client One" — add it under download clients`, TargetCause{Code: CauseNoClient, Client: "Client One"}},
		{"Source A has used its 25 release downloads for today: daily release download limit reached", TargetCause{Code: CauseSourceLimitReached, Source: "Source A", Limit: n(25)}},
		{"its search source was removed or changed — the release cannot be fetched; search again", TargetCause{Code: CauseSourceRemoved}},
		// the release file: acquire's own words around the source's text
		{"fetching the release: Get \"https://source.example/x\": timeout", TargetCause{Code: CauseFetchFailed, Text: "Get \"https://source.example/x\": timeout"}},
		{"fetching the release: ", TargetCause{Code: CauseFetchFailed}},
		{"fetching the release: the source is backing off until 14:30 UTC", TargetCause{Code: CauseSourceBackingOff, Until: "14:30 UTC"}},
		{"fetching the release: cannot run here: needs a browser", TargetCause{Code: CauseSourceCannotRun, Text: "needs a browser"}},
		{"reading the release: unexpected EOF", TargetCause{Code: CauseReleaseUnreadable, Text: "unexpected EOF"}},
		{"the release link did not return an NZB", TargetCause{Code: CauseNotReleaseFile, Protocol: "usenet"}},
		{"the release link did not return a .torrent file", TargetCause{Code: CauseNotReleaseFile, Protocol: "torrent"}},
		// the gateway: a status and its body sorted as the add's error sorts them, and the gateway client's own errors
		{"gateway add 502: the client rejected the source", TargetCause{Code: CauseClientRefusedRelease, HTTPStatus: n(502), Text: "the client rejected the source"}},
		{"gateway add 502: Rejected", TargetCause{Code: CauseClientRefusedRelease, HTTPStatus: n(502), Text: "Rejected"}},
		{"gateway add 502: bad gateway", TargetCause{Code: CauseGatewayFailing, HTTPStatus: n(502), Text: "bad gateway"}},
		{"gateway add 503: the client is down", TargetCause{Code: CauseGatewayFailing, HTTPStatus: n(503), Text: "the client is down"}},
		{"gateway add 503: the client rejected the source", TargetCause{Code: CauseGatewayFailing, HTTPStatus: n(503), Text: "the client rejected the source"}},
		{"gateway add 408: ", TargetCause{Code: CauseGatewayFailing, HTTPStatus: n(408)}},
		{"gateway add 429: slow down", TargetCause{Code: CauseGatewayFailing, HTTPStatus: n(429), Text: "slow down"}},
		{"gateway add 400: malformed add", TargetCause{Code: CauseGatewayRefused, HTTPStatus: n(400), Text: "malformed add"}},
		{"gateway add 409: the client is being removed", TargetCause{Code: CauseGatewayRefused, HTTPStatus: n(409), Text: "the client is being removed"}},
		{"gateway add 400: the client rejected the source", TargetCause{Code: CauseGatewayRefused, HTTPStatus: n(400), Text: "the client rejected the source"}},
		{"the download gateway does not know this client: no client client-a", TargetCause{Code: CauseGatewayRefused, Text: "no client client-a"}},
		{"the download gateway does not know this client", TargetCause{Code: CauseGatewayRefused}},
		{"the download gateway cannot be reached: dial tcp: connection refused", TargetCause{Code: CauseGatewayUnreachable, Text: "dial tcp: connection refused"}},
		{"the download gateway is busy with other large adds (retry after 30s)", TargetCause{Code: CauseGatewayBusy}},
		{"the download gateway is busy with other large adds (retry after s)", TargetCause{Code: CauseGatewayBusy}},
		{"download gateway not configured", TargetCause{Code: CauseGatewayNotConfigured}},
		// a context that is done, cancelled or out of time alike
		{"context canceled", TargetCause{Code: CauseTimedOut}},
		{"context deadline exceeded", TargetCause{Code: CauseTimedOut}},
		// no rule knows it: the reason is the text
		{"a text no rule knows", TargetCause{Code: CauseGrabFailed, Text: "a text no rule knows"}},
		{"", TargetCause{Code: CauseGrabFailed}},
	} {
		later, blocked, plain := around(c.inner)
		for _, s := range []struct{ text, outcome string }{
			{later, OutcomeSearchedLater}, {blocked, OutcomeReleaseBlocked}, {plain, ""},
		} {
			want := c.want
			want.Outcome = s.outcome
			if got := ClassifyTarget(s.text); !reflect.DeepEqual(got, &want) {
				t.Errorf("%q reads as %s, want %s", s.text, show(got), show(&want))
			}
		}
	}
}

// A sentence cut by its writer's clip gives the values it still has whole; a
// value the cut removed is left out (the reason is then the text), and the
// outcome only where the beginning of the sentence tells it.
func TestAClippedSentenceOfAGrabNotMade(t *testing.T) {
	long := strings.Repeat("Long.Name.", 40)
	for _, c := range []struct {
		name, text string
		want       TargetCause
	}{
		{"the release whole, the title cut",
			clipped300("not grabbed for now: Example.Show.2020-GRP names no episode or season of " + long + "; searched again later"),
			TargetCause{Code: CauseNamesNoEpisode, Release: "Example.Show.2020-GRP", Outcome: OutcomeSearchedLater}},
		{"the release whole, the title cut, no outcome the beginning tells",
			clipped300("not grabbed: Example.Show.2020-GRP names no episode or season of " + long + "; that release is blocked for it"),
			TargetCause{Code: CauseNamesNoEpisode, Release: "Example.Show.2020-GRP"}},
		{"the release cut: the value is left out",
			clipped300("not grabbed: " + long + long + " does not hold S01E02"),
			TargetCause{Code: CauseGrabFailed, Text: strings.TrimSuffix(clipped300("not grabbed: "+long+long+" does not hold S01E02"), "…")[len("not grabbed: "):]}},
		{"the text cut: what is left of it",
			clipped300("not grabbed: release link refused: " + long + long + long),
			TargetCause{Code: CauseLinkRefused, Text: strings.TrimSuffix(clipped300("not grabbed: release link refused: "+long+long+long), "…")[len("not grabbed: release link refused: "):]}},
		{"cut in the tail of the sentence",
			"not grabbed: Example.Show.S02E05-GRP does not hold S01E02; that release is bl…",
			TargetCause{Code: CauseWrongEpisode, Release: "Example.Show.S02E05-GRP"}},
		{"cut in the tail of the first sentence",
			"not grabbed for now: the source answered HTTP 503 for the release file; searched ag…",
			TargetCause{Code: CauseSourceRefusedFile, HTTPStatus: n(503), Outcome: OutcomeSearchedLater}},
		{"a value cut inside a fixed part",
			"not grabbed: the source answered HTTP 50…",
			TargetCause{Code: CauseGrabFailed, Text: "the source answered HTTP 50"}},
		// the release file and the gateway
		{"the source's text cut: what is left of it, the beginning tells the outcome",
			clipped300("not grabbed for now: fetching the release: " + long + long + long + "; searched again later"),
			TargetCause{Code: CauseFetchFailed, Outcome: OutcomeSearchedLater,
				Text: strings.TrimSuffix(clipped300("not grabbed for now: fetching the release: "+long+long+long+"; searched again later"), "…")[len("not grabbed for now: fetching the release: "):]}},
		{"the text of the reading cut",
			clipped300("not grabbed: reading the release: " + long + long + long),
			TargetCause{Code: CauseReleaseUnreadable, Text: strings.TrimSuffix(clipped300("not grabbed: reading the release: "+long+long+long), "…")[len("not grabbed: reading the release: "):]}},
		{"the time cut: the rule needs it whole, the reason's words stay as the source's text",
			"not grabbed for now: fetching the release: the source is backing off until 14:…",
			TargetCause{Code: CauseFetchFailed, Text: "the source is backing off until 14:", Outcome: OutcomeSearchedLater}},
		{"cut in the tail of the first sentence after the time",
			"not grabbed for now: fetching the release: the source is backing off until 14:30 UTC; searched aga…",
			TargetCause{Code: CauseSourceBackingOff, Until: "14:30 UTC", Outcome: OutcomeSearchedLater}},
		{"the gateway's status cut",
			"not grabbed: gateway add 50…",
			TargetCause{Code: CauseGrabFailed, Text: "gateway add 50"}},
		{"the gateway's body cut: what is left of it",
			clipped300("not grabbed for now: gateway add 503: " + long + long + long + "; searched again later"),
			TargetCause{Code: CauseGatewayFailing, HTTPStatus: n(503), Outcome: OutcomeSearchedLater,
				Text: strings.TrimSuffix(clipped300("not grabbed for now: gateway add 503: "+long+long+long+"; searched again later"), "…")[len("not grabbed for now: gateway add 503: "):]}},
		{"a 502 cut after its word: the client refused the release",
			clipped300("not grabbed: gateway add 502: the client rejected the source " + long + long + long + "; that release is blocked for it"),
			TargetCause{Code: CauseClientRefusedRelease, HTTPStatus: n(502),
				Text: strings.TrimSuffix(clipped300("not grabbed: gateway add 502: the client rejected the source "+long+long+long+"; that release is blocked for it"), "…")[len("not grabbed: gateway add 502: "):]}},
		{"a 502 cut before the word that sorts it: no cause",
			clipped300("not grabbed: gateway add 502: " + long + long + long + " rejected; that release is blocked for it"),
			TargetCause{Code: CauseGrabFailed,
				Text: strings.TrimSuffix(clipped300("not grabbed: gateway add 502: "+long+long+long+" rejected; that release is blocked for it"), "…")[len("not grabbed: "):]}},
		{"a 502 cut, the beginning says it passes",
			clipped300("not grabbed for now: gateway add 502: " + long + long + long + " rejected; searched again later"),
			TargetCause{Code: CauseGatewayFailing, HTTPStatus: n(502), Outcome: OutcomeSearchedLater,
				Text: strings.TrimSuffix(clipped300("not grabbed for now: gateway add 502: "+long+long+long+" rejected; searched again later"), "…")[len("not grabbed for now: gateway add 502: "):]}},
		{"cut in the tail of the blocked sentence",
			"not grabbed: gateway add 502: the client rejected the source; that release is bl…",
			TargetCause{Code: CauseClientRefusedRelease, HTTPStatus: n(502), Text: "the client rejected the source"}},
		{"cut in the tail of the first sentence of the busy gateway",
			"not grabbed for now: the download gateway is busy with other large adds (retry after 30s); searched ag…",
			TargetCause{Code: CauseGatewayBusy, Outcome: OutcomeSearchedLater}},
	} {
		if got := ClassifyTarget(c.text); !reflect.DeepEqual(got, &c.want) {
			t.Errorf("%s: %q reads as %s, want %s", c.name, c.text, show(got), show(&c.want))
		}
	}
}

// Where two rules can match the same reason, the one tried first wins: each pair
// is a reason whose release or title holds the other rule's words.
func TestTheRulesOfAGrabNotMadeGoInOrder(t *testing.T) {
	for _, c := range []struct {
		name, inner string
		want        TargetCause
	}{
		{"names no episode before does not hold",
			"Show.A names no episode or season of Show B does not hold S01E02", TargetCause{Code: CauseNamesNoEpisode, Release: "Show.A"}},
		{"names no episode before holds no tracked episode",
			"Show.A holds no episode acquire tracks of Show B names no episode or season of Show C",
			TargetCause{Code: CauseNamesNoEpisode, Release: "Show.A holds no episode acquire tracks of Show B"}},
		{"names no episode before no target",
			"Show.A names no episode or season of Show B has no target to grab for", TargetCause{Code: CauseNamesNoEpisode, Release: "Show.A"}},
		{"does not hold before holds no tracked episode",
			"Show.A holds no episode acquire tracks of Show B does not hold S01E02",
			TargetCause{Code: CauseWrongEpisode, Release: "Show.A holds no episode acquire tracks of Show B"}},
		{"holds no tracked episode before no target",
			"Show.A holds no episode acquire tracks of Show B has no target to grab for", TargetCause{Code: CauseNoTrackedEpisode, Release: "Show.A"}},
		{"the downloads volume before the library's",
			"refusing grab: the downloads volume: statfs /x: failed", TargetCause{Code: CauseVolumeUnreadable, Volume: VolumeDownloads, Text: "statfs /x: failed"}},
		{"a link refused before a source's answer",
			"release link refused: the source answered HTTP 404 for the release file", TargetCause{Code: CauseLinkRefused, Text: "the source answered HTTP 404 for the release file"}},
		{"the slot count before the volumes",
			"refusing grab: cannot count active downloads: statfs /x: failed", TargetCause{Code: CauseSlotsUnknown, Text: "statfs /x: failed"}},
		// a release's name is data and may begin with the words of the release file's and the gateway's reasons
		{"names no episode before fetching the release",
			"fetching the release: Show.A names no episode or season of Show B", TargetCause{Code: CauseNamesNoEpisode, Release: "fetching the release: Show.A"}},
		{"does not hold before a gateway add",
			"gateway add 502: Show.A does not hold S01E02", TargetCause{Code: CauseWrongEpisode, Release: "gateway add 502: Show.A"}},
		{"holds no tracked episode before reading the release",
			"reading the release: Show.A holds no episode acquire tracks of Show B", TargetCause{Code: CauseNoTrackedEpisode, Release: "reading the release: Show.A"}},
		{"no target before the gateway's own words",
			"the download gateway cannot be reached: x has no target to grab for", TargetCause{Code: CauseNoTarget}},
		// the other system's text inside acquire's words stays the text of the rule that owns the words
		{"a link refused before fetching the release",
			"release link refused: fetching the release: x", TargetCause{Code: CauseLinkRefused, Text: "fetching the release: x"}},
		{"the slot count before fetching the release",
			"refusing grab: cannot count active downloads: fetching the release: x", TargetCause{Code: CauseSlotsUnknown, Text: "fetching the release: x"}},
		{"fetching the release before the source's answer",
			"fetching the release: the source answered HTTP 404 for the release file", TargetCause{Code: CauseFetchFailed, Text: "the source answered HTTP 404 for the release file"}},
		{"fetching the release before a file that is no release file",
			"fetching the release: the release link did not return an NZB", TargetCause{Code: CauseFetchFailed, Text: "the release link did not return an NZB"}},
		{"fetching the release before a done context",
			"fetching the release: context deadline exceeded", TargetCause{Code: CauseFetchFailed, Text: "context deadline exceeded"}},
		{"fetching the release before a gateway add",
			"fetching the release: gateway add 502: x", TargetCause{Code: CauseFetchFailed, Text: "gateway add 502: x"}},
		{"a gateway add before a done context",
			"gateway add 500: context canceled", TargetCause{Code: CauseGatewayFailing, HTTPStatus: n(500), Text: "context canceled"}},
		{"a gateway add before the gateway's own words",
			"gateway add 400: the download gateway cannot be reached", TargetCause{Code: CauseGatewayRefused, HTTPStatus: n(400), Text: "the download gateway cannot be reached"}},
		{"the source's backing off before the source's text",
			"fetching the release: the source is backing off until 09:05 UTC", TargetCause{Code: CauseSourceBackingOff, Until: "09:05 UTC"}},
		{"cannot run before the source's text",
			"fetching the release: cannot run here: fetching the release: x", TargetCause{Code: CauseSourceCannotRun, Text: "fetching the release: x"}},
		// a source's name is set by an admin and may begin with any fixed beginning of the rules above: its limit stays its limit
		{"a source's limit before a gateway add",
			"gateway add 500: x has used its 5 release downloads for today: daily release download limit reached",
			TargetCause{Code: CauseSourceLimitReached, Source: "gateway add 500: x", Limit: n(5)}},
		{"a source's limit before fetching the release",
			"fetching the release: x has used its 5 release downloads for today: daily release download limit reached",
			TargetCause{Code: CauseSourceLimitReached, Source: "fetching the release: x", Limit: n(5)}},
		{"a source's limit before the source cannot run here",
			"fetching the release: cannot run here: x has used its 5 release downloads for today: daily release download limit reached",
			TargetCause{Code: CauseSourceLimitReached, Source: "fetching the release: cannot run here: x", Limit: n(5)}},
		{"a source's limit before the source backing off",
			"fetching the release: the source is backing off until 09:05 UTC has used its 5 release downloads for today: daily release download limit reached",
			TargetCause{Code: CauseSourceLimitReached, Source: "fetching the release: the source is backing off until 09:05 UTC", Limit: n(5)}},
		{"a source's limit before reading the release",
			"reading the release: x has used its 5 release downloads for today: daily release download limit reached",
			TargetCause{Code: CauseSourceLimitReached, Source: "reading the release: x", Limit: n(5)}},
		{"a source's limit before the gateway cannot be reached",
			"the download gateway cannot be reached: x has used its 5 release downloads for today: daily release download limit reached",
			TargetCause{Code: CauseSourceLimitReached, Source: "the download gateway cannot be reached: x", Limit: n(5)}},
		{"a source's limit before the gateway does not know the client",
			"the download gateway does not know this client: x has used its 5 release downloads for today: daily release download limit reached",
			TargetCause{Code: CauseSourceLimitReached, Source: "the download gateway does not know this client: x", Limit: n(5)}},
	} {
		_, _, plain := around(c.inner)
		if got := ClassifyTarget(plain); !reflect.DeepEqual(got, &c.want) {
			t.Errorf("%s: %q reads as %s, want %s", c.name, plain, show(got), show(&c.want))
		}
	}
}

// What the sentences of a grab not made leave unread: other texts that start alike.
func TestWhatIsNoGrabNotMade(t *testing.T) {
	for _, text := range []string{
		"found; not grabbed yet: 1 download(s) already in flight (cap 1)",
		"not grabbed",
		"Not grabbed: x",
		"a not grabbed: x",
		"the library holds it already, as item it-1",
	} {
		if got := ClassifyTarget(text); got != nil && got.Code == CauseGrabFailed {
			t.Errorf("%q reads as %s", text, show(got))
		}
	}
}

// A text of a source, a gateway or a client that only begins like acquire's words
// is none of acquire's states: the reason stays the text, in each of the three sentences.
func TestATextThatOnlyBeginsLikeAcquiresWordsIsNoState(t *testing.T) {
	for _, inner := range []string{
		"gateway add 50: x",
		"gateway add 5002: x",
		"gateway add 502 x",
		"gateway add 502:x",
		"gateway add five: x",
		"Gateway add 502: x",
		"a gateway add 502: x",
		"the download gateway cannot be reached at all",
		"the download gateway cannot be reachedx",
		"the download gateway is busy with other large adds now",
		"the download gateway is busy with other large adds (retry after 30s) and more",
		"the download gateway does not know this client x",
		"the download gateway does not know this clients",
		"download gateway not configured yet",
		"the release link did not return an NZB file",
		"the release link did not return a torrent",
		"the release link did not return a .torrent file or more",
		"context canceled by the peer",
		"context deadline exceeded: x",
		"Context canceled",
		"fetching the release",
		"fetching the release:x",
		"Fetching the release: x",
		"reading the release",
		"reading the release:x",
		"the release was not fetched: x",
	} {
		later, blocked, plain := around(inner)
		for _, s := range []struct{ text, outcome string }{
			{later, OutcomeSearchedLater}, {blocked, OutcomeReleaseBlocked}, {plain, ""},
		} {
			want := TargetCause{Code: CauseGrabFailed, Text: inner, Outcome: s.outcome}
			if got := ClassifyTarget(s.text); !reflect.DeepEqual(got, &want) {
				t.Errorf("%q reads as %s, want %s", s.text, show(got), show(&want))
			}
		}
	}
}

// The other system's text, and acquire's own that may hold an address or a path,
// is an admin's alone: without it the cause is the same.
func TestACauseOfAGrabNotMadeWithoutItsText(t *testing.T) {
	with := 0
	for _, inner := range []string{
		"release link refused: the address is in a private range",
		"refusing grab: cannot count active downloads: x",
		"refusing grab: the downloads volume: x",
		"refusing grab: statfs /media: x",
		"gateway add 502: x",
		"gateway add 503: x",
		"gateway add 400: x",
		"fetching the release: x",
		"fetching the release: cannot run here: x",
		"reading the release: x",
		"the download gateway cannot be reached: x",
		"the download gateway does not know this client: x",
		"the source answered HTTP 404 for the release file",
		"no download client is enabled — add one under download clients",
	} {
		_, _, plain := around(inner)
		_, blocked, _ := around(inner)
		for _, s := range []string{plain, blocked} {
			c := ClassifyTarget(s)
			got := c.WithoutText()
			if got.Text != "" {
				t.Errorf("%q keeps its text %q", s, got.Text)
			}
			want := *c
			want.Text = ""
			if !reflect.DeepEqual(*got, want) {
				t.Errorf("%q without its text: %s, want %s", s, show(got), show(&want))
			}
			if c.Text != "" {
				with++
			} else if got != c {
				t.Errorf("%q has no text and is copied", s)
			}
		}
	}
	if with < 10 {
		t.Errorf("only %d causes with a text were read", with)
	}
}

// The code and the data stored beside a sentence of a grab not made: what the
// classifier reads, the outcome and the values; none for a sentence it leaves.
func TestTheColumnsOfAGrabNotMade(t *testing.T) {
	for _, c := range []struct{ text, code, data string }{
		{"not grabbed: the source answered HTTP 404 for the release file; that release is blocked for it", "sourceRefusedFile", `{"outcome":"releaseBlocked","httpStatus":404}`},
		{"not grabbed for now: the source answered HTTP 503 for the release file; searched again later", "sourceRefusedFile", `{"outcome":"searchedLater","httpStatus":503}`},
		{"not grabbed: refusing grab: 0 download(s) already in flight (cap 2)", "waitingForSlot", `{"downloads":0,"downloadLimit":2}`},
		{"not grabbed: Source A has used its 25 release downloads for today: daily release download limit reached", "sourceLimitReached", `{"source":"Source A","limit":25}`},
		{"not grabbed: refusing grab: 40.0 GB free is below the 100.0 GB floor", "belowReserve", `{"free":"40.0 GB","reserve":"100.0 GB"}`},
		{"not grabbed: waiting for room: the downloads volume keeps a 20.0 GB reserve and has 12.5 GB free", "belowReserve", `{"volume":"downloads","free":"12.5 GB","reserve":"20.0 GB"}`},
		{"not grabbed: no download client handles torrent — add one under download clients", "noClient", `{"protocol":"torrent"}`},
		{"not grabbed: context canceled", "timedOut", `{}`},
		{"not grabbed for now: fetching the release: the source is backing off until 14:30 UTC; searched again later", "sourceBackingOff", `{"outcome":"searchedLater","until":"14:30 UTC"}`},
		{"not grabbed: the release link did not return a .torrent file; that release is blocked for it", "notReleaseFile", `{"outcome":"releaseBlocked","protocol":"torrent"}`},
		{"not grabbed: gateway add 502: the client rejected the source; that release is blocked for it", "clientRefusedRelease", `{"outcome":"releaseBlocked","httpStatus":502,"text":"the client rejected the source"}`},
		{"not grabbed: a text no rule knows", "grabFailed", `{"text":"a text no rule knows"}`},
	} {
		if code, data := targetCauseColumns(c.text); code != c.code || data != c.data {
			t.Errorf("%q: %q %s, want %q %s", c.text, code, data, c.code, c.data)
		}
		if got := targetCauseOf(c.text); got == nil || string(got.Code) != c.code {
			t.Errorf("%q reads as %s", c.text, show(got))
		}
	}
}
