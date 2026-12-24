package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
)

// Why a target is in its state, as a code of a fixed list with the values the
// code shows beside it: the stored sentence (acquisition_targets.detail) is
// what the server writes at each step of a grab, and the code
// (detail_code, detail_data) is the same step for a reader that wants a word
// and its values (the console draws the term, never the sentence).
//
// Whoever writes the sentence writes the code, in the same statement
// (targetCauseStored for a sentence given; the fixed ones by their constants):
// a code never outlives its text. The sentence is the truth where it and the
// code disagree: an older version of the service, running beside this one,
// writes the text and leaves the code as it was. So the stored code and data
// are used for an answer when they fit the sentence now stored, under the
// rules now in force: the same statement stores the proof (detail_proof,
// targetProof: a fingerprint of the rules' version, the stored code and the
// sentence), and a row whose proof is not the fingerprint of its stored code
// and its sentence now has its sentence read (targetCauseRead). A statement
// that sets the sentence stores the proof of the code it leaves, or none
// where the sentence is to be read. A sentence
// no rule of the classifier knows has no code. The sentences of what is not
// said as a code here — a replacement, the air times' holds, the library's own
// words — read as no code too. The sentences of a grab not made are read by
// notGrabbedOf.

// QueuedForGrabText is the sentence of a target whose search and grab is asked
// for and waits for the worker (CauseQueued).
const QueuedForGrabText = "queued for a search and grab"

// TargetCode is why a target is as it is.
type TargetCode string

