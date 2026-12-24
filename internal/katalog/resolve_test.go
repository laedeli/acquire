package katalog

import (
	"os"
	"path/filepath"
	"testing"
)

// TestResolveVideoDir: the largest video file in a download folder wins (skips a
// small sample), and non-video files are ignored.
func TestResolveVideoDir(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, size int) string {
		p := filepath.Join(dir, name)
		_ = os.WriteFile(p, make([]byte, size), 0o644)
		return p
	}
	write("readme.txt", 10)
	write("sample.mkv", 100)
	big := write("feature.mkv", 5000)

	if got, err := ResolveVideo([]string{dir}); got != big || err != nil {
		t.Errorf("ResolveVideo dir = %q %v, want %q", got, err, big)
	}
}

// TestResolveVideoFile: a direct video file path is returned as-is.
func TestResolveVideoFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "movie.mp4")
	_ = os.WriteFile(p, []byte("x"), 0o644)
	if got, err := ResolveVideo([]string{p}); got != p || err != nil {
		t.Errorf("ResolveVideo file = %q %v, want %q", got, err, p)
	}
	// A non-existent, non-video path yields "".
	if got, err := ResolveVideo([]string{filepath.Join(dir, "notes.txt")}); got != "" || err != nil {
		t.Errorf("expected empty for non-video, got %q %v", got, err)
	}
}

// A folder of samples or extras that can't be read is left out beside a film,
// and only there: with nothing else found, or a sample alone, the film may lie
// in it, and in a download that is itself named so.
func TestResolveVideoLeavesUnreadExtrasOut(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	for _, c := range []struct {
		beside string
		left   bool
	}{{"Film.mkv", true}, {"film-sample.mkv", false}, {"notes.txt", false}} {
		dir := t.TempDir()
		extras := filepath.Join(dir, "Extras")
		if err := os.MkdirAll(extras, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, c.beside), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(extras, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(extras, 0o755) })
		if got, err := ResolveVideo([]string{dir}); (err == nil) != c.left || (c.left && filepath.Base(got) != c.beside) {
			t.Errorf("beside %s: %q %v", c.beside, got, err)
		}
		if left, unread := WalkFiles(extras, func(string, int64) {}); left != nil || unread == nil {
			t.Errorf("a download named so: %v %v", left, unread)
		}
	}
}

// A file whose size can't be read, in a folder that may be listed and not
// entered, is an error, of the kind its folder's own would be.
func TestWalkFilesSaysWhichFileItCouldNotSee(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	for _, name := range []string{"Second", "Sample"} {
		dir := t.TempDir()
		folder := filepath.Join(dir, name)
		if err := os.Mkdir(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "a.mkv"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(folder, 0o444); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })
		seen := 0
		extras, unread := WalkFiles(dir, func(string, int64) { seen++ })
		if seen != 0 || (extras != nil) != (name == "Sample") || (unread != nil) != (name == "Second") {
			t.Errorf("%s: saw %d, %v, %v", name, seen, extras, unread)
		}
	}
}

// The largest file is not known while a part of the download can't be read,
// whether that is a folder in it or the folder itself.
func TestResolveVideoOfWhatCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := t.TempDir()
	closed := filepath.Join(dir, "closed")
	for _, d := range []string{closed, filepath.Join(closed, "in")} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "sample.mkv"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(closed, 0o755) }()
	for name, path := range map[string]string{"a folder in it": dir, "the folder itself": filepath.Join(closed, "in")} {
		if got, err := ResolveVideo([]string{path}); err == nil {
			t.Errorf("%s: %q", name, got)
		}
	}
	// A video the client names is left to the hand-over to try: the catalog may read it.
	if got, err := ResolveVideo([]string{filepath.Join(closed, "movie.mkv")}); got == "" || err != nil {
		t.Errorf("a file named: %q %v", got, err)
	}
}
