package katalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
)

// Playback is what the library plays an item from, as katalog-api answers the
// stream services (GET /api/v1/items/{id}/playback): the item's original, the
// file it was taken in from, while there is one, and its package.
type Playback struct {
	ItemID   string `json:"itemId"`
	Original *struct {
		Path string `json:"path"`
	} `json:"original"`
	Package *struct {
		Dir    string `json:"dir"`
		Record string `json:"record"`
	} `json:"package"`
}

// File is the file that shows what the library plays the item from: its
// original, or — an item without one, its original retired — the record of
// its package. "" when the answer names neither.
func (p Playback) File() string {
	switch {
	case p.Original != nil:
		return strings.TrimSpace(p.Original.Path)
	case p.Package != nil && p.Package.Dir != "" && p.Package.Record != "":
		return filepath.Join(p.Package.Dir, p.Package.Record)
	}
	return ""
}

// Playback asks what the library plays the item from. An error says that it
// is not known: the read side out of reach, one that does not answer it, no
// such item, or an answer that is not about the item. with may ask for its
// files by their names (Named).
func (c *Client) Playback(ctx context.Context, itemID string, with ...func(*http.Request)) (Playback, error) {
	if c.KatalogURL == "" {
		return Playback{}, errors.New("katalog url not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.KatalogURL+"/api/v1/items/"+url.PathEscape(itemID)+"/playback", nil)
	if err != nil {
		return Playback{}, err
	}
	req.Header.Set("Accept", "application/json")
	for _, w := range with {
		w(req)
	}
	c.authHeader(ctx, req)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Playback{}, fmt.Errorf("katalog-api playback: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Playback{}, fmt.Errorf("katalog-api playback: HTTP %d", resp.StatusCode)
	}
	var out Playback
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return Playback{}, fmt.Errorf("katalog-api playback: decode: %w", err)
	}
	if out.ItemID != itemID {
		return Playback{}, fmt.Errorf("katalog-api playback: the answer is about item %q, not %s", out.ItemID, itemID)
	}
	return out, nil
}
