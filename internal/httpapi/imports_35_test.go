package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/store"
)

// laedeli/acquire#35: an admin starts a stopped import again through the
// downloads' control route: due now, its tries counted from none. One not
// stopped answers 409, a job without an import 404, and a person who is not
// an admin may not.
func TestAnAdminStartsAStoppedImportAgain35(t *testing.T) {
	s, st := testServer(t)
	h := s.Handler()
	ctx := context.Background()
	if err := st.CreateWanted(ctx, store.Wanted{ID: "w_35", TMDBID: 990035, MediaType: "movie",
		Title: "Example Film", Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnqueueImport(ctx, store.Import{Adapter: "example", ClientJobID: "7", WantedID: "w_35",
		Files: []string{"/downloads/complete/Example.Film.mkv"}}); err != nil {
		t.Fatal(err)
	}

	if w, _ := call(t, h, http.MethodPost, "/api/downloads/example/7/import", ""); w.Code != http.StatusConflict {
		t.Errorf("an import not stopped: %d %s", w.Code, w.Body.String())
	}
	im, err := st.GetImport(ctx, "example", "7")
	if err != nil {
		t.Fatal(err)
	}
	im.State, im.Attempts, im.Detail = store.ImportFailed, 24, "stopped trying"
	if err := st.SaveImport(ctx, im); err != nil {
		t.Fatal(err)
	}

	user := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/downloads/example/7/import", strings.NewReader(""))
	(&Server{cfg: config.Config{AdminRole: "zaentrum-admin"}}).controlDownload(user,
		r.WithContext(context.WithValue(r.Context(), roleKey, []string{"zaentrum-user"})))
	if user.Code != http.StatusForbidden {
		t.Errorf("a person who is not an admin: %d", user.Code)
	}

	if w, _ := call(t, h, http.MethodPost, "/api/downloads/example/7/import", ""); w.Code != http.StatusOK {
		t.Fatalf("started again: %d %s", w.Code, w.Body.String())
	}
	if im, err := st.GetImport(ctx, "example", "7"); err != nil || im.State != store.ImportPending || im.Attempts != 0 {
		t.Errorf("the import, started again: %+v %v", im, err)
	}
	if w, _ := call(t, h, http.MethodPost, "/api/downloads/example/none/import", ""); w.Code != http.StatusNotFound {
		t.Errorf("a job without an import: %d %s", w.Code, w.Body.String())
	}
}