const (
	// CauseQueued: a search and grab is asked for and waits for the worker.
	CauseQueued TargetCode = "queued"
	// CauseWaitingForSlot: as many downloads as the policy allows are under way.
	CauseWaitingForSlot TargetCode = "waitingForSlot"
	// CauseSlotsUnknown: the downloads under way could not be counted.
	CauseSlotsUnknown TargetCode = "slotsUnknown"
	// CauseGrabbed: a release is handed to a download client.
	CauseGrabbed TargetCode = "grabbed"
	// CauseAnswerLost: the gateway took the add and its answer was lost.
	CauseAnswerLost TargetCode = "answerLost"
	// CauseSearchFailed: the search could not be done.
	CauseSearchFailed TargetCode = "searchFailed"
	// CauseNothingUsable: the search is done and no release found is usable (the same sentence
	// is written when none was found and when those found were refused).
	CauseNothingUsable TargetCode = "nothingUsable"
	// CauseReleasesTooEarly: at least one release found was published before the target aired,
	// and none is usable.
	CauseReleasesTooEarly TargetCode = "releasesTooEarly"
	// CauseStartedAgain: an admin started the download's import again.
	CauseStartedAgain TargetCode = "startedAgain"
	// CauseImportWaits: the download finished while its client job held another download's import.
	CauseImportWaits TargetCode = "importWaits"
	// CauseHandingOver: the download's files are handed over to the library.
	CauseHandingOver TargetCode = "handingOver"
	// CauseCopying: the download's files are copied into the library.
	CauseCopying TargetCode = "copying"
	// CauseRecordsUnreadable: acquire's own records, or the download client's, could not be read.
	CauseRecordsUnreadable TargetCode = "recordsUnreadable"
	// CauseFolderMissing: the folder of the download is not there.
	CauseFolderMissing TargetCode = "folderMissing"
	// CauseCopyFailed: the copy into the library failed, and is tried again.
	CauseCopyFailed TargetCode = "copyFailed"
	// CauseHandOverFailed: the hand-over to the catalog failed, and is tried again.
	CauseHandOverFailed TargetCode = "handOverFailed"
	// CauseCopyStopped: the copy failed as often as acquire tries.
	CauseCopyStopped TargetCode = "copyStopped"
	// CauseHandOverStopped: the hand-over failed as often as acquire tries.
	CauseHandOverStopped TargetCode = "handOverStopped"
	// CauseCatalogNotReady: the catalog does not take episodes by identity yet.
	CauseCatalogNotReady TargetCode = "catalogNotReady"
	// CauseFileRefused: the catalog refused a file.
	CauseFileRefused TargetCode = "fileRefused"
	// CauseFileNameTaken: another file lies in the arrivals where its copy goes.
	CauseFileNameTaken TargetCode = "fileNameTaken"
	// CauseTooManyEpisodes: a file covers more episodes in a row than the catalog takes.
	CauseTooManyEpisodes TargetCode = "tooManyEpisodes"
	// CauseNoMatchingFile: the download holds no file for the target.
	CauseNoMatchingFile TargetCode = "noMatchingFile"
	// CauseNoVideoFile: the download holds no video file.
	CauseNoVideoFile TargetCode = "noVideoFile"
	// CauseDownloadCancelled: the download was removed from its client.
	CauseDownloadCancelled TargetCode = "downloadCancelled"
	// CauseDownloadLost: nothing was heard of the download, and the gateway does not know it.
	CauseDownloadLost TargetCode = "downloadLost"
	// CauseDownloadFailed: the download failed.
	CauseDownloadFailed TargetCode = "downloadFailed"
	// CausePackaging: the catalog took the file in; its pipeline runs.
	CausePackaging TargetCode = "packaging"
	// CauseInLibrary: the catalog holds it already.
	CauseInLibrary TargetCode = "inLibrary"
	// CauseNotInPack: the pack held no file for the target.
	CauseNotInPack TargetCode = "notInPack"
	// CauseFileNotTakenIn: the catalog did not take a file in for the target.
	CauseFileNotTakenIn TargetCode = "fileNotTakenIn"

	// Why a grab was not made (the inner text of "not grabbed: …", see notGrabbedOf).

	// CauseLinkRefused: the release's link was refused by acquire's own rule for addresses.
	CauseLinkRefused TargetCode = "linkRefused"
	// CauseLinkInvalid: the release's link is not an address.
	CauseLinkInvalid TargetCode = "linkInvalid"
	// CauseSourceRefusedFile: the source answered the release file with an HTTP status.
	CauseSourceRefusedFile TargetCode = "sourceRefusedFile"
	// CauseFileTooLarge: the release file is larger than the limit.
	CauseFileTooLarge TargetCode = "fileTooLarge"
	// CauseAwaitsApproval: the target's request awaits an admin's approval.
	CauseAwaitsApproval TargetCode = "awaitsApproval"
	// CauseNotMonitored: the title is not monitored (acquire no longer watches it).
	CauseNotMonitored TargetCode = "notMonitored"
	// CauseOverRuleLimit: the releases found are over the limits of the rule that approved the request.
	CauseOverRuleLimit TargetCode = "overRuleLimit"
	// CauseNoTarget: the title has no target to grab for.
	CauseNoTarget TargetCode = "noTarget"
	// CauseNamesNoEpisode: the release names no episode or season of the title.
	CauseNamesNoEpisode TargetCode = "namesNoEpisode"
	// CauseWrongEpisode: the release does not hold the target's episode.
	CauseWrongEpisode TargetCode = "wrongEpisode"
	// CauseNoTrackedEpisode: the release holds no episode acquire tracks.
	CauseNoTrackedEpisode TargetCode = "noTrackedEpisode"
	// CauseVolumeUnreadable: a volume's free room could not be read.
	CauseVolumeUnreadable TargetCode = "volumeUnreadable"
	// CauseNoRoom: a volume has less room than the grab needs.
	CauseNoRoom TargetCode = "noRoom"
	// CauseBelowReserve: a volume's free room is below what it keeps free.
	CauseBelowReserve TargetCode = "belowReserve"
	// CauseNoClient: no enabled download client can take the release.
	CauseNoClient TargetCode = "noClient"
	// CauseSourceLimitReached: the source has used its release downloads of the day.
	CauseSourceLimitReached TargetCode = "sourceLimitReached"
	// CauseSourceRemoved: the release's search source was removed or changed.
	CauseSourceRemoved TargetCode = "sourceRemoved"
	// CauseTimedOut: the grab's context was done, cancelled or out of time (the search's word for it).
	CauseTimedOut TargetCode = "timedOut"
	// CauseFetchFailed: the release file could not be fetched from its source.
	CauseFetchFailed TargetCode = "fetchFailed"
	// CauseSourceBackingOff: the release's source backs off, so its file is not fetched.
	CauseSourceBackingOff TargetCode = "sourceBackingOff"
	// CauseSourceCannotRun: the release's source cannot run here, so its file is not fetched.
	CauseSourceCannotRun TargetCode = "sourceCannotRun"
	// CauseReleaseUnreadable: the release file was fetched and could not be read to its end.
	CauseReleaseUnreadable TargetCode = "releaseUnreadable"
	// CauseNotReleaseFile: the release's link returned no NZB or .torrent file.
	CauseNotReleaseFile TargetCode = "notReleaseFile"
	// CauseClientRefusedRelease: the download client refused the release itself.
	CauseClientRefusedRelease TargetCode = "clientRefusedRelease"
	// CauseGatewayFailing: the gateway, or the client behind it, answered the add with an error that passes.
	CauseGatewayFailing TargetCode = "gatewayFailing"
	// CauseGatewayRefused: the gateway answered the add and took nothing, for a reason of its configuration.
	CauseGatewayRefused TargetCode = "gatewayRefused"
	// CauseGatewayBusy: the gateway is busy with other large adds.
	CauseGatewayBusy TargetCode = "gatewayBusy"
	// CauseGatewayUnreachable: the add never reached the gateway.
	CauseGatewayUnreachable TargetCode = "gatewayUnreachable"
	// CauseGatewayNotConfigured: acquire has no gateway to add to.
	CauseGatewayNotConfigured TargetCode = "gatewayNotConfigured"
	// CauseGrabFailed: a grab that was not made for a reason no rule above knows.
	CauseGrabFailed TargetCode = "grabFailed"
)

