// Package arrivals copies finished downloads into the library's arrivals.
//
// The download clients the chart runs work on a volume of their own; the
// catalog takes files from its arrivals on the media storage only. So a
// finished download is copied there before it is handed over — gently, since
// that storage serves playback: one file at a time, in one sequential pass,
// into a temporary name beside the target (a dot name, which the arrivals scan
// passes over), synced to disk, checked, and only then renamed into place in
// one step. A copy that fails leaves nothing behind but the source, which is
// never touched; one killed outright leaves its temporary file, which
// RemoveLeftovers takes away once it is clearly abandoned.
//
// The copy is synced every syncEvery bytes on its way, not only at its end:
// written to network storage, the pages a copy has not yet written count
// against the memory of the container that writes them, and a file of
// several gigabytes copied while the storage is busy would otherwise pile
// them up until the container is killed for memory. Each sync runs beside
// the write, not in its way (CopyWith).
package arrivals

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// syncEvery is how many bytes a copy writes between two syncs: what it may
// leave unwritten in memory, twice over at the most (CopyWith) — 64 MiB, as
// much as a copy left before the syncs ran beside the write, in a container
// of 256 MiB. A variable for the tests.
var syncEvery int64 = 32 << 20

const (
	// chunk is what one read and one write move, and buffers how many chunks
	// the read is ahead of the write at the most.
	chunk   = 2 << 20
	buffers = 2
	// sample is how much of each end of a file the check hashes.
	sample = 1 << 20
	// FileMode and DirMode are what the platform's writers of the share create
	// (umask 0002: the group writes too).
	FileMode os.FileMode = 0o664
	DirMode  os.FileMode = 0o775
)

// Stats is what a copy took: the bytes it copied, the time it wrote them —
// reading and writing at once —, the part of that it waited for the storage
// to take what was written (the syncs), and the time the check took.
type Stats struct {
	Bytes int64
	Copy  time.Duration
	Sync  time.Duration
	Check time.Duration
}

// Add is s with o's bytes and times added: what copying both files took.
func (s Stats) Add(o Stats) Stats {
	return Stats{Bytes: s.Bytes + o.Bytes, Copy: s.Copy + o.Copy, Sync: s.Sync + o.Sync, Check: s.Check + o.Check}
}

// How what a copy wrote is synced and its file closed; the tests put a storage
// that fails, or does not answer, in their place.
var (
	syncFile  = (*os.File).Sync
	closeFile = (*os.File).Close
)

// Progress is told how far a copy is: the bytes copied of the file's size,
// every progressEvery bytes and once at the end.
type Progress func(copied, size int64)

// progressEvery is how often a copy tells its Progress. A variable for the
// tests.
var progressEvery int64 = 64 << 20

// Copy copies the file src to dst (whose folder it makes) and returns once the
// copy is in place (CopyWith).
func Copy(ctx context.Context, src, dst string) error {
	_, err := CopyWith(ctx, src, dst, nil)
	return err
}

