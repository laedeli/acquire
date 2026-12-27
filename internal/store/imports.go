package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Import states (migration 064).
const (
	ImportPending  = "pending"  // the copy or the hand-over is still to do
	ImportImported = "imported" // the catalog has the copy; the client still holds the download
	ImportDone     = "done"     // nothing more to do
	ImportFailed   = "failed"   // the catalog refused the hand-over, or it stopped: an admin may start it again
)

// Import is one finished download acquire copies into the library's arrivals
// and then releases in its client. Files are the paths the client reported,
// as it sees them; Arrival is the copy handed to the catalog.
type Import struct {
	Adapter     string
	ClientJobID string
	WantedID    string
	Files       []string
	State       string
	Attempts    int
	Detail      string
	Arrival     string
	NextAt      time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// BytesTotal is the size of what the import copies, BytesCopied how much
	// of it is copied (ImportProgress); Steps what each step took.
	BytesTotal  int64
	BytesCopied int64
	Steps       ImportSteps
	// Places is where each file of the import goes, on a catalog with
	// several storages (migration 067), by the file's path as acquire sees
	// it: kept before the file is copied, so that a try after one that was
	// cut short goes on there.
	Places map[string]ImportPlace
	// StorageSince is when the import began to wait for a storage (nil while
	// it does not), StorageWaited how long it waited for storages before
	// that: time a replacement's waits are not counted in (migration 067).
	StorageSince  *time.Time
	StorageWaited time.Duration
}

// ImportPlace is a place of a file: the id the catalog promised it under, the
// storage's name and the folder of its kind, "" for a folder acquire may not
// write into.
type ImportPlace struct {
	ID      string `json:"id,omitempty"`
	Storage string `json:"storage,omitempty"`
	Folder  string `json:"folder"`
	// Named is set for a folder a refusal named (STORAGE_OTHER), Left the
	// copy that lies where the file was before, until the file is where it
	// belongs.
	Named bool   `json:"named,omitempty"`
	Left  string `json:"left,omitempty"`
}

// Removal is a copy on a further storage that is to be removed, owed while
// the storage is away (migration 067): Path, and the folder the removal stays
// under; "" for a folder that is removed once it is empty.
type Removal struct{ Path, Below string }

// OweRemoval keeps a removal to be done once its storage is there.
func (s *Store) OweRemoval(ctx context.Context, r Removal) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO storage_removals (path, below) VALUES ($1, $2)
		ON CONFLICT (path) DO UPDATE SET below = EXCLUDED.below`, r.Path, r.Below)
	return err
}

// OwedRemovals are the removals still to be done, the oldest first.
func (s *Store) OwedRemovals(ctx context.Context) ([]Removal, error) {
	rows, err := s.pool.Query(ctx, `SELECT path, below FROM storage_removals ORDER BY created_at, path`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Removal])
}

// ForgetRemoval forgets the removal of path: done, or the path is written to
// again.
func (s *Store) ForgetRemoval(ctx context.Context, path string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM storage_removals WHERE path = $1`, path)
	return err
}

// ImportSteps is what each step of an import's last attempt that ran it
// took (migration 066); nil for a step not run yet. Sync is the part of Copy
// the copy waited for the storage.
type ImportSteps struct {
	Copy, Sync, Check, HandOver, Release *time.Duration
}

// Took is a step's time, for ImportSteps.
func Took(d time.Duration) *time.Duration { return &d }

func millis(d *time.Duration) *int64 {
	if d == nil {
		return nil
	}
	ms := d.Milliseconds()
	return &ms
}

func fromMillis(ms *int64) *time.Duration {
	if ms == nil {
		return nil
	}
	d := time.Duration(*ms) * time.Millisecond
	return &d
}

const importCols = `adapter, client_job_id, wanted_id, files, state, attempts, detail, arrival, next_at, created_at, updated_at,
	bytes_total, bytes_copied, copy_ms, sync_ms, check_ms, handover_ms, release_ms, places, storage_since, storage_ms`

func scanImport(r interface{ Scan(...any) error }) (Import, error) {
	var im Import
	var copyMs, syncMs, checkMs, handMs, relMs *int64
	var storageMs int64
	err := r.Scan(&im.Adapter, &im.ClientJobID, &im.WantedID, &im.Files, &im.State, &im.Attempts,
		&im.Detail, &im.Arrival, &im.NextAt, &im.CreatedAt, &im.UpdatedAt,
		&im.BytesTotal, &im.BytesCopied, &copyMs, &syncMs, &checkMs, &handMs, &relMs, &im.Places, &im.StorageSince, &storageMs)
	im.StorageWaited = time.Duration(storageMs) * time.Millisecond
	im.Steps = ImportSteps{Copy: fromMillis(copyMs), Sync: fromMillis(syncMs), Check: fromMillis(checkMs),
		HandOver: fromMillis(handMs), Release: fromMillis(relMs)}
	if im.Files == nil {
		im.Files = []string{}
	}
	return im, err
}

