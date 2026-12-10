package app

import (
	"context"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/laedeli/acquire/internal/events"
)

// What the library holds, by kind and TMDB id: the catalog's id of each
// title, so that a card of a title the library holds opens the app's own
// title page, and is told apart from one acquire may ask for.
//
// The catalog lists every title of a kind with its identities
// (katalog.ListHoldings). acquire reads the list in the background — at the
// start, then every libraryEvery — and keeps it up to date between by the
// catalog's events: an item it took in, or packaged, with a movie's TMDB id.
// A read never waits for it: until the first list is read, nothing is known
// as held but what acquire's own records say (Service.libraryID).

// libraryEvery is how often the catalog's list is read again.
const libraryEvery = 10 * time.Minute

// libraryIndex is the catalog's ids by "kind:tmdb". Its zero value is ready,
// and knows nothing.
type libraryIndex struct {
	mu  sync.RWMutex
	ids map[string]string
	at  time.Time // read last; zero while never
}

func libraryKey(kind string, tmdbID int64) string {
	return kind + ":" + strconv.FormatInt(tmdbID, 10)
}

// get is the catalog's id of a title, "" for one it does not hold or that is
// not known.
func (l *libraryIndex) get(kind string, tmdbID int64) string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.ids[libraryKey(kind, tmdbID)]
}

// set records that the catalog holds a title as an item.
func (l *libraryIndex) set(kind string, tmdbID int64, item string) {
	if tmdbID <= 0 || item == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ids == nil {
		l.ids = map[string]string{}
	}
	l.ids[libraryKey(kind, tmdbID)] = item
}

// forget drops the title an item was, when the catalog lost it.
func (l *libraryIndex) forget(item string) {
	if item == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, v := range l.ids {
		if v == item {
			delete(l.ids, k)
		}
	}
}

// replace keeps a list read whole in place of what was known.
func (l *libraryIndex) replace(ids map[string]string, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ids, l.at = ids, at
}

// RunLibraryIndex reads the catalog's list of what the library holds at the
// start and every libraryEvery, until ctx ends. Without a catalog it reads
// nothing.
func (s *Service) RunLibraryIndex(ctx context.Context) {
	if s.kc == nil || s.kc.KatalogURL == "" {
		return
	}
	for {
		if err := s.ReadLibraryIndex(ctx); err != nil && ctx.Err() == nil {
			log.Printf("acquire: the catalog's list of what the library holds was not read: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(libraryEvery):
		}
	}
}

// ReadLibraryIndex reads the catalog's list of every movie and series the
// library holds, with their TMDB ids, and keeps it in place of what was
// known. A list that could not be read leaves what was known.
func (s *Service) ReadLibraryIndex(ctx context.Context) error {
	ids := map[string]string{}
	for _, kind := range []string{"movie", "series"} {
		all, err := s.kc.ListHoldings(ctx, kind)
		if err != nil {
			return err
		}
		for _, t := range all {
			if id := t.ExternalIDs.Int("tmdb"); id > 0 && t.ItemID != "" {
				ids[libraryKey(kind, id)] = t.ItemID
			}
		}
	}
	s.library.replace(ids, s.now())
	return nil
}

// libraryFromEvent keeps what an item event says the library holds: a
// movie's item by its TMDB id. An episode's event names its series by its
// identities alone, not by the catalog's id of it: the series is known from
// the list, and from acquire's own records once the holdings of the series
// are read (store.Title.CatalogID).
func (s *Service) libraryFromEvent(ev events.ItemEvent) {
	if ev.Type == "movie" && ev.SeasonNumber == nil {
		s.library.set("movie", ev.ExternalIDs.Int("tmdb"), ev.ItemID)
	}
}

// libraryID is the catalog's id of a title the library holds, "" for one it
// does not hold or that is not known: from the list, else from what acquire
// tracks of it — the catalog's id its holdings were read with.
func (s *Service) libraryID(ctx context.Context, kind string, tmdbID int64) string {
	if id := s.library.get(kind, tmdbID); id != "" {
		return id
	}
	if s.st == nil {
		return ""
	}
	t, err := s.st.TitleByIdentity(ctx, kind, tmdbID, 0, "")
	if err != nil || t.CatalogID == "" || !t.HoldingsKnown() {
		return ""
	}
	return t.CatalogID
}
