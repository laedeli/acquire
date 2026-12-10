package tmdb

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// pieceOfKey is the first piece of key, eight characters long, that text
// holds, else "": a key cut short in a log is still a key told.
func pieceOfKey(text, key string) string {
	r := []rune(key)
	for i := 0; i+8 <= len(r); i++ {
		if piece := string(r[i : i+8]); strings.Contains(text, piece) {
			return piece
		}
	}
	return ""
}

// A call that fails on the way names the address it called, and a v3 key's
// address carries the key: Quiet's text never does, not a piece of it,
// however the error is wrapped, and it still unwraps to what failed.
func TestQuietLeavesTheKeyOut(t *testing.T) {
	const key = "v3Kq7Zt4Wm2Pv8Rs6Nx3"
	c := New(key, "en-US")
	c.BaseURL = "http://127.0.0.1:1"
	_, err := c.Search(context.Background(), "sintel")
	var ue *url.Error
	if err == nil || !errors.As(err, &ue) || !strings.Contains(err.Error(), key) {
		t.Fatalf("a search that fails on the way: %v", err)
	}
	_, derr := c.MovieDetails(context.Background(), 45745)
	for _, e := range []error{err, derr, fmt.Errorf("the titles alike: %w", err), fmt.Errorf("wrapped as text: %v", derr)} {
		q := Quiet(e)
		if pieceOfKey(q.Error(), key) != "" || !strings.Contains(q.Error(), "api_key=…") || !strings.Contains(q.Error(), "127.0.0.1:1") {
			t.Errorf("Quiet(%v) = %v", e, q)
		}
	}
	if q := Quiet(err).Error(); !strings.Contains(q, "&api_key=…\": dial tcp") {
		t.Errorf("the address, quieted: %s", q)
	}
	if q := Quiet(err); !errors.As(q, &ue) {
		t.Errorf("Quiet no longer unwraps to the *url.Error: %#v", q)
	}
	plain := errors.New("tmdb search 503")
	if Quiet(plain) != plain || Quiet(nil) != nil {
		t.Error("Quiet changes an error that names no key")
	}
}
