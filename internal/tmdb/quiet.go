package tmdb

import "regexp"

// keyInURL is a v3 key where a call that failed names its address: a
// *url.Error's text carries the whole address, query and all.
var keyInURL = regexp.MustCompile(`api_key=[^&"\s]*`)

// Quiet is err as acquire may log it: the same error, its text without the
// key a v3 key's call carries in its address (api_key=…). A call that fails
// on the way — no connection, a timeout — answers a *url.Error that names
// the address it called, wherever the error is wrapped. A v4 token goes in
// a header and is never in one. nil stays nil.
func Quiet(err error) error {
	if err == nil {
		return nil
	}
	text := err.Error()
	quiet := keyInURL.ReplaceAllString(text, "api_key=…")
	if quiet == text {
		return err
	}
	return &quietError{text: quiet, err: err}
}

type quietError struct {
	text string
	err  error
}

func (e *quietError) Error() string { return e.text }

func (e *quietError) Unwrap() error { return e.err }
