package store

import (
	"reflect"
	"testing"
)

// fakeRow is a row of a query that has the sentence as its ninth column and the
// code, the data and the proof as its last three: what scanTarget and
// scanMissingRow read through their parameter's type (anything with Scan), so
// they need no database. The other columns are left as they are.
type fakeRow struct {
	detail, code, proof string
	data                []byte
}

func (f fakeRow) Scan(dest ...any) error {
	*dest[8].(*string) = f.detail
	n := len(dest)
	*dest[n-3].(*string) = f.code
	*dest[n-2].(*[]byte) = f.data
	*dest[n-1].(*string) = f.proof
	return nil
}

// Reading a row whose stored pair is current gives the pair's cause and runs no
// rule; a row whose proof does not fit gives the sentence's reading, with one
// run: in scanTarget and in Missing's reading of a row.
func TestRowsAreReadByTheirProofs(t *testing.T) {
	const text = "queued: 2 download(s) already in flight (cap 3)"
	code, data, proof := targetCauseStored(text)
	current := fakeRow{text, code, proof, []byte(`{"downloads":9,"downloadLimit":9}`)}
	stale := fakeRow{text, code, targetProof("", text), current.data}
	want := ClassifyTarget(text)

	readers := map[string]func(fakeRow) (*TargetCause, string, error){
		"scanTarget": func(r fakeRow) (*TargetCause, string, error) {
			got, err := scanTarget(r)
			return got.Cause, got.Detail, err
		},
		"scanMissingRow": func(r fakeRow) (*TargetCause, string, error) {
			got, err := scanMissingRow(r)
			return got.Cause, got.Detail, err
		},
	}
	for name, read := range readers {
		before := targetClassifications.Load()
		got, detail, err := read(current)
		if err != nil || detail != text {
			t.Fatalf("%s: %q %v", name, detail, err)
		}
		if ran := targetClassifications.Load() - before; ran != 0 {
			t.Errorf("%s: a row with a current pair ran the rules %d times", name, ran)
		}
		if got == nil || got.Code != CauseWaitingForSlot || *got.Downloads != 9 {
			t.Errorf("%s: a current pair reads %s, the pair is the stored one", name, show(got))
		}

		before = targetClassifications.Load()
		got, _, err = read(stale)
		if err != nil {
			t.Fatal(err)
		}
		if ran := targetClassifications.Load() - before; ran != 1 {
			t.Errorf("%s: a row whose proof does not fit ran the rules %d times, want 1", name, ran)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: a row whose proof does not fit reads %s, the sentence %s", name, show(got), show(want))
		}
	}
	if string(current.data) == data {
		t.Fatal("the stored data of the test is the sentence's own: it proves nothing")
	}
}
