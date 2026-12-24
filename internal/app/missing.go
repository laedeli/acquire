package app

import (
	"context"
	"log"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// The missing view says of an aired episode that is not searched yet when it
// will be (searchedFrom). An episode counts as aired from its window on, while
// an automatic grab takes it from openAt on: the air delay later, or the stamp
// delay after its broadcast. Only rows whose window opened less than the
// longest such wait ago can still be inside it, so only those need their
// target and title read (store.TargetsAndTitles, two queries for the list).

// searchWaitReach is how long after its window an episode can still be waiting
// for its search: the longest air delay, or a broadcast of the longest length
// and the stamp delay after it, and three days for a broadcast hour that falls
// on the day after the window's day.
func searchWaitReach(pol SearchSettings) time.Duration {
	wait := MaxAirDelayHours * time.Hour
	if after := store.RuntimeMost*time.Minute + pol.stampDelay(); after > wait {
		wait = after
	}
	return wait + 72*time.Hour
}

// searchWaiters are the ids of the targets and titles of the rows that can
// still be waiting for their search: wanted episodes whose window opened less
// than searchWaitReach ago. Only those are read.
func searchWaiters(rows []store.MissingRow, now time.Time, pol SearchSettings) (targetIDs, titleIDs []string) {
	since := now.Add(-searchWaitReach(pol))
	for _, r := range rows {
		if r.Kind == "episode" && r.State == store.TargetWanted && r.WindowAt != nil && r.WindowAt.After(since) {
			targetIDs, titleIDs = append(targetIDs, r.TargetID), append(titleIDs, r.TitleID)
		}
	}
	return targetIDs, titleIDs
}

// MissingSeenBy is the backlog's rows as by may read them: another system's
// own text, in a row's detail, its cause and its search note, is an admin's to
// see alone (store.PlainLine). The rows given are left as they are.
func MissingSeenBy(rows []store.MissingRow, by Requester) []store.MissingRow {
	if by.Admin {
		return rows
	}
	out := make([]store.MissingRow, len(rows))
	copy(out, rows)
	for i := range out {
		out[i].Detail, out[i].Cause = store.PlainLine(out[i].Detail), out[i].Cause.WithoutText()
		out[i].SearchDetail = store.PlainSearchNote(out[i].SearchOutcome, out[i].SearchDetail)
	}
	return out
}

// Missing lists the backlog (store.Store.Missing) with, of each episode that is
// wanted and counts as aired but is not open to an automatic grab yet, the
// moment it is (searchedFrom). The moment is not worth a failed list: where the
// targets and titles cannot be read the rows go without it.
func (s *Service) Missing(ctx context.Context, limit int) ([]store.MissingRow, error) {
	rows, err := s.st.Missing(ctx, limit)
	if err != nil {
		return nil, err
	}
	pol := s.grabPolicy(ctx)
	if !pol.GrabsAnything() {
		return rows, nil
	}
	now := s.now()
	targetIDs, titleIDs := searchWaiters(rows, now, pol)
	if len(targetIDs) == 0 {
		return rows, nil
	}
	targets, titles, err := s.st.TargetsAndTitles(ctx, targetIDs, titleIDs)
	if err != nil {
		log.Printf("acquire: the targets of the missing list, for when each is searched from: %v", err)
		return rows, nil
	}
	for i := range rows {
		t, okT := targets[rows[i].TargetID]
		title, okI := titles[rows[i].TitleID]
		if okT && okI {
			rows[i].SearchedFrom = grabOpensAt(title, t, autoGrabsFor(title, pol), pol, now)
		}
	}
	return rows, nil
}