// ErrImportBusy: a client job's import is another download's, and not
// finished (ImportBusyError).
var ErrImportBusy = errors.New("the job's import is another download's, not finished yet")

// ImportBusyError is an import not recorded because its client job still
// holds the import of another grab, pending or imported: that grab's id and
// its import's state.
type ImportBusyError struct{ WantedID, State string }

func (e *ImportBusyError) Error() string {
	return "the job's import is " + e.WantedID + "'s, still " + e.State
}

func (e *ImportBusyError) Is(target error) bool { return target == ErrImportBusy }

// EnqueueImport records a finished download to import, due now, and reports
// whether this call recorded it. A download already recorded is left as it
// is: a completed event can arrive twice.
//
// An import is keyed by its client job, and a client may give a job id again
// once it forgot the download that had it (see JobOwner). Another grab's
// import that is finished — done or failed — gives way: the row becomes this
// one's, pending with its files, as new. One that is not finished is neither
// replaced nor joined: ImportBusyError says whose it is, and the caller tries
// again once it is done.
func (s *Store) EnqueueImport(ctx context.Context, im Import) (created bool, err error) {
	for range 3 {
		tag, err := s.pool.Exec(ctx, `
			INSERT INTO imports (adapter, client_job_id, wanted_id, files)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (adapter, client_job_id) DO UPDATE
			   SET wanted_id = EXCLUDED.wanted_id, files = EXCLUDED.files, state = 'pending', attempts = 0,
			       detail = '', arrival = '', next_at = now(), created_at = now(), updated_at = now(),
			       bytes_total = 0, bytes_copied = 0, copy_ms = NULL, sync_ms = NULL, check_ms = NULL,
			       handover_ms = NULL, release_ms = NULL, places = '{}', storage_since = NULL, storage_ms = 0
			 WHERE imports.wanted_id <> EXCLUDED.wanted_id AND imports.state IN ('done', 'failed')`,
			im.Adapter, im.ClientJobID, im.WantedID, nonNil(im.Files))
		if err != nil {
			return false, err
		}
		if tag.RowsAffected() == 1 {
			return true, nil
		}
		// Nothing written: the job's import is this download's already, or
		// another's that is not finished.
		var wantedID, state string
		err = s.pool.QueryRow(ctx, `SELECT wanted_id, state FROM imports WHERE adapter = $1 AND client_job_id = $2`,
			im.Adapter, im.ClientJobID).Scan(&wantedID, &state)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			continue // gone meanwhile: recorded on the next pass
		case err != nil:
			return false, err
		case wantedID == im.WantedID:
			return false, nil
		case state == ImportPending || state == ImportImported:
			return false, &ImportBusyError{WantedID: wantedID, State: state}
		}
		// The other import finished meanwhile: it gives way on the next pass.
	}
	return false, fmt.Errorf("the import of %s/%s kept changing while it was recorded", im.Adapter, im.ClientJobID)
}

// ClaimImport takes the import that is due first — pending, or imported and
// waiting on its client — and holds it for lease: until then no other claim
// returns it, so two replicas never work on one download. The holder saves it
// (SaveImport) when it is done with it; a holder that dies leaves it to be
// claimed again once the lease runs out. ok is false when nothing is due. The
// row is picked and taken in one statement, so what it returns is the import
// its job held then, whoever's it is; an unfinished import is never taken
// over (EnqueueImport) while it is held.
func (s *Store) ClaimImport(ctx context.Context, lease time.Duration) (Import, bool, error) {
	im, err := scanImport(s.pool.QueryRow(ctx, `
		UPDATE imports SET next_at = now() + make_interval(secs => $1), updated_at = now()
		 WHERE (adapter, client_job_id) = (
		   SELECT adapter, client_job_id FROM imports
		    WHERE state IN ('pending', 'imported') AND next_at <= now()
		    ORDER BY next_at, created_at
		    LIMIT 1
		    FOR UPDATE SKIP LOCKED)
		 RETURNING `+importCols, lease.Seconds()))
	if errors.Is(err, pgx.ErrNoRows) {
		return Import{}, false, nil
	}
	if err != nil {
		return Import{}, false, err
	}
	return im, true, nil
}

