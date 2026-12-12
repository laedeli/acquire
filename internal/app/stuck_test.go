package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// laedeli/acquire#28: a torrent that gets no metadata for an hour is said
// to be stuck in the console's downloads, with what an admin can do; one
// that fetches it for less, one that has it, and an ended one are not.
func TestADownloadWithoutMetadataIsSaidToBeStuck(t *testing.T) {
	r := newNoticeRig(t)
	ctx := context.Background()
	for _, d := range []store.Download{
		{Adapter: "qbittorrent", ClientJobID: "dlg-stuck", State: "downloading", NativeState: "metaDL"},
		{Adapter: "qbittorrent", ClientJobID: "dlg-new", State: "downloading", NativeState: "metaDL"},
		{Adapter: "qbittorrent", ClientJobID: "dlg-going", State: "downloading", NativeState: "downloading", BytesDone: 5},
	} {
		if _, err := r.st.UpsertDownload(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	appSQL(t, `UPDATE downloads SET started_at = now() - interval '3 hours 10 minutes' WHERE client_job_id IN ('dlg-stuck', 'dlg-going')`)
	r.now = time.Now()
	list, err := r.svc.Downloads(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, d := range list {
		got[d.ClientJobID] = d.Error
	}
	if why := got["dlg-stuck"]; !strings.HasPrefix(why, "stuck: no metadata after 3 hours") || !strings.Contains(why, "cancel it here") {
		t.Errorf("the stuck download says %q", why)
	}
	if got["dlg-new"] != "" || got["dlg-going"] != "" {
		t.Errorf("not stuck, and said so: %v", got)
	}
	if why := stuckWithoutMetadata(store.Download{State: "failed", NativeState: "metaDL", StartedAt: time.Now().Add(-5 * time.Hour)}, time.Now()); why != "" {
		t.Errorf("an ended download: %q", why)
	}
}
