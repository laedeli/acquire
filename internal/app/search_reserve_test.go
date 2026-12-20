package app

import (
	"context"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/indexer"
)

// The reservation of a query fails (the database cannot be read): with the
// search's time left the source's code is `failed`, with the search's time gone
// it is `timedOut`. A database is needed to build the service; the store is
// then closed so that the reservation fails.
func TestAskWhenTheReservationFails(t *testing.T) {
	svc := e2eService(t, &fakeGateway{}, testBox(t))
	svc.st.Close()
	src := indexer.Source{ID: 1, Name: "example"}
	q := indexer.Query{Kind: "search", Term: "x"}

	_, err := svc.ask(context.Background(), src, nil, time.Second, q)
	if err == nil {
		t.Fatal("a closed store reserved a query")
	}
	if got := noAnswerCode(err); got != NoAnswerFailed {
		t.Errorf("with the search's time left: %q, want %q", got, NoAnswerFailed)
	}

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = svc.ask(gone, src, nil, time.Second, q)
	if err == nil {
		t.Fatal("a closed store reserved a query")
	}
	if got := noAnswerCode(err); got != NoAnswerTimedOut {
		t.Errorf("with the search's time gone: %q, want %q", got, NoAnswerTimedOut)
	}
}
