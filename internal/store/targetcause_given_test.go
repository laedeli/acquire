package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// codesDeclaredIn are the values of the constants of the type TargetCode a file
// declares, whether the type is written at the constant (`C TargetCode = "x"`) or
// through a conversion (`C = TargetCode("x")`).
func codesDeclaredIn(f *ast.File) []string {
	var declared []string
	ast.Inspect(f, func(node ast.Node) bool {
		decl, ok := node.(*ast.GenDecl)
		if !ok || decl.Tok != token.CONST {
			return true
		}
		for _, s := range decl.Specs {
			spec := s.(*ast.ValueSpec)
			specTyped := false
			if typ, ok := spec.Type.(*ast.Ident); ok && typ.Name == "TargetCode" {
				specTyped = true
			}
			for _, v := range spec.Values {
				expr, typed := v, specTyped
				if call, ok := v.(*ast.CallExpr); ok && len(call.Args) == 1 {
					if fn, ok := call.Fun.(*ast.Ident); ok && fn.Name == "TargetCode" {
						expr, typed = call.Args[0], true
					}
				}
				if lit, ok := expr.(*ast.BasicLit); ok && typed && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil {
						declared = append(declared, s)
					}
				}
			}
		}
		return true
	})
	return declared
}

// The scan of the constants sees both ways to write the type, whichever file they are in.
func TestTheScanOfTheCodeConstantsSeesBothWaysToWriteTheType(t *testing.T) {
	const src = `package store

const (
	CauseA TargetCode = "a"
	CauseB            = TargetCode("b")
	notACode          = "c"
	NotEither  string = "d"
)

const CauseE = TargetCode("e")
var   causeF TargetCode = "f"
`
	f, err := parser.ParseFile(token.NewFileSet(), "other.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := codesDeclaredIn(f), []string{"a", "b", "e"}; !slices.Equal(got, want) {
		t.Errorf("found %v, want %v", got, want)
	}
}

// The list of the codes is the constants of the type: read from the source of every
// non-test file of the package, so a constant added without the list (or a name left
// in it) fails here, wherever it is declared and however its type is written.
func TestTheListOfTargetCodesIsTheConstants(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var declared []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		declared = append(declared, codesDeclaredIn(f)...)
	}
	if len(declared) < 40 {
		t.Fatalf("only %d constants of the type were found: the scan reads nothing", len(declared))
	}
	var listed []string
	for _, c := range targetCodes {
		listed = append(listed, string(c))
	}
	for _, s := range declared {
		if !slices.Contains(listed, s) {
			t.Errorf("the constant %q is not in the list of codes", s)
		}
	}
	for _, s := range listed {
		if !slices.Contains(declared, s) {
			t.Errorf("the list holds %q, which is no constant of the type", s)
		}
	}
	seen := map[string]bool{}
	for _, s := range listed {
		if seen[s] {
			t.Errorf("the list holds %q twice", s)
		}
		seen[s] = true
	}
}

// What a sentence that comes with its cause stores: the cause's code, its
// values without the code, and the proof of that code and the sentence; for a
// code that is not of the list, what a sentence with no cause stores.
func TestACauseGivenIsStoredWithItsProof(t *testing.T) {
	const text = "not grabbed for now: the source is backing off until 14:30 UTC; searched again later"
	why := TargetCause{Code: CauseSourceBackingOff, Until: "14:30 UTC", Outcome: OutcomeSearchedLater}
	code, data, proof := targetCauseGiven(text, why)
	if code != "sourceBackingOff" || data != why.data() || proof != targetProof("sourceBackingOff", text) {
		t.Errorf("a code of the list: %q %s %q", code, data, proof)
	}
	if data != `{"outcome":"searchedLater","until":"14:30 UTC"}` {
		t.Errorf("the data: %s", data)
	}

	for _, c := range []string{"", "noSuchCode"} {
		code, data, proof = targetCauseGiven(text, TargetCause{Code: TargetCode(c), Until: "1"})
		wantCode, wantData, wantProof := targetCauseStored(text)
		if code != wantCode || data != wantData || proof != wantProof {
			t.Errorf("code %q: %q %s %q, want what the sentence alone stores: %q %s %q", c, code, data, proof, wantCode, wantData, wantProof)
		}
	}

	// the text of another system is clipped in the data as the text columns are
	long := make([]byte, 900)
	for i := range long {
		long[i] = 'e'
	}
	_, data, _ = targetCauseGiven("x", TargetCause{Code: CauseFetchFailed, Text: string(long)})
	if want := (TargetCause{Text: clipText(string(long))}).data(); data != want {
		t.Errorf("a long text: %d bytes of data, want %d", len(data), len(want))
	}
}