// targetCodes is the list of every code of a target: a code stored beside a
// sentence is used only while it is one of these (targetCauseRead, SetTargetCause).
// A test reads the constants above and fails where this list misses one or holds
// what is none.
var targetCodes = []TargetCode{
	CauseQueued, CauseWaitingForSlot, CauseSlotsUnknown, CauseGrabbed, CauseAnswerLost,
	CauseSearchFailed, CauseNothingUsable, CauseReleasesTooEarly, CauseStartedAgain,
	CauseImportWaits, CauseHandingOver, CauseCopying, CauseRecordsUnreadable, CauseFolderMissing,
	CauseCopyFailed, CauseHandOverFailed, CauseCopyStopped, CauseHandOverStopped,
	CauseCatalogNotReady, CauseFileRefused, CauseFileNameTaken, CauseTooManyEpisodes, CauseNoMatchingFile,
	CauseNoVideoFile, CauseDownloadCancelled, CauseDownloadLost, CauseDownloadFailed,
	CausePackaging, CauseInLibrary, CauseNotInPack, CauseFileNotTakenIn,
	CauseLinkRefused, CauseLinkInvalid, CauseSourceRefusedFile, CauseFileTooLarge,
	CauseAwaitsApproval, CauseNotMonitored, CauseOverRuleLimit, CauseNoTarget,
	CauseNamesNoEpisode, CauseWrongEpisode, CauseNoTrackedEpisode, CauseVolumeUnreadable,
	CauseNoRoom, CauseBelowReserve, CauseNoClient, CauseSourceLimitReached, CauseSourceRemoved,
	CauseTimedOut, CauseFetchFailed, CauseSourceBackingOff, CauseSourceCannotRun,
	CauseReleaseUnreadable, CauseNotReleaseFile, CauseClientRefusedRelease, CauseGatewayFailing,
	CauseGatewayRefused, CauseGatewayBusy, CauseGatewayUnreachable, CauseGatewayNotConfigured,
	CauseGrabFailed,
}

// knownTargetCode is whether a code is one of the list.
func knownTargetCode(code TargetCode) bool { return slices.Contains(targetCodes, code) }

// What the sentence around the reason of a grab not made says (TargetCause.Outcome).
const (
	// OutcomeSearchedLater: "not grabbed for now: …; searched again later".
	OutcomeSearchedLater = "searchedLater"
	// OutcomeReleaseBlocked: "not grabbed: …; that release is blocked for it".
	OutcomeReleaseBlocked = "releaseBlocked"
)

// What acquire saw of the file the library plays, of a file the catalog refused
// as held already (TargetCause.LibraryFile).
const (
	// LibraryFileNotChecked: it could not be told from the download's.
	LibraryFileNotChecked = "notChecked"
	// LibraryFileSame: it is the file handed over, or one of its download, or
	// holds what one of them holds.
	LibraryFileSame = "same"
)

