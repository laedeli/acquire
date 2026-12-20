package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/gateway"
	"github.com/laedeli/acquire/internal/store"
)

// The reader of a grab not made (store.ClassifyTarget) is tied to its writers:
// each case builds the REAL error a writer returns, makes the stored sentence
// with notGrabbedDetail, and reads it back. Each case also takes the cause the writer gives
// off the same error, as targetGrabFailed does (notGrabbed), and compares it with the
// reader's, member by member: the exceptions are the list causeExceptions, and the cases
// whose reason carries no cause are the list writtenAsSentence.
//
// Tied here: linkRefused, sourceRefusedFile (a status that is the source's own
// and one that is the release's), fileTooLarge (the .torrent form of fetchRelease),
// awaitsApproval, notMonitored, overRuleLimit, namesNoEpisode, waitingForSlot (the
// reservation's form), noClient (no client enabled, none for a protocol),
// volumeUnreadable, noRoom, belowReserve (the downloads volume's forms and the
// storage guard's, with and without a replacement), grabFailed (an error of the
// standard library), and from the part for acquire's own texts: fetchFailed (the
// real fetch, and the definition source's wrapper), reading (releaseUnreadable: both
// reads of fetchRelease, the first bytes and the rest, through readingErr),
// notReleaseFile (both kinds, and the definition source's .torrent form),
// sourceBackingOff and sourceCannotRun (the sentence builders the definition
// source's fetch uses, in the wrapper it uses), clientRefusedRelease,
// gatewayFailing, gatewayRefused (an add the gateway refused, and a client it
// does not know), gatewayBusy, gatewayUnreachable and gatewayNotConfigured (each
// from the real gateway client through addFailed), timedOut (both kinds of a done
// context).
//
// Also tied now: sourceRemoved (fetchFrom with no source to read), fileTooLarge of an NZB,
// noClient for a kind the reader does not know, and a release whose name holds the
// sentence's own words.
//
// NOT tied, because the writer needs a database or a definition source to run (each still
// gives its cause, made by the code that makes the reason): linkInvalid (the policy refuses
// an address that is no URL first), noTarget, wrongEpisode, noTrackedEpisode (covering reads
// the title's targets), waitingForSlot's count of downloads and slotsUnknown (slotsHeld
// reads the downloads), noClient with a named client, the client that is disabled or does
// not take the kind, and the clients that cannot be read (resolveClient and pickClient read
// the clients), sourceLimitReached (spendGrab reads the source), and the definition source's
// own fetch (definitionSite reads the source, fetchDefinitionRelease needs its site): there
// the rows build the wrapped error by hand (fetchingErr around the real builders of the
// backing off and the cannot run), so the call sites that wrap it, fetchFrom (handoff.go)
// and fetchDefinitionRelease (sitedefs.go), are NOT tied. The reason of a context that is out
// of time as it comes, and of any other error (the standard library's, the store's), carries
// no cause: it is stored as its sentence (writtenAsSentence).
func TestTheReaderOfAGrabNotMadeReadsItsWriters(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/huge-torrent":
			_, _ = w.Write([]byte("d8:announce"))
			_, _ = w.Write(make([]byte, maxTorrentBytes))
		case "/huge-nzb":
			_, _ = w.Write([]byte("<nzb>"))
			_, _ = w.Write(make([]byte, maxNZBBytes))
		case "/gone":
			http.NotFound(w, r)
		case "/short":
			// the answer says it is longer than what comes: the read of it fails
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte("d8:announce"))
		case "/short-late":
			// longer than the first read: it ends early in the read after it
			w.Header().Set("Content-Length", fmt.Sprint(sniffBytes+1000))
			_, _ = w.Write([]byte("d8:announce"))
			_, _ = w.Write(make([]byte, sniffBytes))
		case "/page":
			_, _ = w.Write([]byte("<html>not a release</html>"))
		default:
			http.Error(w, "nope", http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	fetch := func(link, protocol string) error {
		_, err := fetchService().fetchRelease(ctx, link, protocol, "Example")
		return err
	}
	refusedErr := fetch("http://169.254.169.254/latest", "usenet")
	if refusedErr == nil {
		t.Fatal("a metadata address was fetched")
	}

	const gb = int64(1) << 30
	free := func(n int64, err error) func(string) (int64, error) {
		return func(string) (int64, error) { return n, err }
	}
	managed := store.DownloadClient{ID: "client-a", Managed: true, LocalPath: "/downloads/client-a"}
	volume := &Service{freeSpace: free(100*gb, nil)}
	volume.cfg.ArrivalsRoot, volume.cfg.DownloadsReserveBytes = "/arrivals", 30*gb
	unreadable := &Service{freeSpace: free(0, errors.New("input/output error"))}
	unreadable.cfg.ArrivalsRoot = "/arrivals"
	// the storage guard: the floor is 500 GB unless the environment sets another
	guard := func(freeBytes int64, path string) *Service {
		s := &Service{freeSpace: free(freeBytes, nil)}
		s.cfg.DownloadsRoot = path
		return s
	}
	admit := func(s *Service, size int64, replaces bool) error {
		return s.admitGrab(ctx, store.DownloadClient{ID: "client-a"}, size, "usenet", replaces)
	}
	// the real read of a path that is not there, as the deployment's own reader says it
	missing := &Service{freeSpace: freeSpaceAt}
	missing.cfg.DownloadsRoot = "/no-such-folder-for-the-test"
	guardUnreadable := admit(missing, 1, false)
	low := &Service{freeSpace: free(12*gb, nil)}
	low.cfg.ArrivalsRoot, low.cfg.DownloadsReserveBytes = "/arrivals", 30*gb
	_, noClientErr := chooseClient(nil, "usenet", "")
	_, noClientOtherErr := chooseClient(nil, "ftp", "")
	volumeErr := func(s *Service, size int64, protocol string) error {
		return s.admitDownloadsVolume(managed, size, protocol)
	}
	_, _, openedErr := (&Service{}).covering(ctx, store.Title{Kind: "series", Title: "Example Show"}, store.Target{}, "Example.Show.2020-GRP")

	_, _, oddNameErr := (&Service{}).covering(ctx, store.Title{Kind: "series", Title: "Example Show"}, store.Target{}, "Odd names no episode or season of Name")
	// a caller that went away: the context's own error, as the two places that check it give it
	gone, goneCancel := context.WithCancel(ctx)
	goneCancel()
	callerGone := gone.Err()
	// a release a definition source offered, whose source is gone (the real call: no source is read for id 0)
	_, removedErr := fetchService().fetchFrom(ctx, 0, true, "http://example.invalid/x.nzb", "usenet", "Example")

	// a server that is gone: nothing answers there
	goneSrv := httptest.NewServer(http.NotFoundHandler())
	goneURL := goneSrv.URL
	goneSrv.Close()
	fetchGone := fetch(goneURL+"/x", "usenet")
	readShort := fetch(srv.URL+"/short", "usenet")
	readShortLate := fetch(srv.URL+"/short-late", "torrent")
	// the real gateway client against a gateway that answers, or that is not there
	gwAdd := func(status int, body, retryAfter string) error {
		gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if retryAfter != "" {
				w.Header().Set("Retry-After", retryAfter)
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		defer gw.Close()
		_, err := gateway.New(gw.URL, nil).Add(ctx, gateway.AddRequest{Client: "client-a"})
		return addFailed(err)
	}
	_, gwGoneErr := gateway.New(goneURL, nil).Add(ctx, gateway.AddRequest{Client: "client-a"})
	_, gwOffErr := (&gateway.Client{}).Add(ctx, gateway.AddRequest{Client: "client-a"})
	// what a definition source's fetch says: the writer's sentence builders and the writer's
	// wrapper (fetchingErr), but the wrapping is COPIED BY HAND here: the calls that wrap
	// (fetchFrom in handoff.go, fetchDefinitionRelease in sitedefs.go) read the source and
	// its site, and never run in this test
	backOff := time.Date(2026, 12, 20, 14, 30, 0, 0, time.UTC)
	tail := func(err error, prefix string) string { return strings.TrimPrefix(err.Error(), prefix) }

	for _, c := range []struct {
		name string
		err  error
		want store.TargetCause // without the outcome
		out  string
	}{
		{"the release could not be fetched", fetchGone,
			store.TargetCause{Code: store.CauseFetchFailed, Text: tail(fetchGone, "fetching the release: ")}, store.OutcomeSearchedLater},
		{"the definition source's fetch refused", badRelease{fetchingErr(errors.New("not found"))},
			store.TargetCause{Code: store.CauseFetchFailed, Text: "not found"}, store.OutcomeReleaseBlocked},
		{"the definition source backs off", unavailable{error: fetchingErr(backingOffErr(backOff))},
			store.TargetCause{Code: store.CauseSourceBackingOff, Until: "14:30 UTC"}, store.OutcomeSearchedLater},
		{"the definition source cannot run here", unavailable{error: fetchingErr(cannotRunHereErr("needs a browser"))},
			store.TargetCause{Code: store.CauseSourceCannotRun, Text: "needs a browser"}, store.OutcomeSearchedLater},
		{"the release could not be read", readShort,
			store.TargetCause{Code: store.CauseReleaseUnreadable, Text: tail(readShort, "reading the release: ")}, store.OutcomeSearchedLater},
		{"the release could not be read to its end", readShortLate,
			store.TargetCause{Code: store.CauseReleaseUnreadable, Text: tail(readShortLate, "reading the release: ")}, store.OutcomeSearchedLater},
		{"the link returned no NZB", fetch(srv.URL+"/page", "usenet"),
			store.TargetCause{Code: store.CauseNotReleaseFile, Protocol: "usenet"}, store.OutcomeSearchedLater},
		{"the link returned no .torrent file", fetch(srv.URL+"/page", "torrent"),
			store.TargetCause{Code: store.CauseNotReleaseFile, Protocol: "torrent"}, store.OutcomeSearchedLater},
		{"the definition source's link returned no .torrent file", badRelease{notReleaseFileErr("torrent")},
			store.TargetCause{Code: store.CauseNotReleaseFile, Protocol: "torrent"}, store.OutcomeReleaseBlocked},
		{"the client refused the release", gwAdd(502, "the client rejected the source", ""),
			store.TargetCause{Code: store.CauseClientRefusedRelease, HTTPStatus: causeInt(502), Text: "the client rejected the source"}, store.OutcomeReleaseBlocked},
		{"the gateway fails for now", gwAdd(503, "the client is down", ""),
			store.TargetCause{Code: store.CauseGatewayFailing, HTTPStatus: causeInt(503), Text: "the client is down"}, store.OutcomeSearchedLater},
		{"a 502 that is not the client's refusal", gwAdd(502, "bad gateway", ""),
			store.TargetCause{Code: store.CauseGatewayFailing, HTTPStatus: causeInt(502), Text: "bad gateway"}, store.OutcomeSearchedLater},
		{"the gateway refuses for its configuration", gwAdd(400, "malformed add", ""),
			store.TargetCause{Code: store.CauseGatewayRefused, HTTPStatus: causeInt(400), Text: "malformed add"}, ""},
		{"the gateway does not know the client", gwAdd(404, "no such client", ""),
			store.TargetCause{Code: store.CauseGatewayRefused, Text: "no such client"}, ""},
		{"the gateway is busy", gwAdd(429, "", "30"), store.TargetCause{Code: store.CauseGatewayBusy}, store.OutcomeSearchedLater},
		{"the gateway cannot be reached", addFailed(gwGoneErr),
			store.TargetCause{Code: store.CauseGatewayUnreachable, Text: tail(gwGoneErr, "the download gateway cannot be reached: ")}, store.OutcomeSearchedLater},
		{"no gateway is configured", addFailed(gwOffErr), store.TargetCause{Code: store.CauseGatewayNotConfigured}, ""},
		{"the caller went away before the add", unavailable{error: contextDone(callerGone)}, store.TargetCause{Code: store.CauseTimedOut}, store.OutcomeSearchedLater},
		{"the time ran out", context.DeadlineExceeded, store.TargetCause{Code: store.CauseTimedOut}, ""},

		{"the link refused", refusedErr,
			store.TargetCause{Code: store.CauseLinkRefused, Text: strings.TrimPrefix(refusedErr.Error(), "release link refused: ")}, store.OutcomeReleaseBlocked},
		{"the source's answer that is the release's", fetch(srv.URL+"/gone", "usenet"),
			store.TargetCause{Code: store.CauseSourceRefusedFile, HTTPStatus: causeInt(404)}, store.OutcomeReleaseBlocked},
		{"the source's answer that is the source's", fetch(srv.URL+"/busy", "usenet"),
			store.TargetCause{Code: store.CauseSourceRefusedFile, HTTPStatus: causeInt(503)}, store.OutcomeSearchedLater},
		{"a .torrent file too large", fetch(srv.URL+"/huge-torrent", "torrent"),
			store.TargetCause{Code: store.CauseFileTooLarge, SizeLimit: fmt.Sprintf("%d MiB", maxTorrentBytes>>20)}, store.OutcomeReleaseBlocked},
		{"an NZB too large", fetch(srv.URL+"/huge-nzb", "usenet"),
			store.TargetCause{Code: store.CauseFileTooLarge, SizeLimit: fmt.Sprintf("%d MiB", maxNZBBytes>>20)}, store.OutcomeReleaseBlocked},
		{"the source was removed", removedErr,
			store.TargetCause{Code: store.CauseSourceRemoved}, ""},
		{"the request awaits approval", errAwaitsApproval, store.TargetCause{Code: store.CauseAwaitsApproval}, ""},
		{"the title is not monitored", errNotWantedNow, store.TargetCause{Code: store.CauseNotMonitored}, ""},
		{"over the rule's limits", errOverRule, store.TargetCause{Code: store.CauseOverRuleLimit}, ""},
		{"a release that names no episode", openedErr,
			store.TargetCause{Code: store.CauseNamesNoEpisode, Release: "Example.Show.2020-GRP"}, ""},
		{"a release whose name holds the sentence's own words", oddNameErr,
			store.TargetCause{Code: store.CauseNamesNoEpisode, Release: "Odd"}, ""},
		{"the reservation's cap", reservationFull(&store.AtCapacityError{InFlight: 3, Max: 3}),
			store.TargetCause{Code: store.CauseWaitingForSlot, Downloads: causeInt(3), DownloadLimit: causeInt(3)}, ""},
		{"no client enabled", errNoClient(""), store.TargetCause{Code: store.CauseNoClient}, ""},
		{"no client for a protocol", noClientErr, store.TargetCause{Code: store.CauseNoClient, Protocol: "usenet"}, ""},
		{"no client for a kind the reader does not know", noClientOtherErr,
			store.TargetCause{Code: store.CauseGrabFailed, Text: "no download client handles ftp — add one under download clients"}, ""},
		{"the downloads volume unreadable", volumeErr(unreadable, 1, "usenet"),
			store.TargetCause{Code: store.CauseVolumeUnreadable, Volume: store.VolumeDownloads, Text: "input/output error"}, ""},
		{"the downloads volume below its reserve", volumeErr(low, 0, "usenet"),
			store.TargetCause{Code: store.CauseBelowReserve, Volume: store.VolumeDownloads, Free: "12.0 GB", Reserve: "30.0 GB"}, ""},
		{"no room for an NZB", volumeErr(volume, 36*gb, "usenet"),
			store.TargetCause{Code: store.CauseNoRoom, Volume: store.VolumeDownloads, Needed: "102.0 GB", Free: "100.0 GB"}, ""},
		{"no room for a release", volumeErr(volume, 71*gb, "torrent"),
			store.TargetCause{Code: store.CauseNoRoom, Volume: store.VolumeDownloads, Needed: "101.0 GB", Free: "100.0 GB"}, ""},
		{"the guard: no path", admit(guard(gb, ""), 1, false),
			store.TargetCause{Code: store.CauseVolumeUnreadable, Text: "storage guard: no path configured"}, ""},
		{"the guard: unreadable", guardUnreadable,
			store.TargetCause{Code: store.CauseVolumeUnreadable, Text: strings.TrimPrefix(guardUnreadable.Error(), "refusing grab: ")}, ""},
		{"the guard: below the floor", admit(guard(100*gb, "/media"), 1, false),
			store.TargetCause{Code: store.CauseBelowReserve, Free: "100.0 GB", Reserve: "500.0 GB"}, ""},
		{"the guard: below the floor, a replacement", admit(guard(100*gb, "/media"), 8*gb, true),
			store.TargetCause{Code: store.CauseBelowReserve, Free: "100.0 GB", Reserve: "500.0 GB"}, ""},
		{"the guard: no room", admit(guard(600*gb, "/media"), 600*gb, false),
			store.TargetCause{Code: store.CauseNoRoom, Needed: "650.0 GB", Free: "600.0 GB"}, ""},
		{"the guard: no room, a replacement", admit(guard(600*gb, "/media"), 600*gb, true),
			store.TargetCause{Code: store.CauseNoRoom, Needed: "1.2 TB", Free: "600.0 GB"}, ""},
		{"an error nothing says", io.ErrUnexpectedEOF, store.TargetCause{Code: store.CauseGrabFailed, Text: "unexpected EOF"}, ""},
	} {
		if c.err == nil {
			t.Errorf("%s: the writer gave no error", c.name)
			continue
		}
		text := notGrabbedDetail(c.err)
		want := c.want
		want.Outcome = c.out
		got := store.ClassifyTarget(text)
		if !reflect.DeepEqual(got, &want) {
			t.Errorf("%s: %q reads as %+v, want %+v", c.name, text, got, &want)
		}
		// the cause the writer gives, taken off the real error as targetGrabFailed takes it:
		// the reader's, member by member, but for the exceptions
		sentence, given := notGrabbed(c.err)
		if sentence != text {
			t.Errorf("%s: the sentence is %q, then %q", c.name, text, sentence)
		}
		if why, none := writtenAsSentence[c.name]; none {
			if given != nil {
				t.Errorf("%s: the writer gives a cause (%+v), and none is meant: %s", c.name, given, why)
			}
			continue
		}
		if given == nil {
			t.Errorf("%s: the writer gives no cause", c.name)
			continue
		}
		wantGiven := want
		for _, e := range causeExceptions[c.name] {
			e.apply(t, c.name, &wantGiven)
		}
		if !reflect.DeepEqual(given, &wantGiven) {
			t.Errorf("%s: the writer gives %+v, the reader reads %+v (but for %v)", c.name, given, &want, causeExceptions[c.name])
		}
	}
}

// writtenAsSentence are the cases whose reason carries no cause: no code makes it (an error
// of the standard library or of the store, a context that is out of time as it comes), so it
// is stored as its sentence alone and the reader's rules read it.
var writtenAsSentence = map[string]string{
	"the time ran out":      "a deadline of the standard library, as it comes: no code makes it",
	"an error nothing says": "an error of the standard library: no code makes it",
}

// causeException is a member where the cause a writer gives is not what the reader reads of
// the sentence it stores: a name, or another system's text, that the sentence cut, clipped or
// split at one of its own separators is whole in the writer's cause. The test holds both values.
type causeException struct {
	member string // the member of store.TargetCause
	why    string
	reader string // what the reader reads of the sentence
	writer string // what the writer gives
}

func (e causeException) String() string { return e.member + ": " + e.why }

// apply puts the writer's value where the reader's is, after it checked the reader's is the one the exception names.
func (e causeException) apply(t *testing.T, name string, c *store.TargetCause) {
	t.Helper()
	f := reflect.ValueOf(c).Elem().FieldByName(e.member)
	if !f.IsValid() || f.Kind() != reflect.String {
		t.Errorf("%s: %s is no text member of the cause", name, e.member)
		return
	}
	if f.String() != e.reader {
		t.Errorf("%s: the reader reads %s %q, the exception says %q", name, e.member, f.String(), e.reader)
	}
	f.SetString(e.writer)
}

// The exceptions, by case. Each reads: the member, why, what the reader reads of the sentence, what the writer gives.
var causeExceptions = map[string][]causeException{
	"a release whose name holds the sentence's own words": {{
		member: "Release", reader: "Odd", writer: "Odd names no episode or season of Name",
		why: "the reader splits the release's name at the first of the sentence's own words; the writer gives the name whole",
	}},
}

// The protocols the code tries a link of unknown kind in are the protocols a
// download client can handle, which a sentence's protocol is read against.
func TestTheProtocolsOfTheOrderAreTheListOfTheReader(t *testing.T) {
	for _, prefer := range []string{"usenet", "torrent"} {
		got := slices.Clone(protocolOrder(prefer))
		want := slices.Clone(store.ClientProtocols)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("order for %q: %v, the reader knows %v", prefer, got, want)
		}
	}
}

func causeInt(n int) *int { return &n }
