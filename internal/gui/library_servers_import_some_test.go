package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/testenv"
)

// The MCP list's "In your agents" Select brings in the servers picked in
// one request (@jtbbtnt54249 on X), as the skills' does with import-all:
// the others stay where they are, and one that can't be is said.
func TestServersImportSome(t *testing.T) {
	h := sandboxHome(t)
	bin := filepath.Join(h, "bin")
	testenv.Program(t, filepath.Join(bin, "claude"), "#!/bin/sh\n")
	if err := os.WriteFile(filepath.Join(bin, "claude.exe"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if err := os.MkdirAll(filepath.Join(h, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h, ".claude.json"), []byte(`{"mcpServers": {
		"gh": {"type": "stdio", "command": "gh-mcp"},
		"notes": {"type": "stdio", "command": "notes-mcp"},
		"web": {"type": "stdio", "command": "web-mcp"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/library/servers/import-some", strings.NewReader(`{"names":["gh","web","gone"]}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("import-some: %d %s", rec.Code, rec.Body)
	}
	var v0 struct {
		Result library.Result `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v0); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	if res := v0.Result; len(res.Unimported) != 1 || res.Unimported[0].What != "mcp:gone" {
		t.Errorf("unimported: %s", rec.Body)
	}
	v, err := library.Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	var in, found []string
	for _, s := range v.Servers {
		in = append(in, s.Name)
	}
	for _, f := range v.FoundServers {
		found = append(found, f.Server.Name)
	}
	if !slices.Equal(in, []string{"gh", "web"}) || !slices.Equal(found, []string{"notes"}) {
		t.Fatalf("library: %v, still in the agents: %v", in, found)
	}
}