const (
	libraryFileNotChecked = ", the library's file not checked"
	libraryFileSame       = ", the library's file is the same"
)

// LibraryFileSaid is how a refusal's sentence says it, after the file's name.
func LibraryFileSaid(same bool) string {
	if same {
		return libraryFileSame
	}
	return libraryFileNotChecked
}

// The volume a cause names (TargetCause.Volume): only a sentence that says "the
// downloads volume" in its own words names one. The storage guard's sentences
// do not say which path they measured, so they name none.
const (
	VolumeDownloads = "downloads"
)

// TargetCause is why a target is as it is: its code, and what that code shows
// beside it. A number is nil where the code has none, 0 where it is 0. Text is
// another system's own error text (a download client's, the catalog's, the file
// system's, the database's) as it is: an admin's to see alone (SeenBy).
type TargetCause struct {
	Code TargetCode `json:"code,omitempty"`
	// Downloads is how many downloads are under way, DownloadLimit how many
	// the policy allows at once (CauseWaitingForSlot).
	Downloads     *int `json:"downloads,omitempty"`
	DownloadLimit *int `json:"downloadLimit,omitempty"`
	// Client is the download client's name, Source the search source's name,
	// each where the sentence has it (CauseGrabbed; the client of CauseImportWaits).
	Client string `json:"client,omitempty"`
	Source string `json:"source,omitempty"`
	// ReleasesFound is how many releases the search found, TooEarly how many
	// of them were published before the target aired (CauseReleasesTooEarly).
	ReleasesFound *int `json:"releasesFound,omitempty"`
	TooEarly      *int `json:"tooEarly,omitempty"`
	// Tries is how often the step failed (CauseCopyStopped, CauseHandOverStopped).
	Tries *int `json:"tries,omitempty"`
	// File is the file's name as it is (CauseFileRefused, CauseFileNotTakenIn,
	// CauseFileNameTaken).
	File string `json:"file,omitempty"`
	// LibraryFile is why the copy of a refused file stayed: LibraryFileNotChecked,
	// LibraryFileSame, absent where the catalog named no item (CauseFileRefused).
	LibraryFile string `json:"libraryFile,omitempty"`
	// EpisodesCovered is how many episodes in a row the file covers,
	// EpisodesAllowed the most the catalog takes in one (CauseTooManyEpisodes).
	EpisodesCovered *int `json:"episodesCovered,omitempty"`
	EpisodesAllowed *int `json:"episodesAllowed,omitempty"`
	// Release is the release's name as it is (CauseNotInPack).
	Release string `json:"release,omitempty"`
	// Failures is how many times the target's release failed it in a row, of a
	// cause that is told with it: the cause's own code stays.
	Failures *int `json:"failures,omitempty"`
	// Outcome is what the sentence around a grab's reason says: OutcomeSearchedLater,
	// OutcomeReleaseBlocked, absent for the plain "not grabbed: …".
	Outcome string `json:"outcome,omitempty"`
	// HTTPStatus is the status the source answered the release file with (CauseSourceRefusedFile),
	// or the gateway answered an add with (CauseClientRefusedRelease, CauseGatewayFailing, CauseGatewayRefused).
	HTTPStatus *int `json:"httpStatus,omitempty"`
	// Until is the time of day a source backs off until, as the sentence says it (CauseSourceBackingOff).
	Until string `json:"until,omitempty"`
	// SizeLimit is the largest size a release file may have, as the sentence says it (CauseFileTooLarge).
	SizeLimit string `json:"sizeLimit,omitempty"`
	// Volume is VolumeDownloads, where the sentence names the downloads volume; Needed, Free
	// and Reserve are sizes as the sentence says them (CauseVolumeUnreadable, CauseNoRoom,
	// CauseBelowReserve).
	Volume  string `json:"volume,omitempty"`
	Needed  string `json:"needed,omitempty"`
	Free    string `json:"free,omitempty"`
	Reserve string `json:"reserve,omitempty"`
	// Protocol is the kind of release no client handles (CauseNoClient), or the kind of file
	// the link did not return (CauseNotReleaseFile); Client above names the client the grab
	// asked for, where it named one.
	Protocol string `json:"protocol,omitempty"`
	// Limit is how many release downloads the source allows a day (CauseSourceLimitReached).
	Limit *int `json:"limit,omitempty"`
	// Text is the other system's own text, where the sentence has one. Acquire's own text that
	// can hold an address or a path (a link rule's, a volume's error) counts as one.
	Text string `json:"text,omitempty"`
}

