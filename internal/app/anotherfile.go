package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"

	"golang.org/x/text/unicode/norm"

	"github.com/laedeli/acquire/internal/arrivals"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// Whether the library plays another file.
//
// A 409 names the item that holds what was handed over. That item may be the
// title of the very file handed over: a scan found the file first and made a
// title of its name. The file deleted then, or the download released, would
// be the one the library plays. So a copy is deleted, and a download
// released, for a 409 only once acquire has seen for itself that the item
// plays another file, and that this file is there and can be read: it asks
// katalog-api what the item is played from (katalog.Playback) and compares the
// files. Anything it can't see — the catalog not answering, a path that is not
// there as acquire sees the storage, two files that may be one — is no such
// sight.

// errSameFile: the library plays the item from the file handed over, or from
// a file of its download.
var errSameFile = errors.New("the library plays this very file")

// errSameContents: the library plays the item from a file of the same size and
// with the same ends as one of ours: a copy of it, or the same one seen through
// another mount.
var errSameContents = errors.New("they hold the same")

// librarysFileSaid is how a refusal's sentence says what the look at the
// library's file came to (playsAnotherFile): the same file, or not checked.
func librarysFileSaid(doubt error) string {
	return store.LibraryFileSaid(errors.Is(doubt, errSameFile) || errors.Is(doubt, errSameContents))
}

// playsAnotherFile is nil once it is certain that the library plays the item
// from a file that is there, and that is neither the one handed over nor any
// file of the download — its reported paths, and all that lies in a folder of
// them, samples and extras too. Otherwise it says why it is not certain:
// errSameFile when it is one of them, errSameContents when it holds what one of
// them holds.
//
// The catalog is asked twice, before the files are looked at and after: only
// the same answer both times counts. What is deleted for it is deleted next.
func (s *Service) playsAnotherFile(ctx context.Context, itemID, handed string, download []string) error {
	if itemID == "" {
		return errors.New("the catalog names no item that holds it")
	}
	if s.kc == nil {
		return errors.New("there is no catalog to ask")
	}
	p, err := s.kc.Playback(ctx, itemID, s.byNames()...)
	if err != nil {
		return fmt.Errorf("what item %s is played from is not known: %w", itemID, err)
	}
	own, err := s.played(p)
	if err != nil {
		return fmt.Errorf("item %s: its file can't be looked at here: %w", itemID, err)
	}
	look := func() error {
		open, err := s.opened(p)
		if err != nil {
			return fmt.Errorf("its file can't be seen: %w", err)
		}
		return playsNoneOf(ctx, open, handed, download)
	}
	if root := s.playsFrom(own); root != "" {
		// Its file lies on a further storage, which may not answer: read with
		// a time limit, the worker's loop going on.
		leaveLoop(ctx)
		if err := s.markSeen(root); err != nil {
			return fmt.Errorf("item %s: the storage of its file is away: %w", itemID, err)
		}
		if err := s.storages.call("read "+root, s.storages.times.compare, look); err != nil {
			return fmt.Errorf("item %s: %w", itemID, err)
		}
	} else if err := look(); err != nil {
		return fmt.Errorf("item %s: %w", itemID, err)
	}
	again, err := s.kc.Playback(ctx, itemID, s.byNames()...)
	if err != nil {
		return fmt.Errorf("what item %s is played from is not known, asked again: %w", itemID, err)
	}
	if !reflect.DeepEqual(p, again) {
		return fmt.Errorf("what item %s is played from changed meanwhile", itemID)
	}
	return nil
}

// playsFrom is the further storage an item's file or package lies on, "" on
// the first.
func (s *Service) playsFrom(p katalog.Playback) string {
	if root := s.furtherRoot(p.File()); root != "" {
		return root
	}
	if p.Original == nil && p.Package != nil {
		return s.furtherRoot(p.Package.Dir)
	}
	return ""
}

