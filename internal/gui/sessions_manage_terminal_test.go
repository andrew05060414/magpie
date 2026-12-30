package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/sessions"
)

func TestSessionsManageTerminalCapability(t *testing.T) {
	sandboxHome(t)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	for _, tc := range []struct {
		name string
		host Windows
		want bool
	}{
		{"desktop", folderOnly{}, terminalHere()},
		{"standalone_web", webHost{}, false},
		{"app_served_web", appWebHost{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			sessionManageRoutes(mux, tc.host)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/sessions/manage", nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("GET /api/sessions/manage: status %d", rec.Code)
			}
			var page struct {
				Terminal *bool `json:"terminal"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&page); err != nil {
				t.Fatal(err)
			}
			if page.Terminal == nil {
				t.Fatal("missing terminal capability")
			}
			if *page.Terminal != tc.want {
				t.Errorf("terminal = %t, want %t", *page.Terminal, tc.want)
			}
		})
	}
}
