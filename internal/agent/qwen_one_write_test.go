package agent

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
)

// Connecting and Disconnect write Qwen Code's settings.json once each, under
// 0.x's settings and 1.x's: what it reads meanwhile is one side of the
// change or the other, never magpie's model without its entry.
func TestQwenNeverHalfWired(t *testing.T) {
	// 1.x has no model.baseUrl, and magpie takes one out of its settings
	own1x := strings.Replace(qwenUser, "\"glm-5\",\n    \"baseUrl\": \"https://idealab.example.com/api/openai/v1\"\n", "\"glm-5\"\n", 1)
	if own1x == qwenUser {
		t.Fatal("qwenUser has no model.baseUrl")
	}
	for version, own := range map[string]string{"0.28.0": qwenUser, "1.0.0": own1x} {
		t.Run(version, func(t *testing.T) {
			home, path := qwenHome(t)
			qwenPinVersion(t, version)
			writeFile(t, path, own)
			a := qwen(home)
			writes := func(what string, fn func() error) {
				t.Helper()
				n := 0
				if err := edit.Filtered(func(p string, data []byte) []byte {
					if filepath.Base(p) == "settings.json" {
						n++
					}
					return data
				}, fn); err != nil {
					t.Fatal(err)
				}
				if n != 1 {
					t.Errorf("%s wrote settings.json %d times", what, n)
				}
			}
			writes("connecting", func() error { return a.Apply("model", magpieID+"/deepseek/pro") })
			if got := a.Field("model").Get(); got != magpieID+"/deepseek/pro" || a.Check() != "" {
				t.Fatalf("not connected: %q %q\n%s", got, a.Check(), readFile(path))
			}
			writes("Disconnect", a.Disconnect)
			if !sameJSONText(t, readFile(path), own) {
				t.Errorf("settings.json is\n%s", readFile(path))
			}
			if s := readFile(path); strings.Contains(s, gateway.URL()) {
				t.Errorf("magpie's address is left:\n%s", s)
			}
		})
	}
}

// A connect that can't be written leaves the user's own in the file, and
// their key kept nowhere it could come back from later.
func TestQwenConnectFailsWhole(t *testing.T) {
	home, path := qwenHome(t)
	writeFile(t, path, qwenUser)
	a := qwen(home)
	injected, err := failRestoreOnce(t, path, "deepseek/pro", func() error { return a.Apply("model", magpieID+"/deepseek/pro") })
	if !injected || err == nil {
		t.Fatalf("the write failed: %v; the change said %v", injected, err)
	}
	if strings.Contains(err.Error(), "\x00") {
		t.Errorf("the error names a file in memory: %q", err)
	}
	if got := readFile(path); got != qwenUser {
		t.Errorf("settings.json is\n%s", got)
	}
	for k := range stashShared() {
		if strings.HasPrefix(k, "qwen:") {
			t.Errorf("the stash keeps %s", k)
		}
	}
}

// What Qwen Code saves to settings.json while magpie makes a change is
// kept, and the change is made on it.
func TestQwenSavedMeanwhileIsKept(t *testing.T) {
	home, path := qwenHome(t)
	writeFile(t, path, qwenUser)
	a := qwen(home)
	saved := false
	if err := edit.Filtered(func(p string, data []byte) []byte {
		if filepath.Base(p) == "stash.json" && !saved {
			saved = true
			writeFile(t, path, strings.Replace(qwenUser, "{", "{\n  \"ui\": {\"theme\": \"GitHub\"},", 1))
		}
		return data
	}, func() error { return a.Apply("model", magpieID+"/deepseek/pro") }); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(path, "ui.theme"); !saved || v != "GitHub" {
		t.Errorf("the theme is %q (saved: %v)\n%s", v, saved, readFile(path))
	}
	if got := a.Field("model").Get(); got != magpieID+"/deepseek/pro" || a.Check() != "" {
		t.Errorf("not connected: %q %q\n%s", got, a.Check(), readFile(path))
	}
}
