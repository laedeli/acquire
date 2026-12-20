package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Requests a rule approved.
//
// A rule is a part of the "requests" settings document; what it approved is
// kept with the request (RuleName, RuleLimits) and in rule_approvals, which a
// rule's weekly limit counts: every approval a rule made for a person in the
// last RuleWeek, whatever became of the request since.

// RuleWeek is the span a rule's weekly limit counts approvals in.
const RuleWeek = 7 * 24 * time.Hour

// RequestSettingsKey is the acquire_settings row the rules are a part of.
const RequestSettingsKey = "requests"

// ErrRulesChanged: the rules changed since they were read — a rule switched
// off, a person taken off it —, so an approval by them is not made: they are
// read again.
var ErrRulesChanged = errors.New("the rules changed since they were read")

// OverWeekError is an approval a rule's weekly limit refused: the person had
// Count approvals by a rule in the last week, the rule allows Limit.
type OverWeekError struct{ Count, Limit int }

func (e *OverWeekError) Error() string {
	return fmt.Sprintf("%d approved by a rule in the last seven days, the rule allows %d", e.Count, e.Limit)
}

// RuleApproval is an approval of a request by a rule, for the person Sub:
// made under the rules of the settings' Revision (0: none stored), within
// PerWeek approvals by any rule of that person's in the last RuleWeek.
type RuleApproval struct {
	WantedID string
	Sub      string
	RuleID   string
	RuleName string
	PerWeek  int
	Revision int64
	Limits   RuleLimits
}

// ApproveByRule approves a request awaiting approval by a rule, at once:
// one person's approvals are made one at a time, so two requests at once
// cannot both pass a weekly limit only one fits under; the rules must be the
// revision the approval was decided by (ErrRulesChanged), the person's
// approvals in the last week fewer than PerWeek (OverWeekError), and the
// request still awaiting (DecidedError). Nothing is written but by all three.
func (s *Store) ApproveByRule(ctx context.Context, a RuleApproval) error {
	if a.Sub == "" || a.RuleID == "" || a.PerWeek <= 0 {
		return fmt.Errorf("an approval by a rule needs a person, a rule and a weekly limit")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('acquire:rule-approvals:' || $1, 0))`, a.Sub); err != nil {
		return err
	}
	// Shared with the settings' write (PutSetting holds the row for update):
	// a change of the rules made meanwhile is seen, one being made is waited
	// for.
	var rev int64
	err = tx.QueryRow(ctx, `SELECT revision FROM acquire_settings WHERE key = $1 FOR SHARE`, RequestSettingsKey).Scan(&rev)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if rev != a.Revision {
		return ErrRulesChanged
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM rule_approvals WHERE sub = $1 AND at > now() - $2::interval`,
		a.Sub, fmt.Sprintf("%d seconds", int64(RuleWeek/time.Second))).Scan(&n); err != nil {
		return err
	}
	if n >= a.PerWeek {
		return &OverWeekError{Count: n, Limit: a.PerWeek}
	}
	tag, err := tx.Exec(ctx, `
		UPDATE wanted_items SET approval = 'approved', decided_by = $2, decided_at = now(), updated_at = now(),
		       rule_name = $3, rule_max_seasons = $4, rule_max_size_mb = $5, rule_max_resolution = $6, wait_reason = '', wait_code = '', wait_data = '{}'
		 WHERE id = $1 AND approval = 'awaiting'`,
		a.WantedID, RuleDecider+a.RuleID, a.RuleName, a.Limits.MaxSeasons, a.Limits.MaxSizeMb, a.Limits.MaxResolution)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		_ = tx.Rollback(ctx)
		w, err := s.GetWanted(ctx, a.WantedID)
		if err != nil {
			return err
		}
		return &DecidedError{Approval: w.Approval, By: w.DecidedBy}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO rule_approvals (wanted_id, sub, rule_id, rule_name) VALUES ($1, $2, $3, $4)`,
		a.WantedID, a.Sub, a.RuleID, a.RuleName); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RuleApprovalsOf counts the approvals a rule made for a person in the last
// RuleWeek.
func (s *Store) RuleApprovalsOf(ctx context.Context, sub string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM rule_approvals WHERE sub = $1 AND at > now() - $2::interval`,
		sub, fmt.Sprintf("%d seconds", int64(RuleWeek/time.Second))).Scan(&n)
	return n, err
}

