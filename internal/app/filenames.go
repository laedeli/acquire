package app

// Files named by storage and path (the platform's spec, "How a file is
// named"): volume:/path.
//
// A catalog that takes names is asked for the folder a file goes to by its
// name, is given the file by its name, and names its own files the same way,
// so that acquire need not mount the storages where the catalog's
// katalog-manager does. acquire's table says where each volume is mounted
// here: MEDIA_VOLUMES, or — without it — the storages as the other settings
// name them, media at the top of the arrivals and each of
// ACQUIRE_STORAGE_ROOTS the volume its folder is named.
//
// What acquire keeps, copies, compares and removes are its own paths: a name
// is turned into one as it arrives. A name that can't be turned into one says
// nothing about its file: nothing is removed, released or failed for good
// because of it. A catalog from before takes and gives full paths, and is
// asked as before (internal/katalog).

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/names"
)

// furtherRoots are the further storages ACQUIRE_STORAGE_ROOTS names, each by
// its top.
func furtherRoots(cfg config.Config) []string {
	var roots []string
	for _, r := range cfg.StorageRoots {
		r = filepath.Clean(r)
		if !filepath.IsAbs(r) || r == string(filepath.Separator) {
			continue
		}
		// What holds the arrivals is the first storage, whatever the setting says.
		if a := cfg.ArrivalsRoot; a != "" && (filepath.Clean(a) == r || under(a, r)) {
			continue
		}
		roots = append(roots, r)
	}
	return roots
}

// volumesOf is acquire's table of volumes, and whether it has one. err says why
// it has none where it could be expected to: a MEDIA_VOLUMES that can't be
// used, or storages whose folders make no table.
func volumesOf(cfg config.Config) (table names.Table, has bool, err error) {
	if cfg.MediaVolumesSet {
		return tableSet(cfg)
	}
	// Without the library's layout the top of the arrivals is no volume's: its
	// name can't be told from the path.
	if cfg.ArrivalsRoot == "" {
		return names.Table{}, false, nil
	}
	top, layout := strings.CutSuffix(filepath.Clean(cfg.ArrivalsRoot), string(filepath.Separator)+storageArrivals)
	if !layout {
		return names.Table{}, false, nil
	}
	places := map[string]string{names.Media: top}
	for _, r := range furtherRoots(cfg) {
		volume := filepath.Base(r)
		if at, twice := places[volume]; twice && at != r {
			return names.Table{}, false, fmt.Errorf("two storages are named %q: %s and %s", volume, at, r)
		}
		places[volume] = r
	}
	table, err = names.NewTable(places)
	if err != nil {
		return names.Table{}, false, err
	}
	return table, true, nil
}

// tableSet is the table MEDIA_VOLUMES sets, which has to hold the other
// settings: the arrivals and the replace folder on the volume media, each
// further storage the volume its folder is named, where it is mounted.
func tableSet(cfg config.Config) (names.Table, bool, error) {
	table, err := names.ParseTable(cfg.MediaVolumes)
	if err != nil {
		return names.Table{}, false, err
	}
	for _, set := range []struct{ name, root string }{
		{"ACQUIRE_ARRIVALS_ROOT", cfg.ArrivalsRoot}, {"ACQUIRE_REPLACE_ROOT", cfg.ReplaceRoot},
	} {
		if set.root == "" {
			continue
		}
		name, err := table.Name(filepath.Clean(set.root))
		if err != nil || !strings.HasPrefix(name, names.Media+":") {
			return names.Table{}, false, fmt.Errorf("MEDIA_VOLUMES: %s, %s, does not lie on the volume %s", set.name, set.root,
				names.Media)
		}
	}
	for _, r := range furtherRoots(cfg) {
		volume := filepath.Base(r)
		if place, ok := table.Place(volume); !ok || place != r {
			return names.Table{}, false, fmt.Errorf("MEDIA_VOLUMES: the storage at %s of ACQUIRE_STORAGE_ROOTS is not the volume %q there",
				r, volume)
		}
	}
	return table, true, nil
}

// CheckVolumes is what is said at start of acquire's table of volumes. err: a
// MEDIA_VOLUMES that can't be used, with which acquire does not start. note:
// the storages make no table, and the catalog is given full paths.
func CheckVolumes(cfg config.Config) (note string, err error) {
	_, _, err = volumesOf(cfg)
	if err != nil && !cfg.MediaVolumesSet {
		return fmt.Sprintf("the storages have no names, the catalog is given full paths: %v", err), nil
	}
	return "", err
}

