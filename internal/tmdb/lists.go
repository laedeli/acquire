package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// TMDB's lists the apps' discover page shows, and the posters the apps draw:
// read through acquire, never by an app, so an app holds no TMDB address and
// no key.

// ListTitle is a title of one of TMDB's lists: what a related title's card
// shows, and the day it comes out or came out (2006-01-02; "" when TMDB
// dates none).
type ListTitle struct {
	RelatedTitle
	Date string `json:"date,omitempty"`
}

// Trending are the movies and series TMDB counts as trending this week.
func (c *Client) Trending(ctx context.Context) ([]ListTitle, error) {
	return c.list(ctx, "/trending/all/week", "movie")
}

// NowPlaying are the movies in cinemas now, as TMDB lists them.
func (c *Client) NowPlaying(ctx context.Context) ([]ListTitle, error) {
	return c.list(ctx, "/movie/now_playing", "movie")
}

// Upcoming are the movies coming to cinemas soon, as TMDB lists them.
func (c *Client) Upcoming(ctx context.Context) ([]ListTitle, error) {
	return c.list(ctx, "/movie/upcoming", "movie")
}

// list reads the first page of a list: entries as relatedOf takes them,
// kind the list's where an entry names none.
func (c *Client) list(ctx context.Context, path, kind string) ([]ListTitle, error) {
	if !c.Enabled() {
		return nil, nil
	}
	body, err := c.get(ctx, path, url.Values{"page": {"1"}})
	if err != nil {
		return nil, err
	}
	var raw rawRelated
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("tmdb %s: %w", path, err)
	}
	return listedOf(raw, kind, 0), nil
}

// imageRoot is TMDB's image CDN.
const imageRoot = "https://image.tmdb.org/t/p/"

// pictureName is a poster's file name on TMDB's image CDN, as Picture takes
// it: nothing that reaches anywhere else.
var pictureName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}\.(?:jpg|jpeg|png|webp)$`)

// PosterName is the file name of a poster address at a discovery hit's size
// (imageURL), as Picture reads it; "" for any other address.
func PosterName(address string) string {
	name, ok := strings.CutPrefix(address, imageRoot+posterSize+"/")
	if !ok || !pictureName.MatchString(name) {
		return ""
	}
	return name
}

// MaxPicture is the largest poster Picture reads, in bytes: the most
// portal-api passes on to an app.
const MaxPicture = 2 << 20

// ErrNoPicture: TMDB has no such poster, or answered one that is none.
var ErrNoPicture = fmt.Errorf("no such poster")

// Picture reads a poster at a discovery hit's size by its file name
// (PosterName): its bytes and their type, a JPEG, PNG or WebP of MaxPicture
// bytes at the most.
func (c *Client) Picture(ctx context.Context, name string) ([]byte, string, error) {
	if !pictureName.MatchString(name) {
		return nil, "", ErrNoPicture
	}
	root := imageRoot
	if c.ImageBase != "" {
		root = strings.TrimRight(c.ImageBase, "/") + "/"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, root+posterSize+"/"+name, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, "", ErrNoPicture
	case resp.StatusCode != http.StatusOK:
		return nil, "", &HTTPError{Path: "poster", Status: resp.StatusCode}
	case resp.ContentLength > MaxPicture:
		return nil, "", ErrNoPicture
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxPicture+1))
	if err != nil {
		return nil, "", err
	}
	if len(body) > MaxPicture {
		return nil, "", ErrNoPicture
	}
	switch kind := http.DetectContentType(body); kind {
	case "image/jpeg", "image/png", "image/webp":
		return body, kind, nil
	}
	return nil, "", ErrNoPicture
}
