// Package store is acquire's Postgres data layer for wanted_items + grabs.
package store

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/laedeli/acquire/internal/release"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

var ErrNotFound = errors.New("not found")

// ErrDefaultProfile: the quality profile asked to be deleted is the default
// one, or there is none of that id.
var ErrDefaultProfile = errors.New("the default profile cannot be deleted")

type Store struct{ pool *pgxpool.Pool }

func New(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	s := &Store{pool: pool}
	if err := migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

// NewUnconnected is a store that connects on first use and migrates nothing:
// with a dsn no database answers at, every call of it fails with the text of
// a failed connection, which names the dsn's user and address. For tests of
// what a caller does with such an error.
func NewUnconnected(dsn string) (*Store, error) {
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	return &Store{pool: pool}, nil
}

// migrate applies every embedded migration in name order, on every boot. Each
// file must be idempotent (CREATE/ALTER ... IF NOT EXISTS) — that keeps a
// re-run harmless and means a fresh database and an existing one converge on
// the same schema without a version table to drift out of sync.
func migrate(ctx context.Context, pool *pgxpool.Pool) error {
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		body, err := migrationFS.ReadFile("migrations/" + name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if _, err := pool.Exec(ctx, string(body)); err != nil {
			return fmt.Errorf("apply %s: %w", name, err)
		}
	}
	return nil
}

func (s *Store) Close() {
	if s.pool != nil {
		s.pool.Close()
	}
}

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Wanted is one requested title.
type Wanted struct {
	ID          string    `json:"id"`
	TMDBID      int64     `json:"tmdbId"`
	MediaType   string    `json:"mediaType"`
	Title       string    `json:"title"`
	Year        int       `json:"year"`
	PosterURL   string    `json:"posterUrl"`
	RequestedBy string    `json:"requestedBy,omitempty"`
	RequestedAt time.Time `json:"requestedAt"`
	Status      string    `json:"status"`
	Detail      string    `json:"detail"`
	ItemID      string    `json:"itemId"`
	UpdatedAt   time.Time `json:"updatedAt"`
	// RequestedByName is who asked for it, by the name their token carried
	// then or the name an admin handed it over for; RequestedVia where one an
	// admin handed over came from. "" for none: a request from before, or
	// one made without a token.
	RequestedByName string `json:"requestedByName,omitempty"`
	RequestedVia    string `json:"requestedVia,omitempty"`
	// TitleID is the title the request follows (a series or a movie acquire
	// tracks because it was asked for); "" when it follows none.
	TitleID string `json:"titleId,omitempty"`
	// Approval is an admin's word on a request that follows a title:
	// awaiting, approved or declined (the Approval* constants); "" for one
	// that follows none. DecidedBy and DecidedAt are who approved or declined
	// it, and when.
	Approval  string     `json:"approval,omitempty"`
	DecidedBy string     `json:"decidedBy,omitempty"`
	DecidedAt *time.Time `json:"decidedAt,omitempty"`
	// TitleSource is where Title, Year and PosterURL came from: TMDB's
	// (TitleSourceTMDB), or the words of whoever made the request
	// (TitleSourceWriter); "" for a request from before acquire kept it,
	// whose words are its writer's too. acquire sets it as it makes a
	// request: no caller does.
	TitleSource string `json:"-"`
	// RuleName is the name of the rule that approved the request, as it was
	// named then, while a rule's approval stands (DecidedBy RuleDecider);
	// "" otherwise. RuleLimits are the limits it approved it under.
	// Wait is why a request awaiting approval waits for an admin where a rule
	// could not approve it, as a code and its values; nil for none. A row
	// stored before the codes reads as its text says (ClassifyWait).
	// WaitReason is the sentence stored beside it, which the built detail
	// of a request embeds: it is not sent. acquire sets them: no caller does.
	RuleName   string     `json:"ruleName,omitempty"`
	RuleLimits RuleLimits `json:"-"`
	Wait       *Wait      `json:"wait,omitempty"`
	WaitReason string     `json:"-"`
}

// RuleLimits are what a rule's approval of a request allows: a series of
// MaxSeasons seasons at the most, and an automatic grab of a release of
// MaxSizeMb and MaxResolution at the most (0 and "": no limit).
type RuleLimits struct {
	MaxSeasons    int
	MaxSizeMb     int64
	MaxResolution string
}

// RuleDecider is what DecidedBy begins with on a request a rule approved:
// "rule:" and the rule's id.
const RuleDecider = "rule:"

// ByRule reports whether a rule's approval of the request stands.
func (w Wanted) ByRule() bool {
	return w.Approval == ApprovalApproved && strings.HasPrefix(w.DecidedBy, RuleDecider)
}

// Where a request's title came from (Wanted.TitleSource).
const (
	TitleSourceTMDB   = "tmdb"
	TitleSourceWriter = "writer"
)

// What an admin says of a request that follows a title.
const (
	ApprovalAwaiting = "awaiting"
	ApprovalApproved = "approved"
	ApprovalDeclined = "declined"
)

const wantedCols = `id, tmdb_id, media_type, title, year, poster_url, requested_by, requested_at, status, detail, item_id, updated_at, title_id,
	approval, decided_by, decided_at, requested_by_name, requested_via, title_source,
	rule_name, rule_max_seasons, rule_max_size_mb, rule_max_resolution, wait_reason, wait_code, wait_data`

func scanWanted(r interface{ Scan(...any) error }) (Wanted, error) {
	var w Wanted
	var tmdb, year *int64
	var name, via *string
	var waitCode string
	var waitData []byte
	err := r.Scan(&w.ID, &tmdb, &w.MediaType, &w.Title, &year, &w.PosterURL,
		&w.RequestedBy, &w.RequestedAt, &w.Status, &w.Detail, &w.ItemID, &w.UpdatedAt, &w.TitleID,
		&w.Approval, &w.DecidedBy, &w.DecidedAt, &name, &via, &w.TitleSource,
		&w.RuleName, &w.RuleLimits.MaxSeasons, &w.RuleLimits.MaxSizeMb, &w.RuleLimits.MaxResolution, &w.WaitReason, &waitCode, &waitData)
	w.Wait = waitOf(waitCode, waitData, w.WaitReason)
	if tmdb != nil {
		w.TMDBID = *tmdb
	}
	if year != nil {
		w.Year = int(*year)
	}
	if name != nil {
		w.RequestedByName = *name
	}
	if via != nil {
		w.RequestedVia = *via
	}
	return w, err
}

// CreateWanted records a request. A request that follows a title (TitleID)
// is made once per TMDB id and kind of title — a series asked for as tv is a
// series (wanted_follow_uq) —: when one is there already, nothing is written
// and ErrExists is returned, so of two made at once one is made, and the
// other finds it.
func (s *Store) CreateWanted(ctx context.Context, w Wanted) error {
	var tmdb, year *int64
	if w.TMDBID != 0 {
		tmdb = &w.TMDBID
	}
	if w.Year != 0 {
		y := int64(w.Year)
		year = &y
	}
	status := w.Status
	if status == "" {
		status = "pending"
	}
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO wanted_items (id, tmdb_id, media_type, title, year, poster_url, requested_by, status, detail, title_id,
		                          approval, decided_by, decided_at, requested_by_name, requested_via, title_source)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,NULLIF($14,''),NULLIF($15,''),$16)
		ON CONFLICT (tmdb_id, (CASE WHEN media_type IN ('series', 'tv') THEN 'series' ELSE media_type END)) WHERE title_id <> ''
		DO NOTHING`,
		w.ID, tmdb, w.MediaType, w.Title, year, w.PosterURL, w.RequestedBy, status, w.Detail, w.TitleID,
		w.Approval, w.DecidedBy, w.DecidedAt, w.RequestedByName, w.RequestedVia, w.TitleSource)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrExists
	}
	return nil
}

// ErrDecided: a request's approval is not what a decision on it was made
// from — another decided it first (DecidedError).
var ErrDecided = errors.New("decided otherwise meanwhile")

// DecidedError is a decision refused because the request's approval was not
// what it was decided from: its approval now, and who decided it.
type DecidedError struct {
	Approval, By string
}

func (e *DecidedError) Error() string {
	if e.By == "" {
		return "the request is " + e.Approval + " now"
	}
	return "the request is " + e.Approval + " now, by " + e.By
}

func (e *DecidedError) Is(target error) bool { return target == ErrDecided }

// DecideWanted records an admin's word on a request — approved or declined —
// and who said it, if its approval is still from: of two decisions on a
// request at once, one is recorded, and the other answers a DecidedError
// saying what the request is now.
func (s *Store) DecideWanted(ctx context.Context, id, from, approval, by string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE wanted_items SET approval = $2, decided_by = $3, decided_at = now(), updated_at = now(), wait_reason = '', wait_code = '', wait_data = '{}'
		 WHERE id = $1 AND approval = $4 AND approval <> $2`,
		id, approval, by, from)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	w, err := s.GetWanted(ctx, id)
	if err != nil {
		return err
	}
	return &DecidedError{Approval: w.Approval, By: w.DecidedBy}
}

