package app

import (
	"context"
	"sync"
	"time"

	"github.com/laedeli/acquire/internal/tmdb"
)

// The posters the apps' cards show: TMDB's, passed on by acquire under
// AppsPictures, so portal-api seals each for the person it shows it to and
// an app holds no address of TMDB's. A poster passed on is kept a while: the
// same few are shown to everyone.

const (
	// picturesTTL is how long a poster is kept; picturesKept how many bytes
	// of them at the most.
	picturesTTL  = 24 * time.Hour
	picturesKept = 8 << 20
)

// pictureCache keeps posters by name. Its zero value is ready.
type pictureCache struct {
	mu    sync.Mutex
	m     map[string]pictureEntry
	bytes int
}

type pictureEntry struct {
	at   time.Time
	body []byte
	kind string
}

// AppsPicture is a poster by its name (tmdb.PosterName): its bytes and their
// type. tmdb.ErrNoPicture for a name that is none, or a poster TMDB has not.
func (s *Service) AppsPicture(ctx context.Context, name string) ([]byte, string, error) {
	now := s.now()
	if body, kind, ok := s.pictures.get(name, now); ok {
		return body, kind, nil
	}
	if !s.tm.Enabled() {
		return nil, "", tmdb.ErrNoPicture
	}
	body, kind, err := s.tm.Picture(ctx, name)
	if err != nil {
		return nil, "", err
	}
	s.pictures.put(name, body, kind, now)
	return body, kind, nil
}

func (c *pictureCache) get(name string, now time.Time) ([]byte, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[name]
	if !ok || now.Sub(e.at) >= picturesTTL || now.Before(e.at) {
		return nil, "", false
	}
	return e.body, e.kind, true
}

func (c *pictureCache) put(name string, body []byte, kind string, now time.Time) {
	if len(body) > picturesKept/8 {
		return // a large one is passed on, not kept
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]pictureEntry{}
	}
	if old, ok := c.m[name]; ok {
		c.bytes -= len(old.body)
		delete(c.m, name)
	}
	for c.bytes+len(body) > picturesKept && len(c.m) > 0 {
		// The oldest goes first.
		oldest, at := "", time.Time{}
		for k, e := range c.m {
			if oldest == "" || e.at.Before(at) {
				oldest, at = k, e.at
			}
		}
		c.bytes -= len(c.m[oldest].body)
		delete(c.m, oldest)
	}
	c.m[name] = pictureEntry{at: now, body: body, kind: kind}
	c.bytes += len(body)
}