// WithoutText is the cause as someone who may not read another system's own
// error text sees it: the same, without the text. Nil for none.
func (c *TargetCause) WithoutText() *TargetCause {
	if c == nil || c.Text == "" {
		return c
	}
	cp := *c
	cp.Text = ""
	return &cp
}

// data is the jsonb column of a cause: the values the code shows, without the
// code (a column of its own). The text is clipped as the text columns are.
func (c TargetCause) data() string {
	c.Code = ""
	c.Text = clipText(c.Text)
	return dataOf(c)
}

// targetRulesVersion is the version of the reader's rules (ClassifyTarget, with
// notGrabbedOf and what they read): it is part of every proof, so what other
// rules stored is not used. Change it with any change of what the rules give
// for a sentence (TestTheRulesVersionFollowsTheRules fails until it is).
const targetRulesVersion = "3"

// targetProof is the proof stored beside a sentence's code and data
// (acquisition_targets.detail_proof): a fingerprint of the rules' version, the
// code and the sentence, FNV-1a of 64 bits as 16 lowercase hex characters. The
// version and the code hold letters and digits only, so the NUL between the
// three parts keeps them from running into each other; the sentence comes last
// and needs no end. It is made where the sentence is a parameter, so the same
// function serves a writer that classifies it and one that clears the code.
// It is a fingerprint, not a cryptographic hash: nothing here needs to hold
// against someone who wants two sentences to give one proof. It does not cover
// the values: a version from before the proof that sets the same sentence and
// the same code again leaves the proof fitting.
func targetProof(code, text string) string { return proofUnder(targetRulesVersion, code, text) }

// proofUnder is targetProof under a given version of the rules.
func proofUnder(version, code, text string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(version + "\x00" + code + "\x00" + text))
	return fmt.Sprintf("%016x", h.Sum64())
}

// targetClassifications counts the runs of the reader's rules (ClassifyTarget,
// and each wrapper it reads through), for the tests that prove a read of a
// current pair does not run them.
var targetClassifications atomic.Int64

// targetCauseStored are the code, the data and the proof to store beside a
// sentence: what the classifier reads of it, "" and "{}" for a sentence it has
// no rule for, and the proof of the sentence with that code — none where the
// data would not say what the sentence says (the other system's text is
// clipped in it).
func targetCauseStored(text string) (code, data, proof string) {
	c := ClassifyTarget(text)
	if c == nil {
		return "", "{}", targetProof("", text)
	}
	if c.Text != clipText(c.Text) {
		return string(c.Code), c.data(), ""
	}
	return string(c.Code), c.data(), targetProof(string(c.Code), text)
}

// targetCauseGiven are the code, the data and the proof to store beside a
// sentence whose cause its writer gives: the cause's code, its data, and the
// proof of that code and the sentence. A code that is not of the list is not
// stored: the sentence is then stored as one that comes with no cause
// (targetCauseStored). The text is the sentence as it is stored (clipped).
func targetCauseGiven(text string, why TargetCause) (code, data, proof string) {
	if !knownTargetCode(why.Code) {
		return targetCauseStored(text)
	}
	return string(why.Code), why.data(), targetProof(string(why.Code), text)
}

// targetDetailStored are the sentence, the code, the data and the proof a
// writer that takes a sentence stores beside it: the sentence clipped as the
// text columns are, with what the classifier reads of it where its writer gives
// no cause (nil), and with the cause the writer gives where it does
// (targetCauseGiven).
func targetDetailStored(detail string, why *TargetCause) (text, code, data, proof string) {
	text = clipText(detail)
	if why == nil {
		code, data, proof = targetCauseStored(text)
		return text, code, data, proof
	}
	code, data, proof = targetCauseGiven(text, *why)
	return text, code, data, proof
}