// SaveImport writes what working on an import changed: its state, attempts,
// detail, arrival and when it is due next. It writes the row only while it is
// still the import's of im.WantedID: one another grab's import took over since
// (EnqueueImport) is ErrNotFound.
func (s *Store) SaveImport(ctx context.Context, im Import) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE imports SET state = $3, attempts = $4, detail = $5, arrival = $6, next_at = $7, updated_at = now(),
		       bytes_total = $9, bytes_copied = $10, copy_ms = $11, sync_ms = $12, check_ms = $13, handover_ms = $14, release_ms = $15,
		       places = $16, storage_since = $17, storage_ms = $18
		 WHERE adapter = $1 AND client_job_id = $2 AND wanted_id = $8`,
		im.Adapter, im.ClientJobID, im.State, im.Attempts, im.Detail, im.Arrival, im.NextAt, im.WantedID,
		im.BytesTotal, im.BytesCopied, millis(im.Steps.Copy), millis(im.Steps.Sync), millis(im.Steps.Check),
		millis(im.Steps.HandOver), millis(im.Steps.Release), places(im.Places), im.StorageSince, im.StorageWaited.Milliseconds())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// places is an import's places as the column takes them: never null.
func places(p map[string]ImportPlace) map[string]ImportPlace {
	if p == nil {
		return map[string]ImportPlace{}
	}
	return p
}

// ImportProgress records how far an import's copy is: copied of total
// bytes. Like SaveImport, only while the row is still im's.
func (s *Store) ImportProgress(ctx context.Context, im Import, copied, total int64) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE imports SET bytes_copied = $3, bytes_total = $4, updated_at = now()
		 WHERE adapter = $1 AND client_job_id = $2 AND wanted_id = $5`, im.Adapter, im.ClientJobID, copied, total, im.WantedID)
	return err
}

// GetImport returns the import a client job holds, or ErrNotFound. On a job
// id the client gave again it may be another grab's than the one the caller
// has in mind: compare its WantedID.
func (s *Store) GetImport(ctx context.Context, adapter, clientJobID string) (Import, error) {
	im, err := scanImport(s.pool.QueryRow(ctx,
		`SELECT `+importCols+` FROM imports WHERE adapter = $1 AND client_job_id = $2`, adapter, clientJobID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Import{}, ErrNotFound
	}
	return im, err
}

// ErrImportNotStopped: a client job's import is not one that stopped.
var ErrImportNotStopped = errors.New("the import is not stopped")

// RestartImport makes the stopped import of a client job — failed — due
// now, its tries counted from none, and returns it. ErrNotFound for a job
// without an import, ErrImportNotStopped for one not failed.
//
// A grab that ended with its import — a file refused, a target without one —
// goes on with it: downloaded again, and so are the targets it failed that no
// other grab has taken since, whose failures stay counted. A grab that
// replaces a held title's file stays ended: its copy is gone, and it is picked
// again.
func (s *Store) RestartImport(ctx context.Context, adapter, clientJobID string) (Import, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Import{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	im, err := scanImport(tx.QueryRow(ctx, `
		UPDATE imports SET state = 'pending', attempts = 0, next_at = now(), updated_at = now(),
		       detail = 'started again by an admin'
		 WHERE adapter = $1 AND client_job_id = $2 AND state = 'failed'
		 RETURNING `+importCols, adapter, clientJobID))
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := s.GetImport(ctx, adapter, clientJobID); err != nil {
			return Import{}, err
		}
		return Import{}, ErrImportNotStopped
	}
	if err != nil {
		return Import{}, err
	}
	const again = "downloaded; started again by an admin"
	code, data, proof := targetCauseStored(again)
	if _, err := tx.Exec(ctx, `
		WITH g AS (
			UPDATE target_grabs SET state = 'downloaded', detail = $2, updated_at = now()
			 WHERE id = $1 AND state = 'failed' AND replaces_item_id = ''
			RETURNING id, target_ids)
		UPDATE acquisition_targets a
		   SET state = 'downloaded', retry_at = NULL, grab_requested_at = NULL, grab_claimed_until = NULL,
		       detail = $2, detail_code = $3, detail_data = $4::jsonb, detail_proof = $5, updated_at = now()
		  FROM g
		 WHERE a.grab_id = g.id AND a.id = ANY(g.target_ids) AND a.state IN ('wanted','failed') AND a.reserved_by = ''`,
		im.WantedID, again, code, data, proof); err != nil {
		return Import{}, err
	}
	return im, tx.Commit(ctx)
}