// WaitsFor records why a request awaiting approval waits for an admin: the
// cause as a code with its values, and the sentence the built detail of the
// request embeds; nothing of one that does not await, nor of one that waits
// for it already.
func (s *Store) WaitsFor(ctx context.Context, id string, why Wait, text string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE wanted_items SET wait_reason = $2, wait_code = $3, wait_data = $4::jsonb
		 WHERE id = $1 AND approval = 'awaiting' AND (wait_reason <> $2 OR wait_code <> $3 OR wait_data <> $4::jsonb)`,
		id, clipText(text), string(why.Code), why.data())
	return err
}

// HoldRuleApproval takes back a rule's approval of a request — it awaits an
// admin's approval again, saying why (as WaitsFor does) — and reports whether
// it did: never of a request an admin approved, nor of one not approved.
func (s *Store) HoldRuleApproval(ctx context.Context, id string, why Wait, text string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE wanted_items SET approval = 'awaiting', decided_by = '', decided_at = NULL, wait_reason = $2, wait_code = $4,
		       wait_data = $5::jsonb, updated_at = now()
		 WHERE id = $1 AND approval = 'approved' AND starts_with(decided_by, $3)`,
		id, clipText(text), RuleDecider, string(why.Code), why.data())
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// RuleLimitsOf is the request a rule's approval alone has a title wanted
// under, with the limits it approved it under: ok false where an admin
// approved a request for the title, or acquire monitored it before a request
// followed it — what is grabbed of it is then no rule's to limit.
func (s *Store) RuleLimitsOf(ctx context.Context, titleID string) (Wanted, bool, error) {
	w, err := scanWanted(s.pool.QueryRow(ctx, `
		SELECT `+wantedCols+` FROM wanted_items w
		 WHERE w.title_id = $1 AND w.approval = 'approved' AND starts_with(w.decided_by, $2)
		   AND NOT EXISTS (SELECT 1 FROM wanted_items o WHERE o.title_id = $1 AND o.approval = 'approved' AND NOT starts_with(o.decided_by, $2))
		   AND NOT COALESCE((SELECT t.pre_monitored FROM titles t WHERE t.id = $1), false)
		 ORDER BY w.requested_at LIMIT 1`, titleID, RuleDecider))
	if errors.Is(err, pgx.ErrNoRows) {
		return Wanted{}, false, nil
	}
	return w, err == nil, err
}

// GrabGate is what an automatic grab of a title must know first, read at
// one moment: whether its request awaits an admin (Held), whether acquire
// watches it (Monitored), and — where a rule's approval alone wants it, as
// RuleLimitsOf finds it — that request's id and the rule's size and picture
// limits (WantedID "" for none).
type GrabGate struct {
	Held, Monitored bool
	WantedID        string
	Limits          RuleLimits
}

// GrabGateOf reads a title's GrabGate in one statement, so a hold another
// pass makes is seen in all of it or none. ErrNotFound for no such title.
func (s *Store) GrabGateOf(ctx context.Context, titleID string) (GrabGate, error) {
	var g GrabGate
	err := s.pool.QueryRow(ctx, `
		SELECT `+heldForApprovalSQL+`, t.monitored,
		       COALESCE(r.id, ''), COALESCE(r.rule_max_size_mb, 0), COALESCE(r.rule_max_resolution, '')
		  FROM titles t
		  LEFT JOIN LATERAL (
		    SELECT w.id, w.rule_max_size_mb, w.rule_max_resolution FROM wanted_items w
		     WHERE w.title_id = t.id AND w.approval = 'approved' AND starts_with(w.decided_by, $2)
		       AND NOT EXISTS (SELECT 1 FROM wanted_items o WHERE o.title_id = t.id AND o.approval = 'approved' AND NOT starts_with(o.decided_by, $2))
		       AND NOT COALESCE(t.pre_monitored, false)
		     ORDER BY w.requested_at LIMIT 1) r ON true
		 WHERE t.id = $1`, titleID, RuleDecider).Scan(&g.Held, &g.Monitored, &g.WantedID, &g.Limits.MaxSizeMb, &g.Limits.MaxResolution)
	if errors.Is(err, pgx.ErrNoRows) {
		return GrabGate{}, ErrNotFound
	}
	return g, err
}

// Person is someone who asked for a request, by subject, with the name
// acquire last saw them by ("" for none).
type Person struct {
	Sub  string `json:"sub"`
	Name string `json:"name"`
}

// PeopleWhoAsked are the people who asked for a request with their own
// token — a request an admin handed over on someone's behalf names nobody of
// the platform —, by the name last seen, limit at the most.
func (s *Store) PeopleWhoAsked(ctx context.Context, limit int) ([]Person, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT sub, COALESCE(name, '') FROM (
		  SELECT DISTINCT ON (sub) sub, name, at FROM (
		    SELECT sub, NULLIF(name, '') AS name, asked_at AS at FROM wanted_askers
		    UNION ALL
		    SELECT requested_by, NULLIF(requested_by_name, ''), requested_at FROM wanted_items
		     WHERE requested_by <> '' AND COALESCE(requested_via, '') = '' AND NOT askers_kept
		  ) seen ORDER BY sub, (name IS NULL), at DESC
		) people ORDER BY lower(COALESCE(name, sub)), sub LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Person{}
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.Sub, &p.Name); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
