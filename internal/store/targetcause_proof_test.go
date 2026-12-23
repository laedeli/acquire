package store

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"strings"
	"testing"
)

// the rules' version, and what the rules give for the sentences the tests hold
// (targetRulesCorpus), as they stood when the version was set: a change of
// either is made together with the other.
const (
	provenRulesVersion = "2"
	provenRulesDigest  = "f08f6fe16224ba979557d28eec5705d9dc6de7a44fa8d1cbde2f0339e159a63f"
)

// targetRulesCorpus are the sentences the tests hold: the table of the codes,
// and the reasons of a grab not made in the three sentences that carry one.
func targetRulesCorpus() []string {
	var out []string
	for _, c := range targetSentenceCases() {
		out = append(out, c.text)
	}
	for _, inner := range []string{
		"release link refused: the address is in a private range",
		"the source answered HTTP 503 for the release file",
		"the .torrent file is larger than 10 MiB",
		"refusing grab: 3 download(s) already in flight (cap 3)",
		"no enabled download client can take the release",
		"the downloads volume: statfs /downloads: input/output error",
	} {
		later, blocked, plain := around(inner)
		out = append(out, later, blocked, plain)
	}
	return out
}

// rulesDigest is a hash of what the rules give for each sentence of the corpus.
func rulesDigest() string {
	h := sha256.New()
	for _, text := range targetRulesCorpus() {
		h.Write([]byte(text + "\n" + show(ClassifyTarget(text)) + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// A change of what the rules give for a sentence the tests hold makes what
// older rules stored unused, by a change of targetRulesVersion: the version
// is part of every proof. When this fails, the rules' result changed: raise
// the version and the two constants above.
func TestTheRulesVersionFollowsTheRules(t *testing.T) {
	got := rulesDigest()
	switch {
	case targetRulesVersion == provenRulesVersion && got != provenRulesDigest:
		t.Errorf("what the rules give for the sentences the tests hold changed (digest %s) and the version %q did not: "+
			"raise targetRulesVersion, then set provenRulesVersion and provenRulesDigest", got, targetRulesVersion)
	case targetRulesVersion != provenRulesVersion || got != provenRulesDigest:
		t.Errorf("the version is %q and the digest %s: set provenRulesVersion and provenRulesDigest to them", targetRulesVersion, got)
	}
}

// targetCauseColumns are the code and the data a writer stores beside a sentence.
func targetCauseColumns(text string) (code, data string) {
	code, data, _ = targetCauseStored(text)
	return code, data
}

// The proof is the same for the same code and sentence under the same version,
// and another for another sentence, another code or another version.
func TestTheProofOfASentence(t *testing.T) {
	a, b := "search failed: x", "search failed: y"
	code := string(CauseSearchFailed)
	if targetProof(code, a) != targetProof(code, a) {
		t.Error("the same code and sentence have the same proof")
	}
	if targetProof(code, a) == targetProof(code, b) {
		t.Error("another sentence has another proof")
	}
	if targetProof(code, a) == targetProof(string(CauseGrabFailed), a) {
		t.Error("another code has another proof")
	}
	if targetProof(code, a) == proofUnder("0", code, a) {
		t.Error("another version has another proof")
	}
	if proofUnder(targetRulesVersion, code, a) != targetProof(code, a) {
		t.Error("the proof is the one of the version in force")
	}
	// the parts do not run into each other
	if targetProof("a", "bc") == targetProof("ab", "c") || proofUnder("1", "2", "x") == proofUnder("12", "", "x") {
		t.Error("a part moved across a separator gives the same proof")
	}
	if emptyProof != "'"+targetProof("", "")+"'" {
		t.Error("the literal of the proof of no sentence")
	}
}

// A proof is 16 lowercase hex characters, for any code and sentence.
func TestTheProofIsSixteenLowercaseHexCharacters(t *testing.T) {
	for _, text := range append(targetRulesCorpus(), "", "é 日本 \u2028", strings.Repeat("e", 900)) {
		code, _, _ := targetCauseStored(text)
		for _, proof := range []string{targetProof(code, text), targetProof("", text), proofUnder("0", code, text)} {
			if len(proof) != 16 || strings.Trim(proof, "0123456789abcdef") != "" {
				t.Errorf("the proof of %q is %q", text, proof)
			}
		}
	}
}

// A writer that knows the code and the data but not the proof (the version
// between the two columns) sets the same sentence again with the pair its rules
// give: the proof written for this version's code no longer fits, and the
// sentence is read.
func TestAnOlderWritersPairIsNotUsed(t *testing.T) {
	text := "search failed: no source answered"
	code, _, proof := targetCauseStored(text)
	if code != string(CauseSearchFailed) {
		t.Fatalf("the code of the sentence is %q", code)
	}
	want := ClassifyTarget(text)
	older := []byte(`{"text":"search failed: no source answered"}`)
	got := targetCauseRead(text, string(CauseGrabFailed), older, proof)
	if !reflect.DeepEqual(got, want) || got.Code != CauseSearchFailed {
		t.Errorf("the sentence with another code and the proof it had reads %s, the sentence %s", show(got), show(want))
	}
	// the pair that was written for it is used
	if got := targetCauseRead(text, code, []byte(`{"text":"stored"}`), proof); got == nil || got.Text != "stored" {
		t.Errorf("the pair with its proof is not used: %s", show(got))
	}
}

// A stored pair that cannot be used gives the sentence's reading: data that is
// not an object, JSON null included, or that does not fit the values.
func TestAStoredPairThatCannotBeUsedGivesTheSentence(t *testing.T) {
	const text = "queued: 2 download(s) already in flight (cap 3)"
	code := string(CauseWaitingForSlot)
	proof := targetProof(code, text)
	want := ClassifyTarget(text)
	for _, data := range []string{"null", " null ", "[]", `"x"`, "1.5", "{bad", "", `{"downloads":"x"}`, `{"downloads":1.5}`} {
		before := targetClassifications.Load()
		got := targetCauseRead(text, code, []byte(data), proof)
		if targetClassifications.Load() == before {
			t.Errorf("data %q: the rules did not run", data)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("data %q reads %s, the sentence %s", data, show(got), show(want))
		}
	}
	if got := targetCauseRead(text, code, nil, proof); !reflect.DeepEqual(got, want) {
		t.Errorf("no data reads %s, the sentence %s", show(got), show(want))
	}
}

// What a writer stores beside a sentence is what the reader gives for it, for
// every sentence the tests hold, and read back it is the same cause without a
// run of the rules.
func TestAStoredPairReadsAsItsSentence(t *testing.T) {
	for _, text := range targetRulesCorpus() {
		code, data, proof := targetCauseStored(text)
		before := targetClassifications.Load()
		got := targetCauseRead(text, code, []byte(data), proof)
		if ran := targetClassifications.Load() - before; ran != 0 {
			t.Errorf("%q: a current pair ran the rules %d times", text, ran)
		}
		if want := ClassifyTarget(text); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: the stored pair reads %s, the sentence %s", text, show(got), show(want))
		}
	}
}

// A pair is used when its proof is the fingerprint of the stored code and the
// sentence now stored under the rules now in force: otherwise the sentence is
// read, whatever the pair says (it is a stale one here, a different cause).
func TestAStoredPairIsUsedOnlyForItsSentence(t *testing.T) {
	const text = "queued: 2 download(s) already in flight (cap 3)"
	code := string(CauseWaitingForSlot)
	stale := []byte(`{"downloads":9,"downloadLimit":9}`)
	for _, c := range []struct{ name, proof string }{
		{"no proof (a row written before)", ""},
		{"the proof of another sentence", targetProof(code, "queued: 3 download(s) already in flight (cap 3)")},
		{"the proof under another version", proofUnder("0", code, text)},
		{"the proof of another code", targetProof(string(CauseQueued), text)},
	} {
		before := targetClassifications.Load()
		got := targetCauseRead(text, code, stale, c.proof)
		if targetClassifications.Load() == before {
			t.Errorf("%s: the rules did not run", c.name)
		}
		if want := ClassifyTarget(text); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: reads %s, the sentence %s", c.name, show(got), show(want))
		}
	}
	// the proof fits: what is stored is what is read
	if got := targetCauseRead(text, code, stale, targetProof(code, text)); got == nil || *got.Downloads != 9 {
		t.Errorf("a pair with its proof is not used: %s", show(got))
	}
	// a text with no sentence is no cause, whatever is stored
	if got := targetCauseRead("", "queued", stale, ""); got != nil {
		t.Errorf("no sentence: %s", show(got))
	}
	if ClassifyTarget("") != nil {
		t.Error("the rules read no sentence as a cause")
	}
}

// A sentence whose text the data would clip has no proof: the pair does not say
// what the sentence says.
func TestAnUnclippedTextHasNoProof(t *testing.T) {
	long := "search failed: " + strings.Repeat("e", 600)
	if _, _, proof := targetCauseStored(long); proof != "" {
		t.Errorf("a text the data clips has the proof %q", proof)
	}
	if _, _, proof := targetCauseStored(clipText(long)); proof == "" {
		t.Error("a clipped sentence has no proof")
	}
}

// The statements that store a sentence in SQL give the proof of the sentence
// they say, and the rules read none of those as a cause: the pair they leave
// ("" and "{}") is what the rules give.
func TestTheSentencesSQLStoresHaveTheirProofs(t *testing.T) {
	for name, sql := range map[string]string{
		noLongerHeldHunted:    releaseHeldSQL,
		noLongerHeldNotHunted: releaseHeldSQL,
		inTheLibraryText:      holdSet("$1"),
	} {
		if !strings.Contains(sql, "'"+name+"'") {
			t.Errorf("%q is not in the statement that stores it", name)
		}
		if !strings.Contains(sql, sqlProof(targetProof("", name))) {
			t.Errorf("the statement that stores %q does not store its proof", name)
		}
		if ClassifyTarget(name) != nil {
			t.Errorf("the rules read %q as a cause", name)
		}
	}
	if got := targetProofIfNoCause(QueuedForGrabText); got != "" {
		t.Errorf("a sentence the rules read as a cause has the proof %q", got)
	}
	if targetProofIfNoCause("held for a reason") != targetProof("", "held for a reason") {
		t.Error("a sentence the rules do not read has its proof")
	}
}

// The first reader of a cause: reading rows whose pairs are current does not
// run the rules. 5000 rows, the counter of the rules' runs.
func TestReadingRowsWithCurrentPairsRunsNoRules(t *testing.T) {
	texts := targetRulesCorpus()
	type row struct {
		text, code, proof string
		data              []byte
	}
	var rows []row
	for i := 0; i < 5000; i++ {
		text := texts[i%len(texts)]
		code, data, proof := targetCauseStored(text)
		rows = append(rows, row{text, code, proof, []byte(data)})
	}
	before := targetClassifications.Load()
	for _, r := range rows {
		_ = targetCauseRead(r.text, r.code, r.data, r.proof)
	}
	if ran := targetClassifications.Load() - before; ran != 0 {
		t.Errorf("the rules ran %d times for 5000 rows", ran)
	}
}