// volumes is acquire's table of volumes, and whether it has one.
func (s *Service) volumes() (names.Table, bool) {
	table, has, _ := volumesOf(s.cfg)
	return table, has
}

// ownPath is a file the catalog says, as acquire sees it: a full path as it is,
// a name by acquire's table. Without a table no name was asked for, and what is
// said stays as it is.
func (s *Service) ownPath(file string) (string, error) {
	if file == "" || strings.HasPrefix(file, "/") {
		return file, nil
	}
	table, has := s.volumes()
	if !has {
		return file, nil
	}
	path, err := table.Path(file)
	if err != nil {
		return file, err
	}
	return path, nil
}

// ownFolder is ownPath of a folder, and what the catalog said where that is no
// path here: a folder on no storage of acquire's.
func (s *Service) ownFolder(folder string) string {
	path, _ := s.ownPath(folder)
	return path
}

// nameOf is the name a file of acquire's is given by; "" for one that has none,
// whose path is given.
func (s *Service) nameOf(path string) string {
	table, has := s.volumes()
	if !has {
		return ""
	}
	name, err := table.Name(path)
	if err != nil {
		return ""
	}
	return name
}

// byNames asks for the files of an answer by their names, where acquire has a
// table to read them by.
func (s *Service) byNames() []func(*http.Request) {
	if _, has := s.volumes(); !has {
		return nil
	}
	return []func(*http.Request){katalog.Named}
}

// byItsName is msg, the catalog's words, with each file of files — by its path
// as the catalog or acquire has it, or by its name — said by its name alone.
func (s *Service) byItsName(msg string, files ...string) string {
	for _, file := range files {
		if file == "" {
			continue
		}
		own := s.ownFolder(file)
		for _, as := range []string{own, s.nameOf(own), file} {
			if as != "" {
				msg = strings.ReplaceAll(msg, as, filepath.Base(own))
			}
		}
	}
	return msg
}

// played is what an item is played from, p, with its files as acquire sees
// them, by their text: a name by acquire's table. A full path stays as it is.
func (s *Service) played(p katalog.Playback) (katalog.Playback, error) {
	return inPlayback(p, func(file string) (string, error) {
		if isName, _ := names.IsName(file); !isName {
			return file, nil // judged where the files are compared, as ever
		}
		return s.ownPath(file)
	})
}

// opened is played with what is to be read: a name is checked on the disk, and
// its links followed, so that one that leads out of the volumes — as into
// another container's folders — is read nowhere.
func (s *Service) opened(p katalog.Playback) (katalog.Playback, error) {
	table, has := s.volumes()
	if !has {
		return p, nil
	}
	mark := func(_, place string) error {
		if s.furtherRoot(place) == "" {
			return nil // the first storage has no mark acquire can read
		}
		return s.storages.readMark(place)
	}
	check := func(name string) (string, error) {
		if isName, _ := names.IsName(name); !isName {
			return name, nil
		}
		// The named volume's place alone: the rule reads every folder it is
		// given, and a further storage that answers nothing would hold a look
		// at a file of another.
		volume, _, _ := strings.Cut(name, ":")
		place, _ := table.Place(volume)
		return table.Check(name, []string{place}, mark)
	}
	// The record of an item without an original is read by its own name.
	if p.Original == nil && p.Package != nil && p.Package.Dir != "" && p.Package.Record != "" {
		if isName, _ := names.IsName(p.Package.Dir); isName {
			if _, err := check(strings.TrimSuffix(p.Package.Dir, "/") + "/" + p.Package.Record); err != nil {
				return p, err
			}
		}
	}
	return inPlayback(p, check)
}

// inPlayback is p with turn applied to the files it names.
func inPlayback(p katalog.Playback, turn func(string) (string, error)) (katalog.Playback, error) {
	if p.Original != nil && p.Original.Path != "" {
		original := *p.Original
		path, err := turn(original.Path)
		if err != nil {
			return p, fmt.Errorf("%s: %w", original.Path, err)
		}
		original.Path = path
		p.Original = &original
	}
	if p.Original == nil && p.Package != nil && p.Package.Dir != "" {
		pkg := *p.Package
		dir, err := turn(pkg.Dir)
		if err != nil {
			return p, fmt.Errorf("%s: %w", pkg.Dir, err)
		}
		pkg.Dir = dir
		p.Package = &pkg
	}
	return p, nil
}
