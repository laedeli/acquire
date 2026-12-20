package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// An add that did not reach the gateway, or whose client it does not know,
// says its reason as typed: the text is the kind's, a colon and the reason,
// and the kind is found along the chain.
func TestAnAddsReasonIsTypedAndItsTextIsTheKindsAndTheReason(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	_, err := New(gone.URL, nil).Add(context.Background(), AddRequest{Client: "c"})
	var re *ReasonError
	if !errors.As(err, &re) || !errors.Is(err, ErrUnreachable) || re.Reason == "" {
		t.Fatalf("a gateway that is not there: %v", err)
	}
	if want := ErrUnreachable.Error() + ": " + re.Reason; err.Error() != want {
		t.Errorf("text %q, want %q", err.Error(), want)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(" no such client \n"))
	}))
	defer srv.Close()
	_, err = New(srv.URL, nil).Add(context.Background(), AddRequest{Client: "c"})
	if !errors.As(err, &re) || !errors.Is(err, ErrUnknownClient) || re.Reason != "no such client" {
		t.Fatalf("a client it does not know: %v", err)
	}
	if want := "the download gateway does not know this client: no such client"; err.Error() != want {
		t.Errorf("text %q, want %q", err.Error(), want)
	}

	if _, err = (&Client{}).Add(context.Background(), AddRequest{Client: "c"}); !errors.Is(err, ErrNotConfigured) || err.Error() != "download gateway not configured" {
		t.Errorf("no gateway: %v", err)
	}
}