// CopyWith copies the file src to dst (whose folder it makes) and returns
// once the copy is in place, with what it took: written through a temporary
// name in one sequential pass, synced, verified against the source (Verify),
// renamed onto dst and the folder synced. An existing dst is replaced. On any
// failure the temporary file is removed and dst is left as it was. progress,
// if not nil, is told how far it is.
//
// The read of the source runs ahead of the write, buffers chunks at the
// most, so the two disks work at once. A sync runs beside the write once
// syncEvery bytes are unsynced, and the write waits for it only when another
// syncEvery bytes are written meanwhile: what is left unwritten in memory
// stays under twice syncEvery, and the write goes on while the storage takes
// what came before.
func CopyWith(ctx context.Context, src, dst string, progress Progress) (Stats, error) {
	var st Stats
	in, err := os.Open(src)
	if err != nil {
		return st, err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return st, err
	}
	if !info.Mode().IsRegular() {
		return st, fmt.Errorf("%s is no regular file", src)
	}
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, DirMode); err != nil {
		return st, err
	}
	tmp := filepath.Join(dir, "."+filepath.Base(dst)+"."+token()+".copying")
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, FileMode)
	if err != nil {
		return st, err
	}
	done := false
	defer func() {
		if !done {
			out.Close()
			os.Remove(tmp)
		}
	}()
	start := time.Now()
	if err := pump(ctx, in, out, info.Size(), progress, &st); err != nil {
		return st, err
	}
	// A network storage may say only here that a write did not get there.
	if err := closeFile(out); err != nil {
		return st, err
	}
	st.Copy = time.Since(start)
	if err := os.Chmod(tmp, FileMode); err != nil {
		return st, err
	}
	checked := time.Now()
	if err := Verify(src, tmp); err != nil {
		return st, err
	}
	st.Check = time.Since(checked)
	if err := os.Rename(tmp, dst); err != nil {
		return st, err
	}
	done = true
	return st, syncDir(dir)
}

