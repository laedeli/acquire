package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/text/unicode/norm"
)

// Whether the library plays another file.
//
// A 409 names the item that holds what was handed over. That item may be the
// title of the very file handed over: a scan found the file first and made a
// title of its name. The file deleted then, or the download released, would
// be the one the library plays. So a copy is deleted, and a download
// released, for a 409 only once acquire has seen for itself that the item
// plays another file, and that this file is there: it asks katalog-api what
// the item is played from (katalog.Playback) and compares the files. Anything
// it can't see — the catalog not answering, a path that is not there as
// acquire sees the storage, two files that may be one — is no such sight.

// playsAnotherFile is nil once it is certain that the library plays the item
// from a file that is there, and that is neither the one handed over nor any
// file of the download — its reported paths, and all that lies in a folder of
// them, samples and extras too —, and says why it is not certain otherwise.
func (s *Service) playsAnotherFile(ctx context.Context, itemID, handed string, download []string) error {
	if itemID == "" {
		return errors.New("the catalog names no item that holds it")
	}
	if s.kc == nil {
		return errors.New("there is no catalog to ask")
	}
	p, err := s.kc.Playback(ctx, itemID)
	if err != nil {
		return fmt.Errorf("what item %s is played from is not known: %w", itemID, err)
	}
	theirs := p.File()
	if theirs == "" {
		return fmt.Errorf("the catalog names no file of item %s", itemID)
	}
	if err := anotherFile(theirs, handed); err != nil {
		return fmt.Errorf("item %s: %w", itemID, err)
	}
	for _, root := range download {
		if err := filepath.WalkDir(root, func(own string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			return anotherFile(theirs, own)
		}); err != nil {
			return fmt.Errorf("item %s: %w", itemID, err)
		}
	}
	return nil
}

// anotherFile is nil when the file at theirs, as the catalog names it, is
// there and is certainly not the one at own; else it says why not. The catalog
// may see the storage under other folders than acquire: a path that is not
// there says nothing of its file.
func anotherFile(theirs, own string) error {
	if !filepath.IsAbs(theirs) {
		return fmt.Errorf("its path %s is no absolute one", theirs)
	}
	if samePath(theirs, own) {
		return fmt.Errorf("%s is its own file", own)
	}
	a, err := os.Stat(theirs)
	switch {
	case err != nil:
		return fmt.Errorf("its file can't be seen: %w", err)
	case !a.Mode().IsRegular() || a.Size() == 0:
		return fmt.Errorf("%s is no file it is played from", theirs)
	}
	b, err := os.Stat(own)
	if err != nil {
		return fmt.Errorf("the file handed over can't be seen: %w", err)
	}
	x, ok := idOf(a)
	y, ok2 := idOf(b)
	if !ok || !ok2 || x.maybe(y) {
		return fmt.Errorf("its file %s may be %s", theirs, own)
	}
	return nil
}

// samePath reports whether two paths are one, letter case and the form its
// letters are written in aside: on some storage such names are one file.
func samePath(a, b string) bool {
	form := func(p string) string { return norm.NFC.String(filepath.Clean(p)) }
	return strings.EqualFold(form(a), form(b))
}

// fileID is what tells one file from another: its device, its number on it,
// and its size.
type fileID struct {
	dev, ino uint64
	size     int64
}

func idOf(info os.FileInfo) (fileID, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileID{}, false
	}
	return fileID{dev: uint64(st.Dev), ino: uint64(st.Ino), size: info.Size()}, true
}

// maybe reports whether two may be one file. On one device its number tells.
// Storage mounted twice shows one file on two devices: there only another
// size tells two files apart.
func (f fileID) maybe(o fileID) bool {
	if f.dev == o.dev {
		return f.ino == o.ino
	}
	return f.size == o.size
}
