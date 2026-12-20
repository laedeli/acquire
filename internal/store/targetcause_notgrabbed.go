package store

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Why a grab was not made. targetGrabFailed (internal/app/targetgrab.go) writes
// one of three sentences around the reason:
//
//	not grabbed for now: <reason>; searched again later   (the source or gateway could not be had)
//	not grabbed: <reason>; that release is blocked for it (the release cannot be had)
//	not grabbed: <reason>                                 (anything else)
//
// The cause is the reason's own code with its values; what the sentence around it
// adds is at most Outcome. A reason that says the same state as a code of the
// other sentences takes that code. A reason no rule below knows is CauseGrabFailed
// with the reason as its text.
//
// Each sentence is cut to 300 bytes by its writer, with a "…" at the end. A cut
// sentence has lost its tail: the outcome the tail would have told is left out
// where the beginning does not tell it, and a rule that needs a value the cut
// removed does not match, so the reason reads as CauseGrabFailed.

const (
	notGrabbedNow        = "not grabbed for now: "
	notGrabbed           = "not grabbed: "
	searchedLaterSuffix  = "; searched again later"
	releaseBlockedSuffix = "; that release is blocked for it"
	cutMark              = "…"
)

// a size as storage.Human writes it: "512 MB", "4.5 GB", "1.2 TB"
const grabSizeText = `\d+(?:\.\d+)? [A-Z]B`

// what admitGrab adds to a storage guard's refusal for a release that replaces a file
const replacementTail = `(?:; a replacement counts twice its ` + grabSizeText + `: its copy and the new package, while the old original is kept until the new version is verified)?`

var (
	linkRefusedText     = regexp.MustCompile(`(?s)^release link refused: (.*)$`)
	sourceRefusedText   = regexp.MustCompile(`^the source answered HTTP (\d+) for the release file$`)
	fileTooLargeText    = regexp.MustCompile(`^the (?:an NZB|a \.torrent file|\.torrent file) is larger than (\d+ MiB)$`)
	noTargetText        = regexp.MustCompile(`^.+ has no target to grab for$`)
	namesNoEpisodeText  = regexp.MustCompile(`^(.+?) names no episode or season of .*$`)
	wrongEpisodeText    = regexp.MustCompile(`^(.+) does not hold S\d+E\d+$`)
	noTrackedText       = regexp.MustCompile(`^(.+?) holds no episode acquire tracks of .*$`)
	innerSlotsFullText  = regexp.MustCompile(`^(?:refusing grab: )?(\d+) download\(s\) (?:already in flight|in flight or on their way) \(cap (\d+)\)$`)
	innerSlotsUnknown   = regexp.MustCompile(`(?s)^(?:refusing grab: )?cannot count active downloads: (.*)$`)
	downloadsUnreadable = regexp.MustCompile(`(?s)^refusing grab: the downloads volume: (.*)$`)
	libraryUnreadable   = regexp.MustCompile(`(?s)^refusing grab: ((?:storage guard: no path configured|statfs .*?))` + replacementTail + `$`)
	reserveDownloads    = regexp.MustCompile(`^waiting for room: the downloads volume keeps a (` + grabSizeText + `) reserve and has (` + grabSizeText + `) free$`)
	roomNZB             = regexp.MustCompile(`^waiting for room: this NZB needs (` + grabSizeText + `) on the downloads volume \(twice its ` + grabSizeText +
		`, for the archive and its unpacking, and the ` + grabSizeText + ` reserve\) and (` + grabSizeText + `) is free$`)
	roomRelease = regexp.MustCompile(`^waiting for room: this release needs (` + grabSizeText + `) on the downloads volume \(its ` + grabSizeText +
		` and the ` + grabSizeText + ` reserve\) and (` + grabSizeText + `) is free$`)
	reserveLibrary = regexp.MustCompile(`^refusing grab: (` + grabSizeText + `) free is below the (` + grabSizeText + `) floor` + replacementTail + `$`)
	roomLibrary    = regexp.MustCompile(`^refusing grab: needs (` + grabSizeText + `) \(` + grabSizeText + ` \+ ` + grabSizeText + ` headroom\) but only (` + grabSizeText + `) free` + replacementTail + `$`)
	noClientNamed  = regexp.MustCompile(`^no download client ("(?:[^"\\]|\\.)*") — add it under download clients$`)
	noClientFor    = regexp.MustCompile(`^no download client handles (.+) — add one under download clients$`)
	sourceLimit    = regexp.MustCompile(`^(.+) has used its (\d+) release downloads for today: daily release download limit reached$`)

	// the release file: what a source says when its file is fetched, with the other system's words after the colon
	fetchBackingOffText   = regexp.MustCompile(`^fetching the release: the source is backing off until (\d{2}:\d{2} UTC)$`)
	fetchCannotRunText    = regexp.MustCompile(`(?s)^fetching the release: cannot run here: (.*)$`)
	fetchFailedText       = regexp.MustCompile(`(?s)^fetching the release: (.*)$`)
	releaseUnreadableText = regexp.MustCompile(`(?s)^reading the release: (.*)$`)
	notReleaseFileText    = regexp.MustCompile(`^the release link did not return (an NZB|a \.torrent file)$`)
	// the gateway: a status and its body, or one of the gateway client's own errors with the other system's text after the colon
	gatewayAddText           = regexp.MustCompile(`(?s)^gateway add (\d{3}): (.*)$`)
	gatewayUnreachableText   = regexp.MustCompile(`(?s)^the download gateway cannot be reached(?:: (.*))?$`)
	gatewayBusyText          = regexp.MustCompile(`^the download gateway is busy with other large adds(?: \(retry after .*\))?$`)
	gatewayUnknownClientText = regexp.MustCompile(`(?s)^the download gateway does not know this client(?:: (.*))?$`)
)