// targetProofIfNoCause is the proof of a sentence stored with the empty code:
// the proof where the rules read it as no cause (the pair stored is then what
// they give), none where they read a cause (the sentence is read, as it was).
func targetProofIfNoCause(text string) string {
	if ClassifyTarget(text) != nil {
		return ""
	}
	return targetProof("", text)
}

// sqlProof is a proof as a literal of a statement that stores a fixed
// sentence in SQL (hex digits only).
func sqlProof(proof string) string { return "'" + proof + "'" }

// emptyProof is the proof of no sentence with no code, as the literal of a
// statement that clears a sentence and its code (the pair it leaves, "" and
// "{}", is what the rules give).
var emptyProof = sqlProof(targetProof("", ""))

// targetCauseOf is the cause of a sentence: what it says, values included. Nil
// for a sentence no rule knows.
func targetCauseOf(text string) *TargetCause {
	return ClassifyTarget(text)
}

// targetCauseRead is the cause of a row: the code and values stored beside its
// sentence when the stored proof is the fingerprint of the stored code and the
// sentence now stored, under the rules now in force; the sentence read
// otherwise — a writer that set the sentence alone, a row stored before the
// proof, other rules, data that is not an object. No sentence is no cause.
// Deciding runs no rule.
func targetCauseRead(text, code string, data []byte, proof string) *TargetCause {
	if text == "" {
		return nil
	}
	if proof != "" && proof == targetProof(code, text) {
		if code == "" {
			return nil
		}
		var c TargetCause
		// JSON null unmarshals into the struct without an error: only an object is data
		// a code that is not of the list is not used: the sentence is read
		if knownTargetCode(TargetCode(code)) && json.Unmarshal(data, &c) == nil && !bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
			c.Code = TargetCode(code)
			return &c
		}
	}
	return targetCauseOf(text)
}

const (
	slotWaitSuffix = `(?:; tried again when a slot is free)?`
	keptInClient   = `(?:; the download stays in its client, the release blocked for it)?`
	// a sentence cut short by the clip of its writer ends in "…"
	clipped = `…?`
)

