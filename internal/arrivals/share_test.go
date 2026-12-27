package arrivals

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A network storage may say only at the sync or at the close that a write did
// not get there: either one fails the copy, and nothing of it is left.
func TestASyncOrCloseThatFailsPutsNothingInPlace(t *testing.T) {
	gone := errors.New("the server did not keep it")
	for name, breaks := range map[string]func(){
		"fsync": func() { syncFile = func(*os.File) error { return gone } },
		"close": func() {
			closeFile = func(f *os.File) error {
				_ = f.Close()
				return gone
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			sync, closing := syncFile, closeFile
			defer func() { syncFile, closeFile = sync, closing }()
			breaks()
			src := filepath.Join(t.TempDir(), "Film.mkv")
			write(t, src, []byte("the film"))
			dir := t.TempDir()
			if err := Copy(context.Background(), src, filepath.Join(dir, "Film.mkv")); !errors.Is(err, gone) {
				t.Fatalf("the copy: %v", err)
			}
			if got := entries(t, dir); len(got) != 0 {
				t.Errorf("left behind: %v", got)
			}
		})
	}
}

// While the storage does not answer a sync, the file is not under its name: it
// gets it once what was written is known to be there.
func TestNoNameBeforeTheSyncAnswers(t *testing.T) {
	sync := syncFile
	defer func() { syncFile = sync }()
	asked, answer := make(chan struct{}), make(chan struct{})
	syncFile = func(f *os.File) error {
		close(asked)
		<-answer
		return f.Sync()
	}
	src := filepath.Join(t.TempDir(), "Film.mkv")
	write(t, src, []byte("the film"))
	dst := filepath.Join(t.TempDir(), "Film.mkv")
	done := make(chan error, 1)
	go func() { done <- Copy(context.Background(), src, dst) }()
	<-asked
	select {
	case err := <-done:
		t.Fatalf("done while the sync hangs: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := os.Lstat(dst); err == nil {
		t.Error("in place before the sync answered")
	}
	close(answer)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "the film" {
		t.Errorf("the copy holds %q", b)
	}
}

// A sweep that may no longer remove leaves the rest where it is.
func TestRemoveLeftoversAsksBeforeEachRemoval(t *testing.T) {
	root := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	var files []string
	for _, n := range []string{".a.mkv.0123456789ab.copying", ".b.mkv.0123456789ab.copying"} {
		p := filepath.Join(root, n)
		write(t, p, []byte("half"))
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
		files = append(files, p)
	}
	away, asked := errors.New("away"), 0
	removed, _, err := RemoveLeftoversIf(root, time.Hour, time.Now(), func() error {
		if asked++; asked > 1 {
			return away
		}
		return nil
	})
	if !errors.Is(err, away) || len(removed) != 1 || removed[0] != files[0] {
		t.Fatalf("removed %v, %v", removed, err)
	}
	if _, err := os.Lstat(files[1]); err != nil {
		t.Errorf("removed all the same: %v", err)
	}
}
