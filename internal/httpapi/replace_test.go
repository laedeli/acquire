package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/store"
)

// A pick with replace goes to the replacement, not to a plain grab: on an
// instance without the replace folder it is refused (409) saying so, where a
// plain pick of the same held movie is refused as held already. A target
// reads with its grabs, the newest first, a replacement naming the item whose
// file it replaces; one there is not is a 404.
func TestAPickWithReplaceAndATargetsGrabs(t *testing.T) {
	s, st := testServer(t)
	h := s.Handler()
	ctx := context.Background()
	if err := st.UpsertTitle(ctx, store.Title{TMDBID: 7001, Kind: "movie", Title: "A Film", Year: 1999, Monitored: true}); err != nil {
		t.Fatal(err)
	}
	const id = "movie:7001:movie"
	if err := st.UpsertTarget(ctx, store.Target{ID: id, TitleID: "movie:7001", Kind: "movie", Monitored: true, State: store.TargetWanted}); err != nil {
		t.Fatal(err)
	}
	if err := st.HoldTarget(ctx, store.Hold{TargetID: id, ItemID: "item-film", Source: "derived", Playable: true}); err != nil {
		t.Fatal(err)
	}

	const pick = `"title":"A.Film.1999.1080p.BluRay-G","source":"magnet:?xt=urn:btih:0000000000000000000000000000000000000000"`
	w, _ := call(t, h, http.MethodPost, "/api/targets/"+id+"/pick", `{"replace":true,`+pick+`}`)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "ACQUIRE_REPLACE_ROOT") {
		t.Errorf("a pick with replace, not set up: %d %s", w.Code, w.Body.String())
	}
	w, _ = call(t, h, http.MethodPost, "/api/targets/"+id+"/pick", `{`+pick+`}`)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "the library holds it already") {
		t.Errorf("a plain pick of a held movie: %d %s", w.Code, w.Body.String())
	}

	w, out := call(t, h, http.MethodGet, "/api/targets/"+id, "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET the target: %d %s", w.Code, w.Body.String())
	}
	if tg, _ := out["target"].(map[string]any); tg["state"] != "held" || tg["heldItemId"] != "item-film" {
		t.Errorf("the target: %v", out["target"])
	}
	if grabs, _ := out["grabs"].([]any); grabs == nil || len(grabs) != 0 {
		t.Errorf("grabs before any: %v", out["grabs"])
	}

	if _, err := st.ReserveReplaceGrab(ctx, store.TargetGrab{ID: store.TargetGrabPrefix + "1", TitleID: "movie:7001",
		ReleaseTitle: "A.Film.1999.1080p.BluRay-G"}, id, "item-film", 3); err != nil {
		t.Fatal(err)
	}
	w, out = call(t, h, http.MethodGet, "/api/targets/"+id, "")
	grabs, _ := out["grabs"].([]any)
	if w.Code != http.StatusOK || len(grabs) != 1 {
		t.Fatalf("GET the target with a replacement: %d %s", w.Code, w.Body.String())
	}
	g := grabs[0].(map[string]any)
	if g["id"] != store.TargetGrabPrefix+"1" || g["via"] != "replace" || g["replacesItemId"] != "item-film" || g["state"] != "pending" {
		t.Errorf("the replacement: %v", g)
	}
	if files, ok := g["files"].([]any); !ok || len(files) != 0 {
		t.Errorf("its files: %v", g["files"])
	}
	if _, ok := g["sourceCt"]; ok {
		t.Error("the sealed link is in the answer")
	}

	if w, _ := call(t, h, http.MethodGet, "/api/targets/movie:1:movie", ""); w.Code != http.StatusNotFound {
		t.Errorf("a target there is not: %d", w.Code)
	}
}
