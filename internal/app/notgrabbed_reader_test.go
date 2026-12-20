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
	"strconv"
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
// Also tied: a fetch of a release file, and the read of its body, that ended because the fetch's
// own time limit ran out (timedOut, set short for the call), and the same fetch cut short by the
// caller's time (fetchFailed, as before); the storage guard's refusals for the client's folder and
// for the library's storage (the kind of place is the writer's alone).
//
// Tied through the one small function the place calls (the place needs a database or a
// source to run, the function makes the error and its cause together): linkInvalid
// (linkInvalidErr), noTarget, wrongEpisode, noTrackedEpisode (noTargetErr, wrongEpisodeErr,
// noTrackedEpisodeErr), waitingForSlot's count of downloads and slotsUnknown (slotsInFlight,
// slotsUncounted, slotsRefusal), noClient with a named client, the client that is disabled
// or does not take the kind, and the clients that cannot be read (noClientNamedErr,
// clientDisabledErr, clientNotHandlingErr, clientsUnreadableErr), sourceLimitReached
// (sourceLimitErr).
//
// NOT tied: the definition source's own fetch (definitionSite reads the source,
// fetchDefinitionRelease needs its site): there the rows build the wrapped error by hand
// (fetchingErr around the real builders of the backing off and the cannot run), so the call
// sites that wrap it, fetchFrom (handoff.go) and fetchDefinitionRelease (sitedefs.go), are NOT
// tied. The reason of a context that is out of time as it comes, and of any other error (the
// standard library's, the store's), carries no cause: it is stored as its sentence
// (writtenAsSentence), and so does a wrongEpisode of an anchor that is no episode.
//
// The cases from "a text that ends in the cut mark" on are the exceptions (causeExceptions):
// each holds both values and why. Two more differences cannot be reached in production and
// have no case: a fetchFailed text that starts with "cannot run here: " or "the source is
// backing off until " (the definition source's own download makes the first itself, and its
// fetch checks the cannot-run before), and a volume error that does not start with
// "statfs " or "storage guard: no path configured" (the only reader of the free space,
// storage.FreeAt, says no other).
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
		case "/slow":
			// no answer before the fetch's time limit
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		case "/slow-body":
			// the answer starts and does not end before the fetch's time limit
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte("d8:announce"))
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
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
	badVolume := &Service{freeSpace: free(0, errors.New("bad…"))}
	badVolume.cfg.ArrivalsRoot = "/arrivals"
	episode := store.Target{SeasonNumber: causeInt(1), EpisodeNumber: causeInt(2)}
	// the storage guard: the floor is 500 GB unless the environment sets another
	guard := func(freeBytes int64, path string) *Service {
		s := &Service{freeSpace: free(freeBytes, nil)}
		s.cfg.DownloadsRoot = path
		return s
	}
	admit := func(s *Service, size int64, replaces bool) error {
		return s.admitGrab(ctx, store.DownloadClient{ID: "client-a"}, size, "usenet", replaces)
	}
	// a client with a folder of its own: the guard measures that folder, whatever the downloads root is
	admitFolder := func(s *Service, size int64) error {
		return s.admitGrab(ctx, store.DownloadClient{ID: "client-b", LocalPath: "/clients/b"}, size, "usenet", false)
	}
	// a client the deployment runs: the downloads volume has room, the library's storage (the arrivals folder) is the guard's place
	library := func(freeBytes int64) *Service {
		s := &Service{freeSpace: func(path string) (int64, error) {
			if path == "/arrivals" {
				return freeBytes, nil
			}
			return 5000 * gb, nil
		}}
		s.cfg.ArrivalsRoot = "/arrivals"
		return s
	}
	admitLibrary := func(s *Service, size int64, replaces bool) error {
		return s.admitGrab(ctx, managed, size, "usenet", replaces)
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
	tail := func(err error, prefix string) string { return strings.TrimPrefix(err.Error(), prefix) }
	// a fetch cut short by its own time limit (set short for the call alone), and by the caller's
	fetchWithin := func(limit time.Duration, caller context.Context, link, protocol string) error {
		old := releaseFetchLimit
		releaseFetchLimit = limit
		defer func() { releaseFetchLimit = old }()
		_, err := fetchService().fetchRelease(caller, link, protocol, "Example")
		return err
	}
	slowRequest := fetchWithin(100*time.Millisecond, ctx, srv.URL+"/slow", "usenet")
	slowBody := fetchWithin(100*time.Millisecond, ctx, srv.URL+"/slow-body", "torrent")
	callerLimit, stopCallerLimit := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stopCallerLimit()
	callerOut := fetchWithin(time.Minute, callerLimit, srv.URL+"/slow", "usenet")
	// the texts the reader reads there are the transport's own, and hold the address of the test's server
	dynamic := map[string][]causeException{
		"the release fetch ran out of its time": {
			{member: "Code", reader: string(store.CauseFetchFailed), writer: string(store.CauseTimedOut),
				why: "the sentence says the transport's text; the writer knows the fetch's own time limit ran out"},
			{member: "Text", reader: tail(slowRequest, "fetching the release: "), writer: "",
				why: "a time limit that ran out has no text of another system's"},
		},
		"the release's body ran out of its time": {
			{member: "Code", reader: string(store.CauseReleaseUnreadable), writer: string(store.CauseTimedOut),
				why: "the sentence says the transport's text; the writer knows the fetch's own time limit ran out"},
			{member: "Text", reader: tail(slowBody, "reading the release: "), writer: "",
				why: "a time limit that ran out has no text of another system's"},
		},
	}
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

	for _, c := range []struct {
		name string
		err  error
		want store.TargetCause // without the outcome
		out  string
	}{
		{"the release could not be fetched", fetchGone,
			store.TargetCause{Code: store.CauseFetchFailed, Text: tail(fetchGone, "fetching the release: ")}, store.OutcomeSearchedLater},
		{"the release fetch ran out of its time", slowRequest,
			store.TargetCause{Code: store.CauseFetchFailed, Text: tail(slowRequest, "fetching the release: ")}, store.OutcomeSearchedLater},
		{"the release's body ran out of its time", slowBody,
			store.TargetCause{Code: store.CauseReleaseUnreadable, Text: tail(slowBody, "reading the release: ")}, store.OutcomeSearchedLater},
		{"the caller's own time ran out during the fetch", callerOut,
			store.TargetCause{Code: store.CauseFetchFailed, Text: tail(callerOut, "fetching the release: ")}, store.OutcomeSearchedLater},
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
		{"the guard: below the floor, the client's own folder", admitFolder(guard(100*gb, "/media"), 1),
			store.TargetCause{Code: store.CauseBelowReserve, Free: "100.0 GB", Reserve: "500.0 GB"}, ""},
		{"the guard: no room, the client's own folder", admitFolder(guard(600*gb, "/media"), 600*gb),
			store.TargetCause{Code: store.CauseNoRoom, Needed: "650.0 GB", Free: "600.0 GB"}, ""},
		{"the guard: below the floor, the library's storage", admitLibrary(library(100*gb), 1, false),
			store.TargetCause{Code: store.CauseBelowReserve, Free: "100.0 GB", Reserve: "500.0 GB"}, ""},
		{"the guard: no room, the library's storage", admitLibrary(library(600*gb), 600*gb, false),
			store.TargetCause{Code: store.CauseNoRoom, Needed: "650.0 GB", Free: "600.0 GB"}, ""},
		{"an error nothing says", io.ErrUnexpectedEOF, store.TargetCause{Code: store.CauseGrabFailed, Text: "unexpected EOF"}, ""},

		// the reasons whose writer needs a database or a source to run: the error and its cause are
		// made by one small function the place calls, and the test calls the same function
		{"the slots: the downloads in flight", slotsRefusal(slotsInFlight(2, 3)),
			store.TargetCause{Code: store.CauseWaitingForSlot, Downloads: causeInt(2), DownloadLimit: causeInt(3)}, ""},
		{"the slots: the count of downloads that cannot be read", slotsRefusal(slotsUncounted(errors.New("connection refused"))),
			store.TargetCause{Code: store.CauseSlotsUnknown, Text: "connection refused"}, ""},
		{"the title has no target", noTargetErr("Example Show"), store.TargetCause{Code: store.CauseNoTarget}, ""},
		{"a release that does not hold the episode", wrongEpisodeErr("Example.Show.S01E02-GRP", episode),
			store.TargetCause{Code: store.CauseWrongEpisode, Release: "Example.Show.S01E02-GRP"}, ""},
		{"a release that holds no episode acquire tracks", noTrackedEpisodeErr("Example.Show.S09E01-GRP", "Example Show"),
			store.TargetCause{Code: store.CauseNoTrackedEpisode, Release: "Example.Show.S09E01-GRP"}, ""},
		{"the source's downloads of the day", sourceLimitErr("Example Source", 3),
			store.TargetCause{Code: store.CauseSourceLimitReached, Source: "Example Source", Limit: causeInt(3)}, ""},
		{"a named client that is not there", noClientNamedErr("client-a"), store.TargetCause{Code: store.CauseNoClient, Client: "client-a"}, ""},
		{"a named client that is turned off", clientDisabledErr("client-a"),
			store.TargetCause{Code: store.CauseGrabFailed, Text: "download client client-a is disabled"}, ""},
		{"a named client that does not take the protocol", clientNotHandlingErr("client-a", "torrent"),
			store.TargetCause{Code: store.CauseGrabFailed, Text: "download client client-a does not handle torrent"}, ""},
		{"the download clients cannot be read", clientsUnreadableErr(errors.New("connection refused")),
			store.TargetCause{Code: store.CauseGrabFailed, Text: "cannot read download clients: connection refused"}, ""},
		{"the release link is no address", badRelease{linkInvalidErr()}, store.TargetCause{Code: store.CauseLinkInvalid}, store.OutcomeReleaseBlocked},

		// the exceptions (causeExceptions): another system's text or a name holds the sentence's own
		// words or marks, so the reader's reading is not the writer's cause
		{"a text that ends in the cut mark: the gateway's body", gwAdd(400, "bad…", ""),
			store.TargetCause{Code: store.CauseGatewayRefused, HTTPStatus: causeInt(400), Text: "bad"}, ""},
		{"a text that ends in the cut mark: the volume's error", volumeErr(badVolume, 1, "usenet"),
			store.TargetCause{Code: store.CauseVolumeUnreadable, Volume: store.VolumeDownloads, Text: "bad"}, ""},
		{"a text that ends in the cut mark: a reason with no code", otherReason(errors.New("x…")),
			store.TargetCause{Code: store.CauseGrabFailed, Text: "x"}, ""},
		{"a body that ends in the words of the wrapper", gwAdd(400, "x; that release is blocked for it", ""),
			store.TargetCause{Code: store.CauseGatewayRefused, HTTPStatus: causeInt(400), Text: "x"}, store.OutcomeReleaseBlocked},
		{"a read's text that holds another rule's words", unavailable{error: readingErr(errors.New("x names no episode or season of y"))},
			store.TargetCause{Code: store.CauseNamesNoEpisode, Release: "reading the release: x"}, store.OutcomeSearchedLater},
		{"a release's name with the words of a rule", noTrackedEpisodeErr("A holds no episode acquire tracks of B", "Example Show"),
			store.TargetCause{Code: store.CauseNoTrackedEpisode, Release: "A"}, ""},
		{"a title that is empty", noTargetErr(""), store.TargetCause{Code: store.CauseGrabFailed, Text: " has no target to grab for"}, ""},
		{"a title with a line break", noTargetErr("A\nB"), store.TargetCause{Code: store.CauseGrabFailed, Text: "A\nB has no target to grab for"}, ""},
		{"a source's name with a line break", sourceLimitErr("S\nrc", 3),
			store.TargetCause{Code: store.CauseGrabFailed, Text: "S\nrc has used its 3 release downloads for today: daily release download limit reached"}, ""},

		// an anchor that is no episode: the reason carries no cause, and is read as before
		{"a release that does not hold an anchor that is no episode", wrongEpisodeErr("Example.Show.S01E02-GRP", store.Target{}),
			store.TargetCause{Code: store.CauseGrabFailed, Text: "Example.Show.S01E02-GRP does not hold movie"}, ""},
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
		exceptions := append(slices.Clone(causeExceptions[c.name]), dynamic[c.name]...)
		for _, e := range exceptions {
			e.apply(t, c.name, &wantGiven)
		}
		if !reflect.DeepEqual(given, &wantGiven) {
			t.Errorf("%s: the writer gives %+v, the reader reads %+v (but for %v)", c.name, given, &want, exceptions)
		}
	}
}

