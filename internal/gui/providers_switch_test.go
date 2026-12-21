package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// providers/switch switches the providers picked off, and on again,
// together. One not picked stays as it was; one not there is named in
// unswitched while the rest go; none switched is refused.
func TestProvidersSwitchSeveral(t *testing.T) {
	sandboxHome(t)
	for _, id := range []string{"a", "b", "c"} {
		if err := provider.Save(provider.Provider{ID: id, Name: "Relay " + id, Key: "k" + id, Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	post := func(body string) (int, providersJSON) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/providers/switch", strings.NewReader(body)))
		var st providersJSON
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code, st
	}
	off := func() (out string) {
		for _, p := range provider.All() {
			if p.Off {
				out += p.ID
			}
		}
		return out
	}

	if code, st := post(`{"ids":["a","c","a"],"off":true}`); code != http.StatusOK || len(st.Unswitched) != 0 || off() != "ac" {
		t.Fatalf("status %d, unswitched %+v, off %q", code, st.Unswitched, off())
	}
	if code, st := post(`{"ids":["gone","a"],"off":false}`); code != http.StatusOK || len(st.Unswitched) != 1 || st.Unswitched[0].ID != "gone" || off() != "c" {
		t.Fatalf("status %d, unswitched %+v, off %q", code, st.Unswitched, off())
	}
	// no off said is refused, not read as on
	for _, body := range []string{`{"ids":["gone"],"off":true}`, `{"ids":[],"off":true}`, `{"ids":["c"]}`} {
		if code, _ := post(body); code == http.StatusOK || off() != "c" {
			t.Fatalf("%s: status %d, off %q", body, code, off())
		}
	}
}