// pump writes in to out as CopyWith says, synced at its end, counting into st.
func pump(ctx context.Context, in io.Reader, out *os.File, size int64, progress Progress, st *Stats) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type block struct {
		buf []byte
		n   int
		err error
	}
	free := make(chan []byte, buffers)
	for range buffers {
		free <- make([]byte, chunk)
	}
	full := make(chan block, buffers)
	go func() {
		defer close(full)
		for {
			var buf []byte
			select {
			case buf = <-free:
			case <-ctx.Done():
				return
			}
			n, err := io.ReadFull(in, buf)
			if errors.Is(err, io.ErrUnexpectedEOF) {
				err = io.EOF
			}
			select {
			case full <- block{buf: buf, n: n, err: err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	var written, synced, told int64
	var syncing chan error // the sync running beside the write, if any
	var syncTo int64       // what it syncs up to
	wait := func() error {
		if syncing == nil {
			return nil
		}
		t := time.Now()
		err := <-syncing
		st.Sync += time.Since(t)
		syncing = nil
		if err == nil {
			synced = syncTo
		}
		return err
	}
	for b := range full {
		if err := ctx.Err(); err != nil {
			return err
		}
		if b.n > 0 {
			if _, err := out.Write(b.buf[:b.n]); err != nil {
				return err
			}
			written += int64(b.n)
			st.Bytes = written
		}
		free <- b.buf
		if progress != nil && written-told >= progressEvery {
			progress(written, size)
			told = written
		}
		if written-synced >= 2*syncEvery {
			if err := wait(); err != nil {
				return err
			}
		}
		if syncing == nil && written-synced >= syncEvery {
			syncing, syncTo = make(chan error, 1), written
			go func(c chan error) { c <- syncFile(out) }(syncing)
		}
		if errors.Is(b.err, io.EOF) {
			break
		}
		if b.err != nil {
			_ = wait()
			return b.err
		}
	}
	if err := wait(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	t := time.Now()
	if err := syncFile(out); err != nil {
		return err
	}
	st.Sync += time.Since(t)
	if progress != nil {
		progress(written, size)
	}
	return nil
}

// Verify checks that dst holds what src holds, cheaply on any size: the same
// length, and the same SHA-256 over the first and the last MiB.
func Verify(src, dst string) error {
	a, err := fingerprint(src)
	if err != nil {
		return err
	}
	b, err := fingerprint(dst)
	if err != nil {
		return err
	}
	if a.size != b.size {
		return fmt.Errorf("the copy of %s holds %d bytes, the download %d", filepath.Base(src), b.size, a.size)
	}
	if !bytes.Equal(a.sum, b.sum) {
		return fmt.Errorf("the copy of %s differs from the download", filepath.Base(src))
	}
	return nil
}

// Same reports whether two files hold the same as far as Verify looks: one
// size, and one hash over the first and the last MiB. An error says that one
// of them could not be read.
func Same(a, b string) (bool, error) {
	x, err := fingerprint(a)
	if err != nil {
		return false, err
	}
	y, err := fingerprint(b)
	if err != nil {
		return false, err
	}
	return x.size == y.size && bytes.Equal(x.sum, y.sum), nil
}

// Readable reads the first and the last MiB of a file and says what kept it
// from it.
func Readable(path string) error {
	_, err := fingerprint(path)
	return err
}

type print struct {
	size int64
	sum  []byte
}

func fingerprint(path string) (print, error) {
	f, err := os.Open(path)
	if err != nil {
		return print{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return print{}, err
	}
	h := sha256.New()
	head := min(info.Size(), sample)
	if _, err := io.CopyN(h, f, head); err != nil {
		return print{}, err
	}
	if tail := min(info.Size()-head, sample); tail > 0 {
		if _, err := f.Seek(info.Size()-tail, io.SeekStart); err != nil {
			return print{}, err
		}
		if _, err := io.CopyN(h, f, tail); err != nil {
			return print{}, err
		}
	}
	return print{size: info.Size(), sum: h.Sum(nil)}, nil
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// leftoverRE is the name of a copy's temporary file: a dot, the target's
// name, the copy's token and .copying (Copy).
var leftoverRE = regexp.MustCompile(`^\..+\.[0-9a-f]{12}\.copying$`)

// RemoveLeftovers removes, under root, the temporary files of copies that
// were killed before they could clean up (Copy's own failures remove theirs):
// files named as Copy names them and not written for longer than olderThan,
// as a copy that still runs writes its file all the time. It answers the
// paths it removed and the bytes they held; a root that does not exist holds
// none.
func RemoveLeftovers(root string, olderThan time.Duration, now time.Time) ([]string, int64, error) {
	return RemoveLeftoversIf(root, olderThan, now, nil)
}

// RemoveLeftoversIf is RemoveLeftovers that asks may, where it is given, right
// before each removal, and ends at the first no: a storage that went away
// meanwhile is left as it is.
func RemoveLeftoversIf(root string, olderThan time.Duration, now time.Time, may func() error) ([]string, int64, error) {
	var removed []string
	var bytes int64
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if path == root && errors.Is(err, os.ErrNotExist) {
				return filepath.SkipAll
			}
			return err
		}
		if d.IsDir() || !leftoverRE.MatchString(d.Name()) {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) < olderThan {
			return nil
		}
		if may != nil {
			if err := may(); err != nil {
				return err
			}
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		removed = append(removed, path)
		bytes += info.Size()
		return nil
	})
	return removed, bytes, err
}

func token() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// subtitleExts and langSuffix are the catalog's: a subtitle file named as its
// video, a language between maybe, is the video's sidecar.
var (
	subtitleExts = map[string]bool{".srt": true, ".vtt": true, ".ass": true, ".ssa": true}
	langSuffix   = regexp.MustCompile(`\.([a-zA-Z]{2,3}(?:[-_][a-zA-Z]{2,4})?)$`)
)

// Sidecars lists the subtitle files beside video that the catalog pairs with
// it: in its folder, named as the video (Film.srt, Film.en.srt beside
// Film.mkv), letter case aside. A folder that can't be read is an error, not a
// video without subtitles; one that is not there has none.
func Sidecars(video string) ([]string, error) {
	dir := filepath.Dir(video)
	stem := strings.TrimSuffix(filepath.Base(video), filepath.Ext(video))
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if e.IsDir() || !subtitleExts[ext] {
			continue
		}
		base := strings.TrimSuffix(name, filepath.Ext(name))
		if m := langSuffix.FindStringIndex(base); m != nil && strings.EqualFold(base[:m[0]], stem) {
			base = base[:m[0]]
		}
		if strings.EqualFold(base, stem) {
			out = append(out, filepath.Join(dir, name))
		}
	}
	return out, nil
}
