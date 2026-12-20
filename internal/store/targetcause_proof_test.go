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
	provenRulesVersion = "1"
	provenRulesDigest  = "6a7325ccc40d74a75e8d431ba8aa2f2fde090079c521f23bc3a7a00e79b2a5af"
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

// The proof is the same for the same sentence under the same version, and
// another for another sentence or another version.
func TestTheProofOfASentence(t *testing.T) {
	a, b := "search failed: x", "search failed: y"
	if targetProof(a) != targetProof(a) || targetProof(a) == "" {
		t.Error("the same sentence has the same proof")
	}
	if targetProof(a) == targetProof(b) {
		t.Error("another sentence has another proof")
	}
	other := sha256.Sum256([]byte("0:" + a))
	if targetProof(a) == hex.EncodeToString(other[:]) {
		t.Error("another version has another proof")
	}
	if targetProof("") == "" || emptyProof != "'"+targetProof("")+"'" {
		t.Error("the proof of no sentence is a proof, and the literal of it")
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

// A pair is used exactly when its proof is the hash of the sentence now stored
// under the rules now in force: otherwise the sentence is read, whatever the
// pair says (it is a stale one here, a different cause).
func TestAStoredPairIsUsedOnlyForItsSentence(t *testing.T) {
	const text = "queued: 2 download(s) already in flight (cap 3)"
	stale := []byte(`{"downloads":9,"downloadLimit":9}`)
	old := sha256.Sum256([]byte("0:" + text))
	for _, c := range []struct{ name, proof string }{
		{"no proof (a row written before)", ""},
		{"the proof of another sentence", targetProof("queued: 3 download(s) already in flight (cap 3)")},
		{"the proof under another version", hex.EncodeToString(old[:])},
	} {
		before := targetClassifications.Load()
		got := targetCauseRead(text, string(CauseWaitingForSlot), stale, c.proof)
		if targetClassifications.Load() == before {
			t.Errorf("%s: the rules did not run", c.name)
		}
		if want := ClassifyTarget(text); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: reads %s, the sentence %s", c.name, show(got), show(want))
		}
	}
	// the proof fits: what is stored is what is read
	if got := targetCauseRead(text, string(CauseWaitingForSlot), stale, targetProof(text)); got == nil || *got.Downloads != 9 {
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
		if !strings.Contains(sql, sqlProof(targetProof(name))) {
			t.Errorf("the statement that stores %q does not store its proof", name)
		}
		if ClassifyTarget(name) != nil {
			t.Errorf("the rules read %q as a cause", name)
		}
	}
	if got := targetProofIfNoCause(QueuedForGrabText); got != "" {
		t.Errorf("a sentence the rules read as a cause has the proof %q", got)
	}
	if targetProofIfNoCause("held for a reason") != targetProof("held for a reason") {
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