// writtenAsSentence are the cases whose reason carries no cause: no code makes it (an error
// of the standard library or of the store, a context that is out of time as it comes), so it
// is stored as its sentence alone and the reader's rules read it.
var writtenAsSentence = map[string]string{
	"the time ran out":      "a deadline of the standard library, as it comes: no code makes it",
	"an error nothing says": "an error of the standard library: no code makes it",

	"a release that does not hold an anchor that is no episode": "the code is true for an anchor that is an episode only",
}

// causeException is a member where the cause a writer gives is not what the reader reads of
// the sentence it stores: another system's text or a name holds the sentence's own words or
// marks (the cut mark, a rule's words, a line break), so the reader's reading is the wrong one
// and the writer's cause is right. The test holds both values: a text member as the text, a
// number as its digits, a moment as RFC 3339 in UTC, or "nil".
type causeException struct {
	member string // the member of store.TargetCause
	why    string
	reader string // what the reader reads of the sentence
	writer string // what the writer gives
}

func (e causeException) String() string { return e.member + ": " + e.why }

// value is a member as text: a text member as it is, a number as its digits, "nil" where it has none.
func (e causeException) value(f reflect.Value) (string, bool) {
	switch {
	case f.Kind() == reflect.String:
		return f.String(), true
	case f.Kind() == reflect.Pointer && f.Type().Elem().Kind() == reflect.Int:
		if f.IsNil() {
			return "nil", true
		}
		return fmt.Sprint(f.Elem().Int()), true
	case f.Type() == reflect.TypeOf((*time.Time)(nil)):
		if f.IsNil() {
			return "nil", true
		}
		return f.Interface().(*time.Time).UTC().Format(time.RFC3339), true
	}
	return "", false
}