// SetRequester records who asked for a request, by name, and where it came
// from ("" for none), in place of what it said; ErrNotFound for no such
// request. The subject that made it stays, and so does when it last changed.
func (s *Store) SetRequester(ctx context.Context, id, name, via string) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE wanted_items SET requested_by_name = NULLIF($2,''), requested_via = NULLIF($3,'') WHERE id = $1`, id, name, via)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// FindRequestFor returns the newest request for a TMDB id whose media type is
// one of kinds, or ErrNotFound: asking for a title again finds the request
// there is.
func (s *Store) FindRequestFor(ctx context.Context, tmdbID int64, kinds []string) (Wanted, error) {
	w, err := scanWanted(s.pool.QueryRow(ctx,
		`SELECT `+wantedCols+` FROM wanted_items WHERE tmdb_id = $1 AND media_type = ANY($2)
		  ORDER BY requested_at DESC LIMIT 1`, tmdbID, nonNil(kinds)))
	if errors.Is(err, pgx.ErrNoRows) {
		return Wanted{}, ErrNotFound
	}
	return w, err
}

// LinkWanted records the title a request follows, with the status and detail
// it reads as when nothing more is known, and its approval (decided by whom,
// when it is approved at once).
func (s *Store) LinkWanted(ctx context.Context, id, titleID, status, detail, approval, by string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE wanted_items SET title_id = $2, status = $3, detail = $4, approval = $5,
		       decided_by = $6, decided_at = CASE WHEN $6 = '' THEN NULL ELSE now() END, updated_at = now()
		 WHERE id = $1`,
		id, titleID, status, clipText(detail), approval, by)
	return err
}