// What the writers that take a sentence store beside it (the queue's deferral and
// the binding of a grab to its job): with no cause given, what the classifier reads
// of the clipped sentence; with a cause of the list, that cause's code and values
// and the proof of the clipped sentence; with a code that is not of the list, as
// with none. Runs without a database.
func TestASentenceIsStoredWithTheCauseItsWriterGives(t *testing.T) {
	const text = "grabbed NZB S01E02 from A from B via nzbget"
	// the reader takes the last " from " for the source's start: the writer's source is whole
	why := TargetCause{Code: CauseGrabbed, Client: "nzbget", Source: "A from B"}

	stored, code, data, proof := targetDetailStored(text, nil)
	wantCode, wantData, wantProof := targetCauseStored(text)
	if stored != text || code != wantCode || data != wantData || proof != wantProof {
		t.Errorf("no cause: %q %q %s %q, want %q %s %q", stored, code, data, proof, wantCode, wantData, wantProof)
	}
	if !strings.Contains(data, `"source":"B"`) {
		t.Errorf("no cause: the data is the reader's: %s", data)
	}

	stored, code, data, proof = targetDetailStored(text, &why)
	if stored != text || code != "grabbed" || data != why.data() || proof != targetProof("grabbed", text) {
		t.Errorf("a cause of the list: %q %q %s %q", stored, code, data, proof)
	}
	if !strings.Contains(data, `"source":"A from B"`) {
		t.Errorf("a cause of the list: the data is not the writer's: %s", data)
	}

	for _, c := range []TargetCode{"", "noSuchCode"} {
		other := TargetCause{Code: c, Client: "x"}
		stored, code, data, proof = targetDetailStored(text, &other)
		if stored != text || code != wantCode || data != wantData || proof != wantProof {
			t.Errorf("code %q: %q %q %s %q, want what no cause stores: %q %s %q", c, stored, code, data, proof, wantCode, wantData, wantProof)
		}
	}

	// the sentence is clipped as the text columns are, and the proof is of what is stored
	long := "queued: " + strings.Repeat("x", 600)
	queued := TargetCause{Code: CauseSlotsUnknown, Text: "x"}
	stored, code, _, proof = targetDetailStored(long, &queued)
	if stored != clipText(long) || len(stored) != 500 || code != "slotsUnknown" || proof != targetProof("slotsUnknown", stored) {
		t.Errorf("a long sentence: %d bytes, %q, proof %q", len(stored), code, proof)
	}
}

// A row whose stored code is not of the list is read from its sentence, though
// its proof fits that code.
func TestARowWithACodeNotOfTheListIsRead(t *testing.T) {
	const text = "queued: 2 download(s) already in flight (cap 3)"
	data := []byte(`{"downloads":9,"downloadLimit":9}`)
	got := targetCauseRead(text, "noSuchCode", data, targetProof("noSuchCode", text))
	if want := ClassifyTarget(text); !reflect.DeepEqual(got, want) {
		t.Errorf("read %s, want the sentence's %s", show(got), show(want))
	}
	// the same row with a code of the list is used as stored
	got = targetCauseRead(text, "waitingForSlot", data, targetProof("waitingForSlot", text))
	if got == nil || got.Code != CauseWaitingForSlot || got.Downloads == nil || *got.Downloads != 9 {
		t.Errorf("a code of the list: %s", show(got))
	}
}
