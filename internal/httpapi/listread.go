package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	chimw "github.com/go-chi/chi/v5/middleware"
)

// listRead wraps the big list reads the console polls (GET, JSON): the library's
// titles and series, the missing backlog, the requests, the calendar and the
// history. Two things happen to such an answer.
//
//   - It is compressed (gzip) for a client that accepts it. Only these routes
//     are wrapped: nothing that streams (the event stream), nothing that proxies
//     a file or a picture, and not the settings and configuration answers, which
//     can hold keys (a compressed answer that carries a secret beside text a
//     caller chose is a known weakness).
//   - It carries a weak ETag over its body, Cache-Control "private, no-cache" and
//     Vary "Authorization, Accept-Encoding". A read whose If-None-Match names
//     that tag is answered 304 with no body. The tag is over the body, so a
//     list that differs by caller (the requests) or by change of data gets a
//     different tag, and the tag is the same for the plain and the gzip form.
//
// The work of the query is still done on every read; what is saved is the bytes
// on the wire.
func listRead(next http.Handler) http.Handler {
	return chimw.Compress(5, "application/json")(listTagged(next))
}

// listTagged buffers a 200 answer to a GET, tags it and answers 304 where the
// request already holds it. Any other answer (an error, a redirect) passes
// through as it is.
func listTagged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		b := &bufferedAnswer{header: http.Header{}}
		next.ServeHTTP(b, r)
		code := b.code
		if code == 0 {
			code = http.StatusOK
		}
		dst := w.Header()
		for k, v := range b.header {
			dst[k] = v
		}
		if code != http.StatusOK {
			w.WriteHeader(code)
			_, _ = w.Write(b.body.Bytes())
			return
		}
		sum := sha256.Sum256(b.body.Bytes())
		tag := `W/"` + hex.EncodeToString(sum[:16]) + `"`
		dst.Set("ETag", tag)
		dst.Set("Cache-Control", "private, no-cache")
		dst.Set("Vary", "Authorization, Accept-Encoding")
		if noneMatch(r.Header.Get("If-None-Match"), tag) {
			dst.Del("Content-Type")
			dst.Del("Content-Length")
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b.body.Bytes())
	})
}

// noneMatch reports whether an If-None-Match value names the tag, by the weak
// comparison (a "W/" prefix does not count), or is "*".
func noneMatch(header, tag string) bool {
	header = strings.TrimSpace(header)
	if header == "" {
		return false
	}
	if header == "*" {
		return true
	}
	want := strings.TrimPrefix(tag, "W/")
	for _, one := range strings.Split(header, ",") {
		if strings.TrimPrefix(strings.TrimSpace(one), "W/") == want {
			return true
		}
	}
	return false
}

// bufferedAnswer holds what a handler writes until listTagged decides how to
// send it.
type bufferedAnswer struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func (b *bufferedAnswer) Header() http.Header { return b.header }

func (b *bufferedAnswer) WriteHeader(code int) {
	if b.code == 0 {
		b.code = code
	}
}

func (b *bufferedAnswer) Write(p []byte) (int, error) { return b.body.Write(p) }