// playsNoneOf is nil when what p says is there, and is none of ours. That it
// is one of them goes before any doubt.
func playsNoneOf(ctx context.Context, p katalog.Playback, handed string, download []string) error {
	theirs := p.File()
	if theirs == "" {
		return errors.New("the catalog names no file of it")
	}
	doubt := anotherFile(theirs, handed)
	if errors.Is(doubt, errSameFile) {
		return doubt
	}
	for _, root := range download {
		if err := filepath.WalkDir(root, func(own string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err // a folder that can't be read may hold it
			case d.IsDir():
				return ctx.Err()
			}
			err = anotherFile(theirs, own)
			if errors.Is(err, errSameFile) {
				return err
			}
			if doubt == nil {
				doubt = err
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if doubt != nil {
		return doubt
	}
	if err := arrivals.Readable(theirs); err != nil {
		return fmt.Errorf("its file can't be read: %w", err) // nobody plays it then
	}
	if p.Original == nil {
		return hasMedia(p.Package.Dir)
	}
	return nil
}

// anotherFile is nil when the file at theirs, as the catalog names it, is
// there and is certainly not the one at own; else it says why not: errSameFile
// when they are one. The catalog may see the storage under other folders than
// acquire: a path that is not there says nothing of its file.
func anotherFile(theirs, own string) error {
	if !filepath.IsAbs(theirs) {
		return fmt.Errorf("its path %s is no absolute one", theirs)
	}
	if samePath(theirs, own) {
		return fmt.Errorf("%s: %w", own, errSameFile)
	}
	a, err := os.Stat(theirs)
	switch {
	case err != nil:
		return fmt.Errorf("its file can't be seen: %w", err)
	case !a.Mode().IsRegular() || a.Size() == 0:
		return fmt.Errorf("%s is no file it is played from", theirs)
	}
	b, err := os.Stat(own)
	switch {
	case err != nil:
		return fmt.Errorf("a file of the download can't be seen: %w", err)
	case b.IsDir():
		// A link to a folder, which is not gone through: it may hold it.
		return fmt.Errorf("%s leads to a folder outside the download", own)
	case oneFile(a, b):
		return fmt.Errorf("%s: %w", own, errSameFile)
	case a.Size() != b.Size():
		return nil
	}
	// Of one size, another device or number does not tell two files apart:
	// storage may be mounted twice, and a network share need not keep the
	// numbers of its files. Only other contents do.
	same, err := arrivals.Same(theirs, own)
	switch {
	case err != nil:
		return fmt.Errorf("its file and %s can't be compared: %w", own, err)
	case same:
		return fmt.Errorf("its file %s and %s: %w", theirs, own, errSameContents)
	}
	return nil
}

// mediaExts are the files a package plays from: the segments of its
// renditions, or a whole rendition in one file.
var mediaExts = map[string]bool{".m4s": true, ".mp4": true, ".m4v": true, ".m4a": true, ".ts": true, ".mkv": true, ".webm": true}

// errFound ends a walk that found what it looks for.
var errFound = errors.New("found")

// hasMedia is nil when a package's folder holds media that can be read: a
// record alone plays nothing. A rendition's header (init.mp4) is no media.
func hasMedia(dir string) error {
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || !mediaExts[strings.ToLower(filepath.Ext(p))] || strings.HasPrefix(strings.ToLower(d.Name()), "init") {
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() == 0 {
			return err
		}
		if err := arrivals.Readable(p); err != nil {
			return err
		}
		return errFound
	})
	switch {
	case errors.Is(err, errFound):
		return nil
	case err != nil:
		return fmt.Errorf("its package can't be read: %w", err)
	}
	return fmt.Errorf("its package %s holds no media", dir)
}

// samePath reports whether two paths are one, letter case and the form its
// letters are written in aside: on some storage such names are one file.
func samePath(a, b string) bool {
	return pathKey(a) == pathKey(b)
}

// pathKey is what two paths, or names, that may be one share.
func pathKey(p string) string {
	return strings.ToLower(norm.NFC.String(filepath.Clean(p)))
}

// oneFile reports whether two are one file: one number on one device.
func oneFile(a, b os.FileInfo) bool {
	x, ok := a.Sys().(*syscall.Stat_t)
	y, ok2 := b.Sys().(*syscall.Stat_t)
	return ok && ok2 && x.Dev == y.Dev && x.Ino == y.Ino
}

// ── where a copy goes ──────────────────────────────────────────────────────

// placeTakenError: another file lies where a copy would go.
type placeTakenError struct{ path string }

func (e *placeTakenError) Error() string {
	return "another file lies in the arrivals where " + filepath.Base(e.path) + " goes"
}

// placeUnseenError: what lies where a copy would go could not be looked at. It
// says nothing of what lies there, so the copy is tried again; whether a try is
// counted is up to why (stepLasting): the arrivals may be away for a moment.
type placeUnseenError struct{ err error }

func (e *placeUnseenError) Error() string {
	return "the place of the copy can't be looked at: " + e.err.Error()
}
func (e *placeUnseenError) Unwrap() error { return e.err }

// How the place of a copy is looked at; the tests put a storage that fails in
// their place.
var (
	lookAt   = os.Lstat
	sameFile = arrivals.Same
)

// notThere are the files of a copy that are not in their places yet. One that
// is there with what the file holds is left as it is; where another file is
// seen to lie in one's place nothing is copied over it — the library may play
// it —: a placeTakenError. A place that can't be looked at is neither: a
// placeUnseenError.
func notThere(files []string, place func(string) string) ([]string, error) {
	var out []string
	for _, f := range files {
		to := place(f)
		switch _, err := lookAt(to); {
		case errors.Is(err, fs.ErrNotExist):
			out = append(out, f)
			continue
		case err != nil:
			return nil, &placeUnseenError{err: err}
		}
		same, err := sameFile(f, to)
		switch {
		case err != nil:
			if err := arrivals.Readable(f); err != nil {
				return nil, err // the download's own file is what can't be read
			}
			return nil, &placeUnseenError{err: err}
		case !same:
			return nil, &placeTakenError{path: to}
		}
	}
	return out, nil
}

// sharesItsName reports, for each video of a download, whether another one of
// it, in another folder, is named the same, its extension aside: their copies,
// or the subtitles beside them, would go to one place. It is read from all the
// download holds, so that every try answers alike.
func sharesItsName(videos []videoFile) func(path string) bool {
	stem := func(p string) string {
		base := filepath.Base(p)
		return pathKey(strings.TrimSuffix(base, filepath.Ext(base)))
	}
	n := map[string]int{}
	for _, v := range videos {
		n[stem(v.Path)]++
	}
	return func(path string) bool { return n[stem(path)] > 1 }
}