func (s *Store) ListWanted(ctx context.Context) ([]Wanted, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+wantedCols+` FROM wanted_items ORDER BY requested_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Wanted
	for rows.Next() {
		w, err := scanWanted(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *Store) GetWanted(ctx context.Context, id string) (Wanted, error) {
	w, err := scanWanted(s.pool.QueryRow(ctx, `SELECT `+wantedCols+` FROM wanted_items WHERE id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Wanted{}, ErrNotFound
	}
	return w, err
}

// FindWantedByTMDB returns the newest non-terminal request for a tmdb id (used
// by the slot status feed + fulfillment matching).
func (s *Store) FindWantedByTMDB(ctx context.Context, tmdbID int64) (Wanted, error) {
	w, err := scanWanted(s.pool.QueryRow(ctx,
		`SELECT `+wantedCols+` FROM wanted_items WHERE tmdb_id=$1 ORDER BY requested_at DESC LIMIT 1`, tmdbID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Wanted{}, ErrNotFound
	}
	return w, err
}

// FindWantedByItemID resolves the request a catalog item belongs to (set during
// ingest) — used to mark fulfillment on catalog.item.packaged.
func (s *Store) FindWantedByItemID(ctx context.Context, itemID string) (Wanted, error) {
	w, err := scanWanted(s.pool.QueryRow(ctx,
		`SELECT `+wantedCols+` FROM wanted_items WHERE item_id=$1 ORDER BY updated_at DESC LIMIT 1`, itemID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Wanted{}, ErrNotFound
	}
	return w, err
}

// DeleteWanted removes a request, with who asked for it and the "ready"
// notices not posted yet.
func (s *Store) DeleteWanted(ctx context.Context, id string) error {
	var n int
	err := s.pool.QueryRow(ctx, `
		WITH gone AS (DELETE FROM wanted_items WHERE id = $1 RETURNING id),
		     askers AS (DELETE FROM wanted_askers WHERE wanted_id IN (SELECT id FROM gone)),
		     notices AS (DELETE FROM request_notices WHERE wanted_id IN (SELECT id FROM gone) AND posted_at IS NULL)
		SELECT count(*) FROM gone`, id).Scan(&n)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetStatus updates status + detail (+ optional item id) and stamps updated_at.
func (s *Store) SetStatus(ctx context.Context, id, status, detail string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE wanted_items SET status=$2, detail=$3, updated_at=now() WHERE id=$1`, id, status, detail)
	return err
}

func (s *Store) SetItemID(ctx context.Context, id, itemID string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE wanted_items SET item_id=$2, updated_at=now() WHERE id=$1`, id, itemID)
	return err
}

// FindWantedByClientJob resolves the wanted id a client job's events stand for
// when they carry none — a job a restarted gateway adopted: the grab the job
// belongs to now (JobOwner), a request's or a target grab's, whose id the
// gateway echoes as the wanted id too. A job id counts only with its client:
// another client may number a job the same.
func (s *Store) FindWantedByClientJob(ctx context.Context, adapter, clientJobID string) (string, error) {
	owner, err := s.JobOwner(ctx, adapter, clientJobID)
	if err != nil {
		return "", err
	}
	return owner.WantedID, nil
}

func (s *Store) RecordGrab(ctx context.Context, wantedID, adapter, clientJobID, source string) error {
	return s.RecordGrabRelease(ctx, Grab{
		WantedID: wantedID, Adapter: adapter, ClientJobID: clientJobID, Source: source,
	})
}

// Grab is one hand-off of a release to a download client, including which
// release won so the console can show it long after the search is gone.
type Grab struct {
	WantedID     string    `json:"wantedId"`
	Adapter      string    `json:"adapter"`
	ClientJobID  string    `json:"clientJobId"`
	Source       string    `json:"source"`
	ReleaseTitle string    `json:"releaseTitle"`
	Indexer      string    `json:"indexer"`
	Protocol     string    `json:"protocol"`
	SizeBytes    int64     `json:"sizeBytes"`
	Seeders      *int32    `json:"seeders"`
	Reason       string    `json:"reason"`
	CreatedAt    time.Time `json:"createdAt"`

	// Provenance. Source above is always the REDACTED link; the full one,
	// which carries the search source's credential, only ever exists sealed.
	IndexerID   *int64 `json:"indexerId,omitempty"`
	ReleaseGUID string `json:"releaseGuid,omitempty"`
	SourceCT    []byte `json:"-"`
	SourceKID   string `json:"-"`
}

// GrabAAD is the secretbox binding for a grab's sealed source link. The
// request's id is part of it, so grabs of two requests on one job id a client
// gave again are never bound alike.
func GrabAAD(wantedID, adapter, clientJobID string) (table, id, field string) {
	return "grabs", wantedID + ":" + adapter + ":" + clientJobID, "source"
}

// RecordGrabRelease stores the grab together with the chosen release. A
// request handed to the same client job again — a job id the client gave
// again — is a new hand-over: the row is that one's, made now, so the job is
// the request's again (JobOwner).
func (s *Store) RecordGrabRelease(ctx context.Context, g Grab) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO grabs (wanted_id, adapter, client_job_id, source,
		                    release_title, indexer, protocol, size_bytes, seeders, reason,
		                    indexer_id, release_guid, source_ct, source_kid)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		 ON CONFLICT (wanted_id, adapter, client_job_id) DO UPDATE
		    SET source = EXCLUDED.source, release_title = EXCLUDED.release_title, indexer = EXCLUDED.indexer,
		        protocol = EXCLUDED.protocol, size_bytes = EXCLUDED.size_bytes, seeders = EXCLUDED.seeders,
		        reason = EXCLUDED.reason, indexer_id = EXCLUDED.indexer_id, release_guid = EXCLUDED.release_guid,
		        source_ct = EXCLUDED.source_ct, source_kid = EXCLUDED.source_kid, created_at = now()`,
		g.WantedID, g.Adapter, g.ClientJobID, g.Source,
		g.ReleaseTitle, g.Indexer, g.Protocol, g.SizeBytes, g.Seeders, g.Reason,
		g.IndexerID, g.ReleaseGUID, g.SourceCT, g.SourceKID)
	return err
}

// LatestGrab returns the most recent grab for a request (the release the user
// is currently waiting on), or ErrNotFound.
func (s *Store) LatestGrab(ctx context.Context, wantedID string) (Grab, error) {
	var g Grab
	err := s.pool.QueryRow(ctx,
		`SELECT wanted_id, adapter, client_job_id, source, release_title, indexer,
		        protocol, size_bytes, seeders, reason, created_at
		   FROM grabs WHERE wanted_id=$1 ORDER BY created_at DESC LIMIT 1`, wantedID).
		Scan(&g.WantedID, &g.Adapter, &g.ClientJobID, &g.Source, &g.ReleaseTitle, &g.Indexer,
			&g.Protocol, &g.SizeBytes, &g.Seeders, &g.Reason, &g.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Grab{}, ErrNotFound
	}
	return g, err
}

// Download is the live (or final) state of one client job.
type Download struct {
	Adapter     string     `json:"adapter"`
	ClientJobID string     `json:"clientJobId"`
	WantedID    string     `json:"wantedId"`
	Title       string     `json:"title"`
	State       string     `json:"state"`
	NativeState string     `json:"nativeState"`
	ProgressPct float64    `json:"progressPct"`
	BytesDone   int64      `json:"bytesDone"`
	BytesTotal  int64      `json:"bytesTotal"`
	SpeedBps    int64      `json:"speedBps"`
	EtaSec      *int32     `json:"etaSec"`
	Seeders     *int32     `json:"seeders"`
	Leechers    *int32     `json:"leechers"`
	Health      *int32     `json:"health"`
	Error       string     `json:"error"`
	StartedAt   time.Time  `json:"startedAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	FinishedAt  *time.Time `json:"finishedAt"`
	// ImportStopped is set while the download's import stopped — it failed
	// too often, or the catalog refused it —: an admin may start it again.
	ImportStopped bool `json:"importStopped,omitempty"`
	// TitleID is the tracked title a download of a target grab is bound to;
	// "" for a request's download, and where the grab is gone.
	TitleID string `json:"titleId,omitempty"`
}

// UpsertDownload records the newest telemetry for a client job and returns the
// merged row.
//
// Merge rules exist because the events are NOT uniform: progress carries full
// telemetry, while completed/failed carry almost none. Overwriting blindly
// would zero a finished download's numbers — and since the gateway stops
// tracking a job once it is terminal, nothing would ever repair it. So:
//   - terminal events keep the telemetry the progress stream accumulated
//     (completed additionally pins 100% / full bytes);
//   - "unknown" (NULL) peer counts never overwrite a known value;
//   - a terminal row is absorbing: a late progress message cannot resurrect it.
//
// Those rules are for one download. A client may give a job id again once it
// forgot the download that had it (see JobOwner): an event that names another
// wanted id than an ended row's is a new download on that id, and replaces
// the row — its own title and telemetry, started now — instead of being
// absorbed by it or merged into it. Only a grab made after the row ended can
// be that new download: a late event of an older grab — or of a grab acquire
// does not know — is absorbed, and never brings an ended row back to running.
// A row that names no grab (NULL) is another's than any grab an event names.
func (s *Store) UpsertDownload(ctx context.Context, d Download) (Download, error) {
	terminal := d.State == "completed" || d.State == "failed"
	// What a new row of a terminal event holds: what the merge pins on a row
	// the progress stream filled.
	if d.State == "completed" {
		d.ProgressPct, d.BytesDone = 100, max(d.BytesDone, d.BytesTotal)
	}
	if terminal {
		d.SpeedBps, d.EtaSec = 0, nil
	}
	// replaces is true when the event is a new download on the job's id: the
	// row ended, and the event names another wanted id, of a grab made after
	// the row ended (named: when the grab the event names was made).
	const replaces = `(downloads.state IN ('completed','failed','cancelled') AND $3 <> ''
	                   AND downloads.wanted_id IS DISTINCT FROM $3
	                   AND (SELECT at FROM named) > COALESCE(downloads.finished_at, downloads.updated_at))`
	row := s.pool.QueryRow(ctx,
		`WITH named AS (
		   SELECT max(created_at) AS at FROM (
		     SELECT created_at FROM target_grabs WHERE id = $3
		     UNION ALL
		     SELECT created_at FROM grabs WHERE wanted_id = $3 AND adapter = $1 AND client_job_id = $2) made)
		 INSERT INTO downloads (adapter, client_job_id, wanted_id, title, state, native_state,
		                        progress_pct, bytes_done, bytes_total, speed_bps, eta_sec,
		                        seeders, leechers, health, error, updated_at, finished_at)
		 VALUES ($1,$2,NULLIF($3,''),$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,now(),
		         CASE WHEN $16 THEN now() ELSE NULL END)
		 ON CONFLICT (adapter, client_job_id) DO UPDATE SET
		   wanted_id   = COALESCE(NULLIF(EXCLUDED.wanted_id,''), downloads.wanted_id),
		   title       = CASE WHEN EXCLUDED.title <> '' OR `+replaces+` THEN EXCLUDED.title ELSE downloads.title END,
		   state       = EXCLUDED.state,
		   native_state= CASE WHEN EXCLUDED.native_state <> '' OR `+replaces+` THEN EXCLUDED.native_state
		                      ELSE downloads.native_state END,
		   progress_pct= CASE WHEN NOT $16 OR `+replaces+` THEN EXCLUDED.progress_pct
		                      WHEN EXCLUDED.state = 'completed' THEN 100
		                      ELSE downloads.progress_pct END,
		   bytes_done  = CASE WHEN NOT $16 OR `+replaces+` THEN EXCLUDED.bytes_done
		                      WHEN EXCLUDED.state = 'completed'
		                        THEN GREATEST(downloads.bytes_done, downloads.bytes_total, EXCLUDED.bytes_total)
		                      ELSE downloads.bytes_done END,
		   bytes_total = CASE WHEN EXCLUDED.bytes_total > 0 OR `+replaces+` THEN EXCLUDED.bytes_total
		                      ELSE downloads.bytes_total END,
		   speed_bps   = CASE WHEN $16 THEN 0 ELSE EXCLUDED.speed_bps END,
		   eta_sec     = CASE WHEN $16 THEN NULL ELSE EXCLUDED.eta_sec END,
		   seeders     = CASE WHEN `+replaces+` THEN EXCLUDED.seeders ELSE COALESCE(EXCLUDED.seeders, downloads.seeders) END,
		   leechers    = CASE WHEN `+replaces+` THEN EXCLUDED.leechers ELSE COALESCE(EXCLUDED.leechers, downloads.leechers) END,
		   health      = CASE WHEN `+replaces+` THEN EXCLUDED.health ELSE COALESCE(EXCLUDED.health, downloads.health) END,
		   error       = CASE WHEN EXCLUDED.error <> '' OR `+replaces+` THEN EXCLUDED.error ELSE downloads.error END,
		   started_at  = CASE WHEN `+replaces+` THEN now() ELSE downloads.started_at END,
		   updated_at  = now(),
		   finished_at = CASE WHEN `+replaces+` THEN EXCLUDED.finished_at
		                      ELSE COALESCE(downloads.finished_at, EXCLUDED.finished_at) END
		 WHERE downloads.state NOT IN ('completed','failed') OR $16 OR `+replaces+`
		 RETURNING adapter, client_job_id, COALESCE(wanted_id,''), title, state, native_state,
		           progress_pct, bytes_done, bytes_total, speed_bps, eta_sec,
		           seeders, leechers, health, error, started_at, updated_at, finished_at`,
		d.Adapter, d.ClientJobID, d.WantedID, d.Title, d.State, d.NativeState,
		d.ProgressPct, d.BytesDone, d.BytesTotal, d.SpeedBps, d.EtaSec,
		d.Seeders, d.Leechers, d.Health, d.Error, terminal)

	var out Download
	err := row.Scan(&out.Adapter, &out.ClientJobID, &out.WantedID, &out.Title, &out.State,
		&out.NativeState, &out.ProgressPct, &out.BytesDone, &out.BytesTotal, &out.SpeedBps,
		&out.EtaSec, &out.Seeders, &out.Leechers, &out.Health, &out.Error,
		&out.StartedAt, &out.UpdatedAt, &out.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		// The WHERE guard suppressed the update (a stale progress message for an
		// already-finished job). Report the row as it stands.
		return s.GetDownload(ctx, d.Adapter, d.ClientJobID)
	}
	return out, err
}

// QualityProfile is a named definition of what "good" means, stored as JSON so
// the shape can grow without a migration per field.
type QualityProfile struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	IsDefault bool            `json:"isDefault"`
	Config    release.Profile `json:"config"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// ListProfiles returns every profile, default first.
func (s *Store) ListProfiles(ctx context.Context) ([]QualityProfile, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, name, is_default, config, updated_at FROM quality_profiles
		  ORDER BY is_default DESC, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QualityProfile{}
	for rows.Next() {
		var p QualityProfile
		if err := rows.Scan(&p.ID, &p.Name, &p.IsDefault, &p.Config, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DefaultProfile returns the profile ranking uses. A missing row is not an
// error — scoring falls back to the built-in defaults so search never breaks.
func (s *Store) DefaultProfile(ctx context.Context) release.Profile {
	var cfg release.Profile
	err := s.pool.QueryRow(ctx,
		`SELECT config FROM quality_profiles WHERE is_default ORDER BY updated_at DESC LIMIT 1`).
		Scan(&cfg)
	if err != nil {
		return release.DefaultProfile()
	}
	return cfg
}

// SaveProfile creates or updates a profile. Making one the default clears the
// flag on the others, so the partial unique index is never violated.
func (s *Store) SaveProfile(ctx context.Context, p QualityProfile) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if p.IsDefault {
		if _, err := tx.Exec(ctx,
			`UPDATE quality_profiles SET is_default = false WHERE id <> $1`, p.ID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO quality_profiles (id, name, is_default, config, updated_at)
		 VALUES ($1,$2,$3,$4,now())
		 ON CONFLICT (id) DO UPDATE SET
		   name = EXCLUDED.name, is_default = EXCLUDED.is_default,
		   config = EXCLUDED.config, updated_at = now()`,
		p.ID, p.Name, p.IsDefault, p.Config); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeleteProfile removes a profile. The default one is kept — ranking needs it.
