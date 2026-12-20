package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/laedeli/acquire/internal/storage"
	"github.com/laedeli/acquire/internal/store"
)

// AdmitGrab is the last gate before anything is downloaded.
//
// Two bounds, both absent from the system until now:
//
//  1. Free space. The media export is at 92% with 4.5 TB left, and beta shares
//     the SAME physical filesystem as production — the beta PVC size is not a
//     quota because NFS enforces nothing. acquire has no deletion code, so
//     every grab is permanent growth.
//  2. Concurrency. Nothing capped in-flight downloads, so a backlog sweep over
//     21,537 episodes could start hundreds at once and fill the disk long
//     before the first finished.
//
// Both fail CLOSED. A grab that cannot be shown to be safe does not happen.
//
// The space that matters is where THIS client writes, seen from acquire: the
// client's local folder, or ACQUIRE_DOWNLOADS_ROOT for a client that declares
// none. The floor and the concurrency cap are the admin's search and grab
// settings.
//
// A client the deployment runs works on a downloads volume of its own, and
// its finished files are copied into the library (imports.go). That volume is
// a local disk without a quota, shared with other volumes, so it must hold
// the whole release before it is handed over: twice its size for an NZB (the
// archive and its unpacking), its size for a torrent, and the reserve
// (ACQUIRE_DOWNLOADS_RESERVE) on top. The media storage the copy lands on
// keeps the floor. A release turned away waits, and the request says why.
//
// A release that replaces a held title's file needs twice its size on the
// media storage: its copy, and the package the catalog encodes of it, while
// the old original and its package stay until the new version is verified.
func (s *Service) AdmitGrab(ctx context.Context, c store.DownloadClient, sizeBytes int64, protocol string) error {
	return s.admitGrab(ctx, c, sizeBytes, protocol, false)
}

// admitGrab is AdmitGrab of a release that replaces a held title's file, or
// not.
func (s *Service) admitGrab(ctx context.Context, c store.DownloadClient, sizeBytes int64, protocol string, replaces bool) error {
	pol := s.grabPolicy(ctx)
	g := storage.Guard{
		Path:          s.downloadsPath(c),
		FloorBytes:    pol.StorageFloorGB << 30,
		HeadroomBytes: 50 << 30, // never let a grab be the thing that fills it
		FreeAt:        s.freeSpace,
	}
	// the place the guard measures: the client's own folder where it has one, else the
	// deployment's downloads root, and for a client the deployment runs the library's
	// storage its finished files are copied into; none where no path is set
	measured := ""
	switch {
	case c.LocalPath != "":
		measured = store.VolumeClientFolder
	case s.cfg.DownloadsRoot != "":
		measured = store.VolumeDownloads
	}
	if s.onDownloadsVolume(c) {
		if err := s.admitDownloadsVolume(c, sizeBytes, protocol); err != nil {
			return err
		}
		g.Path = s.cfg.ArrivalsRoot
		measured = store.VolumeLibrary
	}
	media := sizeBytes
	if replaces && sizeBytes > 0 {
		media = 2 * sizeBytes
	}
	if err := g.Admit(media); err != nil {
		var cause *store.TargetCause
		var refusal *storage.Refusal
		if errors.As(err, &refusal) {
			c := guardCause(refusal, measured)
			cause = &c
		}
		if replaces {
			err = fmt.Errorf("%w; a replacement counts twice its %s: its copy and the new package, while the old original is kept "+
				"until the new version is verified", err, storage.Human(sizeBytes))
		}
		if cause != nil {
			// the words of a replacement are added around it: the cause is the whole text's
			err = because(err, *cause)
		}
		return err
	}
	if full, why, cause := s.slotsHeld(ctx); full {
		return slotsRefusal(why, cause)
	}
	return nil
}

// reservationFull is the grab the reservation refused for the cap: the downloads
// that run, or are on their way, and the cap.
func reservationFull(full *store.AtCapacityError) error {
	return because(atCapacity{msg: "refusing grab: " + full.Error()},
		store.TargetCause{Code: store.CauseWaitingForSlot, Downloads: &full.InFlight, DownloadLimit: &full.Max})
}

// guardCause is the cause of a download the storage guard refused: the sizes as
// the sentence says them, and the kind of place the guard measured (a volume of
// the store's list: the client's folder, the downloads root or the library's
// storage; none where no path was set), which the sentence does not say.
func guardCause(r *storage.Refusal, volume string) store.TargetCause {
	switch r.Kind {
	case storage.BelowFloor:
		return store.TargetCause{Code: store.CauseBelowReserve, Volume: volume, Free: storage.Human(r.Free), Reserve: storage.Human(r.Floor)}
	case storage.NoRoom:
		return store.TargetCause{Code: store.CauseNoRoom, Volume: volume, Needed: storage.Human(r.Need), Free: storage.Human(r.Free)}
	}
	return store.TargetCause{Code: store.CauseVolumeUnreadable, Volume: volume, Text: r.Err.Error()}
}

// atCapacity is a grab turned away because as many downloads as the policy
// allows are in flight (or they cannot be counted). It passes once one ends.
type atCapacity struct{ msg string }

func (e atCapacity) Error() string { return e.msg }

