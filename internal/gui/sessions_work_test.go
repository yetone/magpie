package gui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/sessions"
)

// A session's details ask what it did: its requests and its tool calls, an
// empty list and not null when it called none.
func TestSessionWork(t *testing.T) {
	h := sandboxHome(t)
	const id = "3c9e1f2a-5b6d-4e7f-8a9b-0c1d2e3f4a5c"
	clearedClaude(t, h, id)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	mux := http.NewServeMux()
	sessionManageRoutes(mux, folderOnly{})
	for _, c := range []struct{ query, want string }{
		{"agent=claude&id=" + id, `{"requests":1,"tool_calls":0,"tools":[]}`},
		{"agent=claude&id=" + id + "&via=3", `{"requests":3,"tool_calls":0,"tools":[]}`},
		{"agent=claude&id=gone&via=-3", `{"requests":0,"tool_calls":0,"tools":[]}`},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/sessions/work?"+c.query, nil))
		if got := strings.TrimSpace(w.Body.String()); w.Code != 200 || got != c.want {
			t.Errorf("%s: %d %s, want %s", c.query, w.Code, got, c.want)
		}
	}
}
