package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/store"
)

// The reader of a grab not made (store.ClassifyTarget) is tied to its writers:
// each case builds the REAL error a writer returns, makes the stored sentence
// with notGrabbedDetail, and reads it back.
//
// Tied here: linkRefused, sourceRefusedFile (a status that is the source's own
// and one that is the release's), fileTooLarge (the .torrent form of fetchRelease),
// awaitsApproval, notMonitored, overRuleLimit, namesNoEpisode, waitingForSlot (the
// reservation's form), noClient (no client enabled, none for a protocol),
// volumeUnreadable, noRoom, belowReserve (the downloads volume's forms and the
// storage guard's, with and without a replacement), grabFailed (an error of the
// standard library).
//
// NOT tied, because the writer needs a database or a definition source to run:
// linkInvalid (the policy refuses an address that is no URL first), noTarget,
// wrongEpisode, noTrackedEpisode (covering reads the title's targets), waitingForSlot
// (the count's form) and slotsUnknown (slotsFull reads the downloads), noClient with a
// named client (resolveClient reads the client), sourceLimitReached (spendGrab reads the
// source), sourceRemoved (fetchFrom reads the source's definition), and the fileTooLarge
// form of an NZB.
func TestTheReaderOfAGrabNotMadeReadsItsWriters(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/huge-torrent":
			_, _ = w.Write([]byte("d8:announce"))
			_, _ = w.Write(make([]byte, maxTorrentBytes))
		case "/gone":
			http.NotFound(w, r)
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
	_, noClientErr :=chooseClient(nil, "usenet", "")
	volumeErr := func(s *Service, size int64, protocol string) error {
		return s.admitDownloadsVolume(managed, size, protocol)
	}
	_, _, openedErr :=(&Service{}).covering(ctx, store.Title{Kind: "series", Title: "Example Show"}, store.Target{}, "Example.Show.2020-GRP")

	for _, c := range []struct {
		name string
		err  error
		want store.TargetCause // without the outcome
		out  string
	}{
		{"the link refused", refusedErr,
			store.TargetCause{Code: store.CauseLinkRefused, Text: strings.TrimPrefix(refusedErr.Error(), "release link refused: ")}, store.OutcomeReleaseBlocked},
		{"the source's answer that is the release's", fetch(srv.URL+"/gone", "usenet"),
			store.TargetCause{Code: store.CauseSourceRefusedFile, HTTPStatus: causeInt(404)}, store.OutcomeReleaseBlocked},
		{"the source's answer that is the source's", fetch(srv.URL+"/busy", "usenet"),
			store.TargetCause{Code: store.CauseSourceRefusedFile, HTTPStatus: causeInt(503)}, store.OutcomeSearchedLater},
		{"a .torrent file too large", fetch(srv.URL+"/huge-torrent", "torrent"),
			store.TargetCause{Code: store.CauseFileTooLarge, SizeLimit: fmt.Sprintf("%d MiB", maxTorrentBytes>>20)}, store.OutcomeReleaseBlocked},
		{"the request awaits approval", errAwaitsApproval, store.TargetCause{Code: store.CauseAwaitsApproval}, ""},
		{"the title is not monitored", errNotWantedNow, store.TargetCause{Code: store.CauseNotMonitored}, ""},
		{"over the rule's limits", errOverRule, store.TargetCause{Code: store.CauseOverRuleLimit}, ""},
		{"a release that names no episode", openedErr,
			store.TargetCause{Code: store.CauseNamesNoEpisode, Release: "Example.Show.2020-GRP"}, ""},
		{"the reservation's cap", atCapacity{msg: "refusing grab: " + (&store.AtCapacityError{InFlight: 3, Max: 3}).Error()},
			store.TargetCause{Code: store.CauseWaitingForSlot, Downloads: causeInt(3), DownloadLimit: causeInt(3)}, ""},
		{"no client enabled", errNoClient(""), store.TargetCause{Code: store.CauseNoClient}, ""},
		{"no client for a protocol", noClientErr, store.TargetCause{Code: store.CauseNoClient, Protocol: "usenet"}, ""},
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
		{"an error nothing says", context.Canceled, store.TargetCause{Code: store.CauseGrabFailed, Text: "context canceled"}, ""},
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
	}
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