func (s *Store) DeleteProfile(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM quality_profiles WHERE id=$1 AND NOT is_default`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrDefaultProfile
	}
	return nil
}

// GetDownload returns one client job's row: the newest download's under that
// id, as UpsertDownload keeps it.
func (s *Store) GetDownload(ctx context.Context, adapter, clientJobID string) (Download, error) {
	var d Download
	err := s.pool.QueryRow(ctx,
		`SELECT adapter, client_job_id, COALESCE(wanted_id,''), title, state, native_state,
		        progress_pct, bytes_done, bytes_total, speed_bps, eta_sec,
		        seeders, leechers, health, error, started_at, updated_at, finished_at
		   FROM downloads WHERE adapter=$1 AND client_job_id=$2`, adapter, clientJobID).
		Scan(&d.Adapter, &d.ClientJobID, &d.WantedID, &d.Title, &d.State, &d.NativeState,
			&d.ProgressPct, &d.BytesDone, &d.BytesTotal, &d.SpeedBps, &d.EtaSec,
			&d.Seeders, &d.Leechers, &d.Health, &d.Error, &d.StartedAt, &d.UpdatedAt, &d.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Download{}, ErrNotFound
	}
	return d, err
}

// ListDownloads returns active downloads first, then recently finished ones.
func (s *Store) ListDownloads(ctx context.Context, limit int) ([]Download, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx,
		`SELECT adapter, client_job_id, COALESCE(wanted_id,''), title, state, native_state,
		        progress_pct, bytes_done, bytes_total, speed_bps, eta_sec,
		        seeders, leechers, health, error, started_at, updated_at, finished_at,
		        EXISTS (SELECT 1 FROM imports i WHERE i.adapter = d.adapter AND i.client_job_id = d.client_job_id
		                   AND i.wanted_id = d.wanted_id AND i.state = 'failed'),
		        COALESCE((SELECT g.title_id FROM target_grabs g WHERE g.id = d.wanted_id), '')
		   FROM downloads d
		  ORDER BY (state IN ('queued','downloading','paused')) DESC, updated_at DESC
		  LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Download{}
	for rows.Next() {
		var d Download
		if err := rows.Scan(&d.Adapter, &d.ClientJobID, &d.WantedID, &d.Title, &d.State,
			&d.NativeState, &d.ProgressPct, &d.BytesDone, &d.BytesTotal, &d.SpeedBps,
			&d.EtaSec, &d.Seeders, &d.Leechers, &d.Health, &d.Error,
			&d.StartedAt, &d.UpdatedAt, &d.FinishedAt, &d.ImportStopped, &d.TitleID); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ActiveDownloadFor returns the in-flight download for a request, if any.
func (s *Store) ActiveDownloadFor(ctx context.Context, wantedID string) (Download, error) {
	var d Download
	err := s.pool.QueryRow(ctx,
		`SELECT adapter, client_job_id, COALESCE(wanted_id,''), title, state, native_state,
		        progress_pct, bytes_done, bytes_total, speed_bps, eta_sec,
		        seeders, leechers, health, error, started_at, updated_at, finished_at
		   FROM downloads WHERE wanted_id=$1
		  ORDER BY (state IN ('queued','downloading','paused')) DESC, updated_at DESC LIMIT 1`, wantedID).
		Scan(&d.Adapter, &d.ClientJobID, &d.WantedID, &d.Title, &d.State, &d.NativeState,
			&d.ProgressPct, &d.BytesDone, &d.BytesTotal, &d.SpeedBps, &d.EtaSec,
			&d.Seeders, &d.Leechers, &d.Health, &d.Error, &d.StartedAt, &d.UpdatedAt, &d.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Download{}, ErrNotFound
	}
	return d, err
}

// SetDownloadError says why on a client job's row, while it is still the
// download of wantedID: what an admin reads in the console's downloads.
func (s *Store) SetDownloadError(ctx context.Context, adapter, clientJobID, wantedID, why string) error {
	_, err := s.pool.Exec(ctx, `UPDATE downloads SET error = $4, updated_at = now()
		 WHERE adapter = $1 AND client_job_id = $2 AND wanted_id = $3`, adapter, clientJobID, wantedID, why)
	return err
}

// DeleteDownload drops a job row (used when a download is cancelled). The row
// under the id is the newest download's, the one the client holds under it
// now: the one cancelled.
func (s *Store) DeleteDownload(ctx context.Context, adapter, clientJobID string) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM downloads WHERE adapter=$1 AND client_job_id=$2`, adapter, clientJobID)
	return err
}