// apply puts the writer's value where the reader's is, after it checked the reader's is the one the exception names.
func (e causeException) apply(t *testing.T, name string, c *store.TargetCause) {
	t.Helper()
	f := reflect.ValueOf(c).Elem().FieldByName(e.member)
	if !f.IsValid() {
		t.Errorf("%s: %s is no member of the cause", name, e.member)
		return
	}
	got, ok := e.value(f)
	if !ok {
		t.Errorf("%s: %s is neither a text nor a number", name, e.member)
		return
	}
	if got != e.reader {
		t.Errorf("%s: the reader reads %s %q, the exception says %q", name, e.member, got, e.reader)
	}
	switch {
	case f.Kind() == reflect.String:
		f.SetString(e.writer)
	case e.writer == "nil":
		f.SetZero()
	case f.Type() == reflect.TypeOf((*time.Time)(nil)):
		at, err := time.Parse(time.RFC3339, e.writer)
		if err != nil {
			t.Errorf("%s: %q is no moment", name, e.writer)
			return
		}
		f.Set(reflect.ValueOf(&at))
	default:
		n, err := strconv.Atoi(e.writer)
		if err != nil {
			t.Errorf("%s: %q is no number", name, e.writer)
			return
		}
		f.Set(reflect.ValueOf(&n))
	}
}

