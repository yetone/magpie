package gui

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
)

// The Routing page's kept routes and the Requests page's file name Codex's
// Persistent, which read "disabled" (MiPoNianYou on X), those kept before
// too; a Chat client's own "disabled" stays.
func TestRoutesAndFileNamePersistent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if err := os.MkdirAll(gateway.HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	lines := `{"id":1,"agent":"codex","model":"gpt-6.3-astra","effort":"disabled","provider":"codex","done":true,"tries":[{"model":"gpt-6.3-astra","effort":"disabled"},{"model":"glm-5.3","effort":"max"}]}` + "\n" +
		`{"id":2,"agent":"opencode","model":"a/m","effort":"disabled","provider":"a","done":true,"tries":[{"model":"m","effort":"disabled"}]}` + "\n"
	if err := os.WriteFile(filepath.Join(gateway.HistoryDir(), "2026-10-20.jsonl"), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	traceRoutes(mux)
	usageRoutes(mux, folderOnly{})
	get := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w
	}
	var got struct {
		Routes []gateway.Route `json:"routes"`
	}
	if err := json.Unmarshal(get("/api/gateway/history?day=2026-10-20").Body.Bytes(), &got); err != nil || len(got.Routes) != 2 {
		t.Fatalf("history: %v, %d routes", err, len(got.Routes))
	}
	want := map[int64][]string{1: {"persistent", "persistent", "max"}, 2: {"disabled", "disabled"}}
	for _, r := range got.Routes {
		said := []string{r.Effort}
		for _, tr := range r.Tries {
			said = append(said, tr.Effort)
		}
		if !slices.Equal(said, want[r.ID]) {
			t.Errorf("route %d says %q, want %q", r.ID, said, want[r.ID])
		}
	}

	usage.Append(usage.Record{Time: time.Now().Add(-time.Second), Agent: "codex", Provider: "codex", Model: "gpt-6.3-astra", Effort: "disabled", Endpoint: "/backend-api/codex/responses", Input: 1, Status: 200})
	rows, err := csv.NewReader(strings.NewReader(get("/api/usage/requests.csv?period=30d").Body.String())).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("requests.csv: %v %q", err, rows)
	}
	if at := slices.Index(rows[0], "effort"); at < 0 || rows[1][at] != "persistent" {
		t.Errorf("requests.csv's row %q, want effort persistent", rows[1])
	}
}
