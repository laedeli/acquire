package app

import (
	"context"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// The place a storage refusal names is the place the guard measured: the client's own folder
// where it has one, the deployment's downloads root where it has not, the library's storage
// for a client the deployment runs; where no path is set nothing was measured and none is named.
func TestAStorageRefusalNamesThePlaceItMeasured(t *testing.T) {
	const gb = int64(1) << 30
	low := func(downloads, arrivals string) *Service {
		s := &Service{freeSpace: func(string) (int64, error) { return gb, nil }}
		s.cfg.DownloadsRoot, s.cfg.ArrivalsRoot = downloads, arrivals
		return s
	}
	for _, c := range []struct {
		name   string
		s      *Service
		client store.DownloadClient
		want   string
	}{
		{"a client with a folder of its own", low("/media", ""), store.DownloadClient{ID: "a", LocalPath: "/clients/a"}, store.VolumeClientFolder},
		{"a client with a folder of its own, and a downloads root", low("/media", "/arrivals"), store.DownloadClient{ID: "a", LocalPath: "/clients/a"}, store.VolumeClientFolder},
		{"a client with none: the downloads root", low("/media", ""), store.DownloadClient{ID: "a"}, store.VolumeDownloads},
		{"a client the deployment runs: the library's storage", low("/media", "/arrivals"), store.DownloadClient{ID: "a", Managed: true, LocalPath: "/clients/a"}, store.VolumeLibrary},
		{"no path set", low("", ""), store.DownloadClient{ID: "a"}, ""},
	} {
		err := c.s.admitGrab(context.Background(), c.client, 1, "usenet", false)
		cause, ok := causeOfErr(err)
		if err == nil || !ok || cause.Volume != c.want {
			t.Errorf("%s: the refusal %v names the place %q (%v), want %q", c.name, err, cause.Volume, ok, c.want)
		}
	}
}

// A source that backs off gives the moment in UTC, whatever zone the time it was given is in.
func TestABackOffGivesItsMomentInUTC(t *testing.T) {
	zone := time.FixedZone("east", 2*60*60)
	until := time.Date(2026, 12, 20, 16, 30, 0, 0, zone)
	cause, ok := causeOfErr(backingOffErr(until))
	if !ok || cause.UntilAt == nil {
		t.Fatalf("no moment: %+v", cause)
	}
	want := time.Date(2026, 12, 20, 14, 30, 0, 0, time.UTC)
	if !cause.UntilAt.Equal(want) || cause.UntilAt.Location() != time.UTC || cause.Until != "14:30 UTC" {
		t.Errorf("the moment is %v (%v), the time of day %q, want %v in UTC and 14:30 UTC", cause.UntilAt, cause.UntilAt.Location(), cause.Until, want)
	}
}
