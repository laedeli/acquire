package app

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// The words a person made a request with, where TMDB never named its title,
// are theirs and an admin's to read (ConsoleViews). Beside the requests,
// they reach two more places everyone signed in reads: the name of a client
// job grabbed for a request from before follows existed — which the gateway
// reports back as the download's name, in /api/downloads and the event
// stream —, and the titles a request made before acquire stopped naming
// them so (titleWords), which the series, missing and calendar views show.

// requestJobName is what a client job grabbed for request w is named: the release's
// name where there is one, TMDB's name of the title, else the request's id —
// never the words a person made it with.
func requestJobName(w store.Wanted, release string) string {
	switch {
	case release != "":
		return release
	case w.TitleSource == store.TitleSourceTMDB && w.Title != "":
		return w.Title
	}
	return "request " + w.ID
}

// downloadWords is what a download of request w is called for by: its own
// name, but where that is the words the request was made with, neutral
// words to anyone but its writer and an admin.
func downloadWords(name string, w store.Wanted, by *Requester) string {
	if name == "" || w.TitleSource == store.TitleSourceTMDB || name != w.Title {
		return name
	}
	if by != nil && (by.Admin || (by.Sub != "" && by.Sub == w.RequestedBy)) {
		return name
	}
	return neutralTitleTheirs
}

// DownloadSeenBy is a download with its error as by may read it: the
// catalog's words in it are an admin's to see alone (store.PlainLine).
func DownloadSeenBy(d store.Download, by Requester) store.Download {
	if !by.Admin {
		d.Error = store.PlainLine(d.Error)
	}
	return d
}

// DownloadsSeenBy are the downloads as by may read them (Downloads): one
// named after the words its request was made with reads neutral words to
// anyone but their writer and an admin, and why one failed is told in plain
// words to anyone but an admin (DownloadSeenBy).
func (s *Service) DownloadsSeenBy(ctx context.Context, limit int, by Requester) ([]store.Download, error) {
	out, err := s.Downloads(ctx, limit)
	if err != nil || by.Admin {
		return out, err
	}
	for i := range out {
		out[i] = DownloadSeenBy(out[i], by)
	}
	// a title by may not be told the library holds has no downloads to them
	if out, err = s.downloadsOf(ctx, out, by); err != nil {
		return nil, err
	}
	var ids []string
	for _, d := range out {
		if d.WantedID != "" && !store.IsTargetGrab(d.WantedID) {
			ids = append(ids, d.WantedID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	wanted, err := s.st.WantedByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i, d := range out {
		if w, ok := wanted[d.WantedID]; ok {
			out[i].Title = downloadWords(d.Title, w, &by)
		}
	}
	return out, nil
}

// wordsPassEvery is how often the pass over the titles called by a
// person's words runs again while TMDB could not say for some of them.
const wordsPassEvery = time.Hour

// RunWordsPass renames, at start, the titles a request made that are still
// called by the words that request was made with: by TMDB's name where TMDB
// names the title, else neutral words with no year — TMDB off, not knowing
// the id, naming it with nothing to show. Where TMDB fails or is slow, those
// titles are looked at again every wordsPassEvery until none is left. Safe
// to run twice: a title it renamed is called by its words no more.
func (s *Service) RunWordsPass(ctx context.Context) {
	if s.st == nil {
		return
	}
	for {
		left := s.wordsPass(ctx)
		if left == 0 {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wordsPassEvery):
		}
	}
}

// wordsPass is one pass (RunWordsPass); it answers how many titles are left
// for TMDB to say.
func (s *Service) wordsPass(ctx context.Context) int {
	titles, err := s.st.TitlesCalledByWords(ctx, neutralTitleTheirs)
	if err != nil {
		log.Printf("acquire: the titles called by a person's words: %v", err)
		return 1
	}
	left, named, neutral := 0, 0, 0
	for _, t := range titles {
		rctx, cancel := context.WithTimeout(ctx, requestTMDBWait)
		d, err := s.tmdbNamed(rctx, t.Kind, t.TMDBID)
		cancel()
		name, year := plainText(d.Title, 0), d.Year
		switch {
		case err == nil:
			named++
		case errors.Is(err, ErrTMDBOff), errors.Is(err, ErrUnknownTitle), errors.Is(err, ErrTMDBNoName):
			name, year = neutralTitleTheirs, -1
			neutral++
		default:
			log.Printf("acquire: TMDB's name of %s %d, for a title called by a person's words: %v", t.Kind, t.TMDBID, tmdb.Quiet(err))
			left++
			continue
		}
		if _, err := s.st.NameTitle(ctx, t.ID, t.Title, name, year); err != nil {
			log.Printf("acquire: rename title %s: %v", t.ID, err)
			left++
		}
	}
	if len(titles) > 0 {
		log.Printf("acquire: %d title(s) called by a person's words: %d named as TMDB names them, %d neutral, %d left for TMDB",
			len(titles), named, neutral, left)
	}
	return left
}
