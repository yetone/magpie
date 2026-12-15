package gui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// TestSessionsManageLargeTiming times /api/sessions/manage over a gateway
// of MAGPIE_MANAGE_FIXTURE sessions (choco9527 on Discord: ~12,000 in
// Docker gateway mode), each recorded on one of twenty days. Run by hand:
// MAGPIE_MANAGE_FIXTURE=12000 go test ./internal/gui -run LargeTiming -v
func TestSessionsManageLargeTiming(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("MAGPIE_MANAGE_FIXTURE"))
	if n <= 0 {
		t.Skip("MAGPIE_MANAGE_FIXTURE unset")
	}
	sandboxHome(t)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	if err := sessions.SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	made := time.Now()
	for i := range n {
		id := fmt.Sprintf("ses_%06d", i)
		usage.Append(usage.Record{Time: now.Add(-time.Duration(i) * time.Minute), Agent: "opencode", Session: id, Provider: "fake", Model: "m", Input: 10, Output: 5, Status: 200})
		if err := sessions.SaveGatewayTurn(sessions.GatewayTurn{Agent: "opencode", Session: id, Time: now.Add(-time.Duration(i%20) * 24 * time.Hour),
			Input: []sessions.Part{{Role: "user", Kind: "text", Text: "question " + id}}}); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("fixture of %d sessions made in %v", n, time.Since(made))
	mux := http.NewServeMux()
	sessionManageRoutes(mux, folderOnly{})
	paths := []string{"/api/sessions/manage?agent=opencode", "/api/sessions/manage?agent=opencode"}
	if os.Getenv("MAGPIE_MANAGE_LIMIT") != "" {
		paths = append(paths, "/api/sessions/manage?agent=opencode&limit=500", "/api/sessions/manage?agent=opencode&limit=500", "/api/sessions/manage?agent=opencode&limit=500&offset=500")
	}
	for _, path := range paths {
		w := httptest.NewRecorder()
		start := time.Now()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		took := time.Since(start)
		var out struct {
			Sessions []json.RawMessage `json:"sessions"`
		}
		json.Unmarshal(w.Body.Bytes(), &out)
		t.Logf("%s: %d, %d rows, %d bytes, %v", path, w.Code, len(out.Sessions), w.Body.Len(), took)
	}
}