// slotsFull reports whether no further download may start now, and why. It
// counts what the downloads table shows and the grabs handed over that the
// gateway has not reported yet (store.ActiveDownloads). A count that cannot be
// read is full: refuse rather than guess.
func (s *Service) slotsFull(ctx context.Context) (bool, string) {
	full, why, _ := s.slotsHeld(ctx)
	return full, why
}

// slotsHeld is slotsFull with the cause of the answer: the downloads counted and
// the cap, or the count that could not be read.
func (s *Service) slotsHeld(ctx context.Context) (bool, string, store.TargetCause) {
	active, err := s.st.ActiveDownloads(ctx)
	if err != nil {
		why, cause := slotsUncounted(err)
		return true, why, cause
	}
	if max := s.grabPolicy(ctx).MaxConcurrentGrabs; active >= max {
		why, cause := slotsInFlight(active, max)
		return true, why, cause
	}
	return false, "", store.TargetCause{}
}

// slotsUncounted is the downloads that could not be counted: the words and the cause.
func slotsUncounted(err error) (string, store.TargetCause) {
	return fmt.Sprintf("cannot count active downloads: %v", err),
		store.TargetCause{Code: store.CauseSlotsUnknown, Text: fmt.Sprintf("%v", err)}
}

// slotsInFlight is as many downloads as the cap allows under way: the words and the cause.
func slotsInFlight(active, max int) (string, store.TargetCause) {
	return fmt.Sprintf("%d download(s) already in flight (cap %d)", active, max),
		store.TargetCause{Code: store.CauseWaitingForSlot, Downloads: &active, DownloadLimit: &max}
}

// slotsRefusal is a grab refused for the slots, with the words and the cause of slotsUncounted
// or slotsInFlight.
func slotsRefusal(why string, cause store.TargetCause) error {
	return because(atCapacity{msg: "refusing grab: " + why}, cause)
}

// onDownloadsVolume reports whether a client works on the deployment's
// downloads volume: the clients it runs, when imports are copies.
func (s *Service) onDownloadsVolume(c store.DownloadClient) bool {
	return c.Managed && s.cfg.ArrivalsRoot != ""
}

// noRoom is a release turned away for the room it needs on the downloads
// volume: it waits, and the request says why.
type noRoom struct{ msg string }

func (e noRoom) Error() string { return e.msg }

// admitDownloadsVolume holds a release the downloads volume cannot take whole.
func (s *Service) admitDownloadsVolume(c store.DownloadClient, sizeBytes int64, protocol string) error {
	free, err := s.freeSpace(s.downloadsPath(c))
	if err != nil {
		// Fails closed, like the floor: "could not check" is never "there is room".
		return because(fmt.Errorf("refusing grab: the downloads volume: %w", err),
			store.TargetCause{Code: store.CauseVolumeUnreadable, Volume: store.VolumeDownloads, Text: err.Error()})
	}
	reserve := s.cfg.DownloadsReserveBytes
	var need int64
	var msg string
	cause := store.TargetCause{Code: store.CauseNoRoom, Volume: store.VolumeDownloads}
	switch {
	case sizeBytes <= 0:
		need = reserve
		msg = fmt.Sprintf("the downloads volume keeps a %s reserve and has %s free", storage.Human(reserve), storage.Human(free))
		cause = store.TargetCause{Code: store.CauseBelowReserve, Volume: store.VolumeDownloads, Free: storage.Human(free), Reserve: storage.Human(reserve)}
	case protocol == "usenet":
		need = 2*sizeBytes + reserve
		msg = fmt.Sprintf("this NZB needs %s on the downloads volume (twice its %s, for the archive and its unpacking, and the %s reserve) and %s is free",
			storage.Human(need), storage.Human(sizeBytes), storage.Human(reserve), storage.Human(free))
		cause.Needed, cause.Free = storage.Human(need), storage.Human(free)
	default:
		need = sizeBytes + reserve
		msg = fmt.Sprintf("this release needs %s on the downloads volume (its %s and the %s reserve) and %s is free",
			storage.Human(need), storage.Human(sizeBytes), storage.Human(reserve), storage.Human(free))
		cause.Needed, cause.Free = storage.Human(need), storage.Human(free)
	}
	if free < need {
		return because(noRoom{msg: "waiting for room: " + msg}, cause)
	}
	return nil
}

// freeSpaceAt is the free space the filesystem reports at path.
func freeSpaceAt(path string) (int64, error) { return storage.FreeAt(path) }

// downloadsPath is where a client's downloads are visible to acquire.
func (s *Service) downloadsPath(c store.DownloadClient) string {
	if c.LocalPath != "" {
		return c.LocalPath
	}
	return s.cfg.DownloadsRoot
}

// FreeBytes powers the metric, so disk pressure is visible before it bites.
func (s *Service) FreeBytes() int64 {
	n, err := storage.Guard{Path: s.cfg.DownloadsRoot}.Free()
	if err != nil {
		return -1
	}
	return n
}

// StorageFloorBytes is the admin's configured floor.
func (s *Service) StorageFloorBytes(ctx context.Context) int64 {
	return s.grabPolicy(ctx).StorageFloorGB << 30
}