// fetchReason is the cause of a release file that could not be fetched: the two states
// acquire says in its own words come first, any other text after "fetching the release: "
// is the source's own.
func fetchReason(s string) *TargetCause {
	if m := fetchBackingOffText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseSourceBackingOff, Until: m[1]}
	}
	if m := fetchCannotRunText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseSourceCannotRun, Text: m[1]}
	}
	if m := fetchFailedText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseFetchFailed, Text: m[1]}
	}
	return nil
}

// gatewayAddCause sorts an add the gateway answered as the writer does (gateway.AddError): the
// client refused the release itself (a 502 whose body says "rejected"), the same add may be
// taken later (5xx, 429, 408), or the gateway took nothing for a reason of its configuration.
// A 502 whose body the cut may have shortened before "rejected" is told by the sentence's own
// beginning where it can, else it is no cause (nil).
func gatewayAddCause(status *int, body string, cut bool, outcome string) *TargetCause {
	c := &TargetCause{HTTPStatus: status, Text: body}
	switch {
	case *status == 502 && strings.Contains(strings.ToLower(body), "rejected"):
		c.Code = CauseClientRefusedRelease
	case *status == 502 && cut && outcome != OutcomeSearchedLater:
		return nil
	case *status >= 500 || *status == 429 || *status == 408:
		c.Code = CauseGatewayFailing
	default:
		c.Code = CauseGatewayRefused
	}
	return c
}

// notGrabbedOf reads the three sentences of a grab not made: false for a text that
// is none of them.
func notGrabbedOf(text string) (*TargetCause, bool) {
	var inner, outcome string
	var suffix string
	switch {
	case strings.HasPrefix(text, notGrabbedNow):
		inner, outcome, suffix = strings.TrimPrefix(text, notGrabbedNow), OutcomeSearchedLater, searchedLaterSuffix
	case strings.HasPrefix(text, notGrabbed):
		inner, suffix = strings.TrimPrefix(text, notGrabbed), releaseBlockedSuffix
	default:
		return nil, false
	}
	cut := false
	if rest, ok := strings.CutSuffix(inner, cutMark); ok {
		// cut by the writer's clip: the tail is gone, and part of it may be left
		inner, cut = withoutPartOf(suffix, rest), true
	} else if rest, ok := strings.CutSuffix(inner, suffix); ok {
		inner = rest
		if outcome == "" {
			outcome = OutcomeReleaseBlocked
		}
	}
	c := notGrabbedReason(inner, cut, outcome)
	c.Outcome = outcome
	return c, true
}

// withoutPartOf is s without a part of suffix its end was cut in: at least the
// ";" that starts it and less than the whole.
func withoutPartOf(suffix, s string) string {
	for k := len(suffix) - 1; k >= 1; k-- {
		if rest, ok := strings.CutSuffix(s, suffix[:k]); ok {
			return rest
		}
	}
	return s
}

