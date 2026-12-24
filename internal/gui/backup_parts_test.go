package gui

import (
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/plugin"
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

// everyFile is each file under dir and what is in it.
func everyFile(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Import has the file's plugins named before it asks for them, and a call
// that says nothing of them installs none and says which.
func TestImportNamesPluginsFirst(t *testing.T) {
	h := sandboxHome(t)
	list := func(body string) string {
		t.Helper()
		p := filepath.Join(filepath.Dir(plugin.Dir()), "plugins.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	mux := http.NewServeMux()
	backupRoutes(mux, folderOnly{})
	post := func(path string, body any) (int, map[string]any) {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader(string(b))))
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	// a name npm can't have fails its install before anything is fetched
	list(`{"plugins":[{"spec":"NOT A PACKAGE"},{"spec":"NOR THIS"},{"spec":"/Users/me/my-plugin"}]}`)
	code, out := post("/api/backup/export", map[string]any{"pass": "pw"})
	if left, _ := json.Marshal(out["pluginsLeft"]); code != 200 || string(left) != `["my-plugin"]` {
		t.Fatalf("export: %d %v, want my-plugin named as left out", code, out)
	}
	raw, err := os.ReadFile(filepath.Join(h, strings.TrimPrefix(out["path"].(string), "~")))
	if err != nil {
		t.Fatal(err)
	}
	data := base64.StdEncoding.EncodeToString(raw)

	h = sandboxHome(t) // another computer
	list(`{"plugins":[]}`)
	was := everyFile(t, h)
	if code, _ := post("/api/backup/look", map[string]any{"data": data, "pass": "wrong"}); code == 200 {
		t.Fatal("a look with a wrong passphrase passed")
	}
	code, out = post("/api/backup/look", map[string]any{"data": data, "pass": "pw"})
	if got, _ := json.Marshal(out["plugins"]); code != 200 || string(got) != `["\"NOT A PACKAGE\"","\"NOR THIS\""]` {
		t.Fatalf("look: %d %v", code, out)
	}
	// nothing is put in while the first Import waits for the second
	if now := everyFile(t, h); !maps.Equal(now, was) {
		t.Fatalf("a look changed files here: %v, was %v", slices.Sorted(maps.Keys(now)), slices.Sorted(maps.Keys(was)))
	}
	in := map[string]any{"data": data, "pass": "pw"}
	code, out = post("/api/backup/import", in)
	skipped, _ := json.Marshal(out["PluginsSkipped"])
	left, _ := json.Marshal(out["PluginsLeft"])
	if code != 200 || out["PluginErrors"] != nil || string(skipped) != `["\"NOT A PACKAGE\"","\"NOR THIS\""]` || string(left) != `["my-plugin"]` {
		t.Fatalf("import that says nothing of plugins: %d %v, want none tried and both named", code, out)
	}
	// the list seen: one of the file's two, and one the file doesn't have
	in["plugins"] = []string{`"NOT A PACKAGE"`, "@acme/not-in-the-file"}
	code, out = post("/api/backup/import", in)
	skipped, _ = json.Marshal(out["PluginsSkipped"])
	if errs, _ := out["PluginErrors"].(map[string]any); code != 200 || len(errs) != 1 || errs[`"NOT A PACKAGE"`] == nil || string(skipped) != `["\"NOR THIS\""]` {
		t.Fatalf("import with a list: %d %v, want the one named that the file has tried, the other named", code, out)
	}
}