// The exceptions, by case. Each reads: the member, why, what the reader reads of the sentence, what the writer gives.
var causeExceptions = map[string][]causeException{
	"the definition source backs off": {{
		member: "UntilAt", reader: "nil", writer: "2026-12-20T14:30:00Z",
		why: "the sentence says the time of day only; the writer gives the moment",
	}},
	// the guard where no path is set measured nothing: it names no place, as the reader does not
	"the guard: unreadable":                               {guardPlace(store.VolumeDownloads)},
	"the guard: below the floor":                          {guardPlace(store.VolumeDownloads)},
	"the guard: below the floor, a replacement":           {guardPlace(store.VolumeDownloads)},
	"the guard: no room":                                  {guardPlace(store.VolumeDownloads)},
	"the guard: no room, a replacement":                   {guardPlace(store.VolumeDownloads)},
	"the guard: below the floor, the client's own folder": {guardPlace(store.VolumeClientFolder)},
	"the guard: no room, the client's own folder":         {guardPlace(store.VolumeClientFolder)},
	"the guard: below the floor, the library's storage":   {guardPlace(store.VolumeLibrary)},
	"the guard: no room, the library's storage":           {guardPlace(store.VolumeLibrary)},
	"a named client that is turned off": {
		{member: "Code", reader: string(store.CauseGrabFailed), writer: string(store.CauseClientDisabled),
			why: "the sentence of a client turned off has no rule of its own in the reader; the writer knows the reason"},
		{member: "Text", reader: "download client client-a is disabled", writer: "",
			why: "the writer gives the client's name as its own value, not the sentence as text"},
		{member: "Client", reader: "", writer: "client-a", why: "the client the writer knows"},
	},
	"a named client that does not take the protocol": {
		{member: "Code", reader: string(store.CauseGrabFailed), writer: string(store.CauseClientNotHandling),
			why: "the sentence of a client that does not take the protocol has no rule of its own in the reader; the writer knows the reason"},
		{member: "Text", reader: "download client client-a does not handle torrent", writer: "",
			why: "the writer gives the client's name and the protocol as values, not the sentence as text"},
		{member: "Client", reader: "", writer: "client-a", why: "the client the writer knows"},
		{member: "Protocol", reader: "", writer: "torrent", why: "the protocol the writer knows"},
	},
	"a release whose name holds the sentence's own words": {{
		member: "Release", reader: "Odd", writer: "Odd names no episode or season of Name",
		why: "the reader splits the release's name at the first of the sentence's own words; the writer gives the name whole",
	}},
	"a text that ends in the cut mark: the gateway's body": {{
		member: "Text", reader: "bad", writer: "bad…",
		why: "a sentence the clip cut ends in the cut mark, which the reader takes off; the writer's text is whole",
	}},
	"a text that ends in the cut mark: the volume's error": {{
		member: "Text", reader: "bad", writer: "bad…",
		why: "the reader takes a final cut mark off; the writer's text is whole",
	}},
	"a text that ends in the cut mark: a reason with no code": {{
		member: "Text", reader: "x", writer: "x…",
		why: "the reader takes a final cut mark off; the writer's text is whole",
	}},
	"a body that ends in the words of the wrapper": {
		{member: "Outcome", reader: store.OutcomeReleaseBlocked, writer: "",
			why: "the body ends in the words the sentence says for a release that is blocked: the reader takes them for the wrapper's; the gateway refused for its configuration, which blocks no release"},
		{member: "Text", reader: "x", writer: "x; that release is blocked for it",
			why: "the reader cuts the body at the wrapper's words; the writer's text is whole"},
	},
	"a read's text that holds another rule's words": {
		{member: "Code", reader: string(store.CauseNamesNoEpisode), writer: string(store.CauseReleaseUnreadable),
			why: "the read's text holds the words of the rule for a release that names no episode, which the reader tries first"},
		{member: "Release", reader: "reading the release: x", writer: "",
			why: "the reader takes the words before the rule's as the release's name; the writer has none"},
		{member: "Text", reader: "", writer: "x names no episode or season of y",
			why: "the writer gives the read's text as the other system's text"},
	},
	"a release's name with the words of a rule": {{
		member: "Release", reader: "A", writer: "A holds no episode acquire tracks of B",
		why: "the reader splits the release's name at the first of the sentence's own words; the writer gives the name whole",
	}},
	"a title that is empty": {
		{member: "Code", reader: string(store.CauseGrabFailed), writer: string(store.CauseNoTarget),
			why: "the sentence of a title with no name does not start as the rule for no target reads it"},
		{member: "Text", reader: " has no target to grab for", writer: "",
			why: "the reader keeps the sentence as the other system's text; the cause for no target has none"},
	},
	"a title with a line break": {
		{member: "Code", reader: string(store.CauseGrabFailed), writer: string(store.CauseNoTarget),
			why: "the rule for no target reads one line: a title with a line break does not match it"},
		{member: "Text", reader: "A\nB has no target to grab for", writer: "",
			why: "the reader keeps the sentence as the other system's text; the cause for no target has none"},
	},
	"a source's name with a line break": {
		{member: "Code", reader: string(store.CauseGrabFailed), writer: string(store.CauseSourceLimitReached),
			why: "the rule for a source's limit reads one line: a name with a line break does not match it"},
		{member: "Text", reader: "S\nrc has used its 3 release downloads for today: daily release download limit reached", writer: "",
			why: "the reader keeps the sentence as the other system's text; the cause for a source's limit has none"},
		{member: "Source", reader: "", writer: "S\nrc", why: "the name the writer knows"},
		{member: "Limit", reader: "nil", writer: "3", why: "the limit the writer knows"},
	},
}

// guardPlace is the exception of a storage guard's refusal: its sentence does not say which kind of place was measured.
func guardPlace(writer string) causeException {
	return causeException{member: "Volume", reader: "", writer: writer,
		why: "the sentence of the storage guard does not say which place it measured; the writer gives the kind of place"}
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