var (
	slotsFullText    = regexp.MustCompile(`^queued: (?:refusing grab: )?(\d+) download\(s\) (?:already in flight|in flight or on their way) \(cap (\d+)\)` + slotWaitSuffix + `$`)
	slotsUnknownText = regexp.MustCompile(`(?s)^queued: (?:refusing grab: )?cannot count active downloads: (.*?)` + slotWaitSuffix + clipped + `$`)
	grabbedText      = regexp.MustCompile(`^grabbed (.+) via (\S+?)` + clipped + `$`)
	answerLostText   = regexp.MustCompile(`(?s)^handed to the gateway, but its answer was lost: waiting for the download's events(?: \((.*?)\)?)?` + clipped + `$`)
	searchFailedText = regexp.MustCompile(`(?s)^search failed: (.*)$`)
	tooEarlyText     = regexp.MustCompile(`(?s)^searched: (\d+) release\(s\) found for .*, (\d+) of them published before it aired — most likely fakes, not taken on their own; ` +
		`pick one under pick a release if you are sure` + clipped + `$`)
	nothingUsableText = regexp.MustCompile(`(?s)^searched: no releases found for .*$`)
	importWaitsText   = regexp.MustCompile(`^downloaded; not copied into the library yet: (.+?) gave its job id .* to an earlier download, whose import is not done \(.*\); queued once it is` + clipped + `$`)
	unreadableText    = regexp.MustCompile(`(?s)^downloaded; the (?:grab|title|targets|download client) could not be read, trying again in \S+: (.*)$`)
	folderMissText    = regexp.MustCompile(`^downloaded; the download's folder is not there, trying again in \S+(?:: .*)?$`)
	copyFailedText    = regexp.MustCompile(`(?s)^downloaded; copying into the library failed, trying again in \S+: (.*)$`)
	handOverFailText  = regexp.MustCompile(`(?s)^downloaded; the hand-over to the catalog failed, trying again in \S+: (.*)$`)
	copyStoppedText   = regexp.MustCompile(`(?s)^downloaded, not in the library: copying into the library failed (\d+) times, so acquire stopped trying; start it again once that is fixed \((.*?)\)?` + clipped + `$`)
	handOverStopText  = regexp.MustCompile(`(?s)^downloaded, not in the library: the hand-over to the catalog failed (\d+) times, so acquire stopped trying; start it again once that is fixed \((.*?)\)?` + clipped + `$`)
	catalogWaitText   = regexp.MustCompile(`(?s)^waiting for the catalog: it does not take episodes by identity yet \((.*?)\)?` + clipped + `$`)
	fileRefusedText   = regexp.MustCompile(`(?s)^the catalog refused (.+?): (.*?)` + keptInClient + clipped + `$`)
	fileSeenText      = regexp.MustCompile(`(?s)^the catalog refused (.+?)(` + libraryFileNotChecked + `|` + libraryFileSame + `): (.*?)` + keptInClient + clipped + `$`)
	// how a request's line said a refusal before it was the sentence of a target
	ingestRefusedText = regexp.MustCompile(`(?s)^ingest failed: ingest (?:4[013-9]\d|42[0-8]): (.*)$`)
	nameTakenText     = regexp.MustCompile(`^another file lies in the arrivals where (.+?) goes` + keptInClient + clipped + `$`)
	tooManyText       = regexp.MustCompile(`^.+ covers (\d+) episodes in a row \(.*\); the catalog takes at most (\d+) in one file` + keptInClient + clipped + `$`)
	noFileText        = regexp.MustCompile(`^the download holds no file for (?:movie|S\d+E\d+)` + keptInClient + clipped + `$`)
	noVideoText       = regexp.MustCompile(`^no video file in the completed download` + keptInClient + clipped + `$`)
	cancelledText     = regexp.MustCompile(`^cancelled: its download was removed from the client; (?:wanted again|the library keeps the file it holds), that release blocked for it$`)
	lostText          = regexp.MustCompile(`^nothing was heard of its download for two days and the gateway does not know it: given up, (?:wanted again|the library keeps the file it holds)$`)
	downloadFailText  = regexp.MustCompile(`(?s)^download failed: (.*)$`)
	packagingText     = regexp.MustCompile(`(?s)^in the library as item \S+; pipeline running(?:; not taken over: (.*?)` + clipped + `)?$`)
	inLibraryText     = regexp.MustCompile(`^the library holds it already, as item \S+$`)
	notInPackText     = regexp.MustCompile(`^the pack (.+) held no file for it; wanted again, the pack blocked for it$`)
	notTakenInText    = regexp.MustCompile(`(?s)^(.+?) was not taken in \((.*?)\)?(?:; (?:S\d+E\d+|movie) is not in the library by it: wanted again, the release blocked for it)?` + clipped + `$`)
	leftForHumanText  = regexp.MustCompile(`(?s)^failed (\d+) times, not tried again on its own: (.*)$`)
	wantedAgainText   = regexp.MustCompile(`(?s)^failed (\d+) times?; wanted again, its failed releases blocked — (.*)$`)
)

func countOf(s string) *int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return nil
	}
	return &n
}

