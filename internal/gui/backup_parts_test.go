package gui

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// GenevaVelm7852 on X: Export, Import and the scheduled backups can leave
// the library's skills or MCP servers out, and the computer importing
// keeps its own.
func TestBackupLibraryPartsRoutes(t *testing.T) {
	h := sandboxHome(t)
	server := func(name, cmd string) {
		t.Helper()
		if _, err := library.SaveServer("", library.Server{Name: name, Transport: "stdio", Command: cmd}); err != nil {
			t.Fatal(err)
		}
	}
	names := func() []string {
		t.Helper()
		l, err := library.Collect()
		if err != nil || l == nil {
			t.Fatal(l, err)
		}
		var out []string
		for _, s := range l.MCP {
			out = append(out, s.Name)
		}
		for _, s := range l.Skills {
			out = append(out, "skill:"+s.Name)
		}
		slices.Sort(out)
		return out
	}
	server("notes", "/usr/local/bin/notes-mcp")
	if _, err := library.CreateSkill("pdf", "Read PDFs.", nil); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	backupRoutes(mux, folderOnly{})
	post := func(path string, body any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(string(b))))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	export := func(body map[string]any) []byte {
		t.Helper()
		out := post("/api/backup/export", body)
		p, _ := out["path"].(string)
		data, err := os.ReadFile(filepath.Join(h, strings.TrimPrefix(p, "~")))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	noMCP := export(map[string]any{"pass": "pw", "mcp": false})
	whole := export(map[string]any{"pass": "pw"})

	sandboxHome(t) // another computer, with a server of its own
	server("paint", `C:\tools\paint-mcp.exe`)
	enc := base64.StdEncoding.EncodeToString
	post("/api/backup/import", map[string]any{"data": enc(noMCP), "pass": "pw", "agents": true})
	if got := names(); !slices.Equal(got, []string{"paint", "skill:pdf"}) {
		t.Fatalf("after importing one without servers: %v", got)
	}
	// the whole one, imported without its servers
	post("/api/backup/import", map[string]any{"data": enc(whole), "pass": "pw", "agents": true, "mcp": false})
	if got := names(); !slices.Equal(got, []string{"paint", "skill:pdf"}) {
		t.Fatalf("after importing a whole one without servers: %v", got)
	}
	post("/api/backup/import", map[string]any{"data": enc(whole), "pass": "pw", "agents": true})
	if got := names(); !slices.Equal(got, []string{"notes", "skill:pdf"}) {
		t.Fatalf("after importing a whole one: %v", got)
	}

	// the scheduled backups' choice
	if v := post("/api/autobackup/set", map[string]any{"skills": false}); v["skills"] != false || v["mcp"] != true {
		t.Fatalf("skills off: %v", v)
	}
	if v := post("/api/autobackup/set", map[string]any{"hours": 6}); v["skills"] != false || v["mcp"] != true {
		t.Fatalf("another change kept skills off? %v", v)
	}
	if v := post("/api/autobackup/set", map[string]any{"skills": true, "mcp": false}); v["skills"] != true || v["mcp"] != false {
		t.Fatalf("servers off: %v", v)
	}
}
