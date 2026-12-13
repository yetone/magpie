package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The Agents page asks hanakoCurrent at each poll, and each read
// OpenHanako's plugin file, every model of magpie's catalog in it (59 KB,
// 292 models on a live magpie), and decoded it whole. It is decoded once
// each time the file changes, and a change is still seen at once.
func TestHanakoPluginReadOncePerChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "provider-plugins", "magpie", "providers", "magpie.json")
	plugin := func(name string) string {
		var ms []string
		for i := range 292 {
			ms = append(ms, fmt.Sprintf(`{"id":"relay/model-%03d","name":"Model %03d · Relay","context":204800,"maxOutput":131072,"image":true,"reasoning":true,"xhigh":true}`, i, i))
		}
		return `{"id":"magpie","displayName":"` + name + `","authType":"api-key","defaultBaseUrl":"http://127.0.0.1:3425/v1","defaultApi":"openai-completions","models":[` + strings.Join(ms, ",") + `]}`
	}
	hanakoWrite(t, path, plugin("magpie"), 0o600)
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if cur, ok := hanakoCurrent(dir); !ok || cur["display_name"] != "magpie" {
		t.Fatalf("current = %v %v", cur["display_name"], ok)
	}

	const n = 20
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range n {
		if cur, ok := hanakoCurrent(dir); !ok || len(cur["models"].([]any)) != 292 {
			t.Fatalf("current = %v", ok)
		}
	}
	runtime.ReadMemStats(&after)
	per := (after.TotalAlloc - before.TotalAlloc) / n
	t.Logf("a %d-byte plugin file: %d bytes a call", fi.Size(), per)
	if per > uint64(fi.Size())/4 {
		t.Errorf("hanakoCurrent of an unchanged %d-byte plugin file allocated %d bytes a call", fi.Size(), per)
	}

	// a rewrite of the same size is seen
	hanakoWrite(t, path, plugin("magpi2"), 0o600)
	if cur, ok := hanakoCurrent(dir); !ok || cur["display_name"] != "magpi2" {
		t.Errorf("after a rewrite, current = %v %v", cur["display_name"], ok)
	}
	// and a broken or removed file is no plugin
	hanakoWrite(t, path, `{"id":`, 0o600)
	if _, ok := hanakoCurrent(dir); ok {
		t.Error("a broken plugin file read as magpie's provider")
	}
	os.Remove(path)
	if _, ok := hanakoCurrent(dir); ok {
		t.Error("a removed plugin file read as magpie's provider")
	}
}
