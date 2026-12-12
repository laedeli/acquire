package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// laedeli/acquire#26: an import of a file of several GB records what each
// step took — the copy, the part of it spent waiting for the storage, the
// check, the hand-over —, and how far the copy is, in bytes copied of the
// bytes in all. -short copies 64 MiB instead.
func TestAnImportRecordsWhatEachStepTook(t *testing.T) {
	size := int64(3 << 30)
	if testing.Short() {
		size = 64 << 20
	}
	rig := newImportRig(t)
	ctx := context.Background()
	video := filepath.Join(rig.downloads, "nzbget", "complete", "acquire", "Sintel.2010", "Sintel.2010.mkv")
	if err := os.MkdirAll(filepath.Dir(video), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(video)
	if err != nil {
		t.Fatal(err)
	}
	block := make([]byte, 8<<20)
	for i := range block {
		block[i] = byte(i*31 + i/4096)
	}
	for written := int64(0); written < size; written += int64(len(block)) {
		block[0], block[1] = byte(written>>20), byte(written>>28)
		if _, err := f.Write(block[:min(int64(len(block)), size-written)]); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	w := rig.finished(t, "nzbget", "77", map[string]string{"acquire/Sintel.2010/Sintel.2010.en.srt": "1\n00:00:01,000 --> 00:00:02,000\nhi\n"},
		"acquire/Sintel.2010")

	start := time.Now()
	rig.svc.importNext(ctx)
	took := time.Since(start)
	im := rig.importOf(t, "nzbget", "77")
	if im.State != store.ImportDone && im.State != store.ImportImported {
		t.Fatalf("the import: %+v (%s)", im, rig.wanted(t, w.ID).Detail)
	}
	srt := int64(len("1\n00:00:01,000 --> 00:00:02,000\nhi\n"))
	if im.BytesTotal != size+srt || im.BytesCopied != im.BytesTotal {
		t.Errorf("bytes: %d copied of %d, want %d", im.BytesCopied, im.BytesTotal, size+srt)
	}
	s := im.Steps
	if s.Copy == nil || s.Sync == nil || s.Check == nil || s.HandOver == nil || s.Release == nil || *s.Copy <= 0 || *s.Sync > *s.Copy {
		t.Fatalf("the steps: %+v", s)
	}
	t.Logf("%d MiB in %s: copy %s (%.0f MB/s; waiting for the storage %s), check %s, hand-over %s, release %s",
		size>>20, took.Round(time.Millisecond), s.Copy.Round(time.Millisecond), float64(size)/s.Copy.Seconds()/1e6,
		s.Sync.Round(time.Millisecond), s.Check.Round(time.Millisecond), s.HandOver.Round(time.Millisecond), s.Release.Round(time.Millisecond))
	if info, err := os.Stat(im.Arrival); err != nil || info.Size() != size {
		t.Errorf("the copy: %v %v", info, err)
	}
}