// ClassifyTarget reads a target's sentence: its code and the values it shows,
// by the sentence's fixed parts. A sentence no rule knows is nil.
//
// The target's cause is read through what the sentence is wrapped in when its
// release failed it: "failed 5 times, not tried again on its own: <cause>" and
// "failed N time(s); wanted again, … — <cause>" read as the cause, with the
// number of failures beside it.
func ClassifyTarget(text string) *TargetCause {
	targetClassifications.Add(1)
	if m := leftForHumanText.FindStringSubmatch(text); m != nil {
		return withFailures(ClassifyTarget(m[2]), m[1])
	}
	if m := wantedAgainText.FindStringSubmatch(text); m != nil {
		return withFailures(ClassifyTarget(m[2]), m[1])
	}
	if c, ok := notGrabbedOf(text); ok {
		return c
	}
	switch text {
	case QueuedForGrabText:
		return &TargetCause{Code: CauseQueued}
	case "grabbed":
		return &TargetCause{Code: CauseGrabbed}
	case "downloaded; handing it over to the library":
		return &TargetCause{Code: CauseHandingOver}
	case "downloaded; copying into the library":
		return &TargetCause{Code: CauseCopying}
	case "downloaded; started again by an admin":
		return &TargetCause{Code: CauseStartedAgain}
	}
	if nothingUsableText.MatchString(text) {
		return &TargetCause{Code: CauseNothingUsable}
	}
	if m := slotsFullText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseWaitingForSlot, Downloads: countOf(m[1]), DownloadLimit: countOf(m[2])}
	}
	if m := slotsUnknownText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseSlotsUnknown, Text: m[1]}
	}
	if m := grabbedText.FindStringSubmatch(text); m != nil {
		return grabbedOf(m[1], m[2])
	}
	if m := answerLostText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseAnswerLost, Text: m[1]}
	}
	if m := searchFailedText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseSearchFailed, Text: m[1]}
	}
	if m := tooEarlyText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseReleasesTooEarly, ReleasesFound: countOf(m[1]), TooEarly: countOf(m[2])}
	}
	if m := importWaitsText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseImportWaits, Client: m[1]}
	}
	if m := unreadableText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseRecordsUnreadable, Text: m[1]}
	}
	if folderMissText.MatchString(text) {
		return &TargetCause{Code: CauseFolderMissing}
	}
	if m := copyFailedText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseCopyFailed, Text: m[1]}
	}
	if m := handOverFailText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseHandOverFailed, Text: m[1]}
	}
	if m := copyStoppedText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseCopyStopped, Tries: countOf(m[1]), Text: m[2]}
	}
	if m := handOverStopText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseHandOverStopped, Tries: countOf(m[1]), Text: m[2]}
	}
	if m := catalogWaitText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseCatalogNotReady, Text: m[1]}
	}
	if m := fileSeenText.FindStringSubmatch(text); m != nil {
		seen := LibraryFileNotChecked
		if m[2] == libraryFileSame {
			seen = LibraryFileSame
		}
		return &TargetCause{Code: CauseFileRefused, File: m[1], LibraryFile: seen, Text: m[3]}
	}
	if m := fileRefusedText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseFileRefused, File: m[1], Text: m[2]}
	}
	if m := ingestRefusedText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseFileRefused, Text: m[1]}
	}
	if m := nameTakenText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseFileNameTaken, File: m[1]}
	}
	if m := packagingText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CausePackaging, Text: m[1]}
	}
	if m := tooManyText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseTooManyEpisodes, EpisodesCovered: countOf(m[1]), EpisodesAllowed: countOf(m[2])}
	}
	switch {
	case noFileText.MatchString(text):
		return &TargetCause{Code: CauseNoMatchingFile}
	case noVideoText.MatchString(text):
		return &TargetCause{Code: CauseNoVideoFile}
	case cancelledText.MatchString(text):
		return &TargetCause{Code: CauseDownloadCancelled}
	case lostText.MatchString(text):
		return &TargetCause{Code: CauseDownloadLost}
	case inLibraryText.MatchString(text):
		return &TargetCause{Code: CauseInLibrary}
	}
	if m := downloadFailText.FindStringSubmatch(text); m != nil {
		c := &TargetCause{Code: CauseDownloadFailed}
		// a failure with no text of the client's reads "download failed: download failed"
		if m[1] != "download failed" {
			c.Text = m[1]
		}
		return c
	}
	if m := notInPackText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseNotInPack, Release: m[1]}
	}
	if m := notTakenInText.FindStringSubmatch(text); m != nil {
		return &TargetCause{Code: CauseFileNotTakenIn, File: m[1], Text: m[2]}
	}
	return nil
}

// withFailures is the cause a failure's wrapper tells, with how many times the
// release failed the target. A wrapped sentence no rule knows is no cause.
func withFailures(c *TargetCause, n string) *TargetCause {
	if c == nil {
		return nil
	}
	c.Failures = countOf(n)
	return c
}

// grabbedOf reads what a grab's sentence says between "grabbed" and its client:
// "<NZB|torrent|link> <what> from <source>", or what alone where the release has
// no source named. What is the episodes the release covers, or the title: the
// sentence does not name the release.
func grabbedOf(what, client string) *TargetCause {
	c := &TargetCause{Code: CauseGrabbed, Client: client}
	for _, protocol := range []string{"NZB ", "torrent ", "link "} {
		rest, ok := strings.CutPrefix(what, protocol)
		if !ok {
			continue
		}
		if i := strings.LastIndex(rest, " from "); i >= 0 {
			c.Source = rest[i+len(" from "):]
		}
		break
	}
	return c
}
