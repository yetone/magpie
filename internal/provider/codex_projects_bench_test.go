package provider

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What a 30-second look at the open Codex app's unchanged state costs
// (1.9 MB, the owner's), and a write that finds the quota history's
// 500 KB unchanged.
func BenchmarkUnchangedFileLooks(b *testing.B) {
	b.Run("codexProjectsLook", func(b *testing.B) {
		home := b.TempDir()
		b.Setenv("CODEX_HOME", home)
		t := &testing.T{}
		a, c := codexTestAuth("user-a", "acct-a"), codexTestAuth("user-b", "acct-b")
		path := codexStateFixture(t, home, a, c)
		var st map[string]any
		raw, _ := os.ReadFile(path)
		json.Unmarshal(raw, &st)
		projects := st["local-projects"].(map[string]any)
		for i := range 4000 {
			id := "p-" + strings.Repeat("x", 8) + string(rune('a'+i%26)) + strings.Repeat("y", i%7) + string(rune('0'+i%10)) + "-" + itoa(i)
			projects[id] = map[string]any{"id": id, "name": "project " + itoa(i), "rootPaths": []string{"/Users/me/work/project-" + itoa(i)}, "createdAt": i, "updatedAt": i}
		}
		raw, _ = json.Marshal(st)
		os.WriteFile(path, raw, 0o644)
		app := codexAppLaunch(t, path)
		app.signIn(a)
		app.save(t, path)
		fi, _ := os.Stat(path)
		b.SetBytes(fi.Size())
		b.ReportAllocs()
		for b.Loop() {
			codexProjectsLook(home)
		}
	})
	b.Run("writeChanged", func(b *testing.B) {
		path := filepath.Join(b.TempDir(), "h.json")
		body := bytes.Repeat([]byte(`{"t":"2026-12-09T00:00:00Z","used":12.5},`), 500<<10/42)
		writeChanged(path, body, 0o600)
		b.SetBytes(int64(len(body)))
		b.ReportAllocs()
		for b.Loop() {
			writeChanged(path, body, 0o600)
		}
	})
}