// notGrabbedReason is the cause of the reason inside the sentence (cut: the writer's clip
// cut the sentence; outcome: what its beginning told). The order of the rules is the order
// they are tried in: a rule whose text another rule's values may hold comes after it.
func notGrabbedReason(s string, cut bool, outcome string) *TargetCause {
	switch s {
	case "context canceled", "context deadline exceeded":
		// a context that is done, cancelled or out of time alike: the search's word for it
		return &TargetCause{Code: CauseTimedOut}
	case "download gateway not configured":
		return &TargetCause{Code: CauseGatewayNotConfigured}
	case "release link is not a valid URL":
		return &TargetCause{Code: CauseLinkInvalid}
	case "its request awaits an admin's approval: approve it in the requests view first":
		return &TargetCause{Code: CauseAwaitsApproval}
	case "acquire no longer watches it: nothing of it is grabbed on its own":
		return &TargetCause{Code: CauseNotMonitored}
	case "the releases found are over the limits of the rule that approved its request: it waits for an admin":
		return &TargetCause{Code: CauseOverRuleLimit}
	case "its search source was removed or changed — the release cannot be fetched; search again":
		return &TargetCause{Code: CauseSourceRemoved}
	case "no download client is enabled — add one under download clients":
		return &TargetCause{Code: CauseNoClient}
	}
	if m := linkRefusedText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseLinkRefused, Text: m[1]}
	}
	if m := sourceRefusedText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseSourceRefusedFile, HTTPStatus: countOf(m[1])}
	}
	if m := fileTooLargeText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseFileTooLarge, SizeLimit: m[1]}
	}
	// the same states part 2 has a code for
	if m := innerSlotsFullText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseWaitingForSlot, Downloads: countOf(m[1]), DownloadLimit: countOf(m[2])}
	}
	if m := innerSlotsUnknown.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseSlotsUnknown, Text: m[1]}
	}
	// the release's coverage: a release name or a title may hold another rule's words,
	// so the rules go from the one a release alone decides to the one a title may
	if m := namesNoEpisodeText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseNamesNoEpisode, Release: m[1]}
	}
	if m := wrongEpisodeText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseWrongEpisode, Release: m[1]}
	}
	if m := noTrackedText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseNoTrackedEpisode, Release: m[1]}
	}
	if noTargetText.MatchString(s) {
		return &TargetCause{Code: CauseNoTarget}
	}
	// a source's limit begins with the source's name, which an admin sets and may hold
	// anything: it goes before every rule below, whose fixed beginnings a name may copy
	if m := sourceLimit.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseSourceLimitReached, Source: m[1], Limit: countOf(m[2])}
	}
	// the release file and the gateway: acquire's fixed words, then another system's text
	if c := fetchReason(s); c != nil {
		return c
	}
	if m := notReleaseFileText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseNotReleaseFile, Protocol: map[string]string{"an NZB": "usenet", "a .torrent file": "torrent"}[m[1]]}
	}
	if m := releaseUnreadableText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseReleaseUnreadable, Text: m[1]}
	}
	if m := gatewayAddText.FindStringSubmatch(s); m != nil {
		if c := gatewayAddCause(countOf(m[1]), m[2], cut, outcome); c != nil {
			return c
		}
		return &TargetCause{Code: CauseGrabFailed, Text: s}
	}
	if m := gatewayUnreachableText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseGatewayUnreachable, Text: m[1]}
	}
	if gatewayBusyText.MatchString(s) {
		return &TargetCause{Code: CauseGatewayBusy}
	}
	if m := gatewayUnknownClientText.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseGatewayRefused, Text: m[1]}
	}
	// the volumes
	if m := downloadsUnreadable.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseVolumeUnreadable, Volume: VolumeDownloads, Text: m[1]}
	}
	if m := libraryUnreadable.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseVolumeUnreadable, Text: m[1]}
	}
	if m := reserveDownloads.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseBelowReserve, Volume: VolumeDownloads, Free: m[2], Reserve: m[1]}
	}
	for _, re := range []*regexp.Regexp{roomNZB, roomRelease} {
		if m := re.FindStringSubmatch(s); m != nil {
			return &TargetCause{Code: CauseNoRoom, Volume: VolumeDownloads, Needed: m[1], Free: m[2]}
		}
	}
	if m := reserveLibrary.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseBelowReserve, Free: m[1], Reserve: m[2]}
	}
	if m := roomLibrary.FindStringSubmatch(s); m != nil {
		return &TargetCause{Code: CauseNoRoom, Needed: m[1], Free: m[2]}
	}
	// the clients and the sources
	if m := noClientNamed.FindStringSubmatch(s); m != nil {
		name, err := strconv.Unquote(m[1])
		if err != nil {
			name = strings.Trim(m[1], `"`)
		}
		return &TargetCause{Code: CauseNoClient, Client: name}
	}
	if m := noClientFor.FindStringSubmatch(s); m != nil && slices.Contains(ClientProtocols, m[1]) {
		return &TargetCause{Code: CauseNoClient, Protocol: m[1]}
	}
	return &TargetCause{Code: CauseGrabFailed, Text: s}
}
