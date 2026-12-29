package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// A pick sends back the ids its list was searched by: from a list of another
// film than the title is matched to by now it is answered 409 with its code,
// though the title's row says the new film already.
func TestAPickFromTheOldFilmsListIsAConflict(t *testing.T) {
	_, st := testServer(t)
	cat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// it takes no subtitle now, so a pick that went on would end here, before the source
		_, _ = w.Write([]byte(`{"itemId":"item-1","type":"movie","attachable":false,"reason":"not packaged","subtitles":[],` +
			`"externalIds":{"tmdb":"202"}}`))
	}))
	t.Cleanup(cat.Close)
	cfg := config.Config{AdminRole: "zaentrum-admin", SubtitlesEnabled: true, SubtitleLanguages: []string{"de"},
		OpenSubtitlesAPIKey: "key", OpenSubtitlesUsername: "user", OpenSubtitlesPassword: "password"}
	h := NewServer(cfg, app.New(cfg, st, nil, katalog.New(cat.URL, cat.URL, nil), nil, nil, nil), st, nil).Handler()
	if err := st.PutSubtitleTitle(context.Background(), store.SubtitleTitle{ItemID: "item-1", Kind: "movie", TMDBID: 202,
		Priority: store.SubtitleLibrary}, cfg.SubtitleLanguages); err != nil {
		t.Fatal(err)
	}
	w, body := call(t, h, http.MethodPost, "/api/subtitles/item-1/de/pick", `{"fileId":5,"language":"de","ids":{"tmdb":101}}`)
	if w.Code != http.StatusConflict || body["code"] != "matched-anew" {
		t.Errorf("the pick: %d %s", w.Code, w.Body.String())
	}
}

// A search, a pick, a removal, asking for titles first and the settings are
// an admin's; a request to find is bounded and says what it lacks before
// anything is asked; a pick names its file; a tab is one of the five.
func TestSubtitleRoutesAreAdminOnlyAndBounded(t *testing.T) {
	cfg := config.Config{AdminRole: "zaentrum-admin", UserRole: "zaentrum-user"}
	s := &Server{cfg: cfg, svc: app.New(cfg, nil, nil, nil, nil, nil, nil)}
	as := func(role string, r *http.Request) *http.Request {
		return r.WithContext(context.WithValue(r.Context(), roleKey, []string{role}))
	}
	for name, h := range map[string]http.HandlerFunc{
		"search": s.searchSubtitle, "pick": s.pickSubtitle, "remove": s.removeSubtitle, "find": s.findSubtitles,
		"settings": s.getSubtitleSettings, "save settings": s.putSubtitleSettings,
	} {
		w := httptest.NewRecorder()
		h(w, as("zaentrum-user", httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`))))
		if w.Code != http.StatusForbidden {
			t.Errorf("%s as a user: %d", name, w.Code)
		}
	}
	keys := make([]map[string]string, maxSubtitleFinds+1)
	for i := range keys {
		keys[i] = map[string]string{"itemId": "i", "language": "de"}
	}
	big, _ := json.Marshal(map[string]any{"keys": keys})
	for body, want := range map[string]int{`{}`: 400, `{"keys":[]}`: 400, string(big): 400, `not json`: 400,
		`{"keys":[{"itemId":"i","language":"de"}]}`: http.StatusConflict} { // subtitles off: no account
		w := httptest.NewRecorder()
		s.findSubtitles(w, as("zaentrum-admin", httptest.NewRequest(http.MethodPost, "/api/subtitles/find", strings.NewReader(body))))
		if w.Code != want {
			t.Errorf("find %.40s: %d, want %d", body, w.Code, want)
		}
	}
	w := httptest.NewRecorder()
	s.pickSubtitle(w, as("zaentrum-admin", httptest.NewRequest(http.MethodPost, "/api/subtitles/i/de/pick", strings.NewReader(`{"release":"x"}`))))
	if w.Code != http.StatusBadRequest {
		t.Errorf("a pick without its file: %d", w.Code)
	}
	w = httptest.NewRecorder()
	s.subtitleList(w, as("zaentrum-user", httptest.NewRequest(http.MethodGet, "/api/subtitles?tab=everything", nil)))
	if w.Code != http.StatusBadRequest {
		t.Errorf("a tab that is none: %d", w.Code)
	}
}
