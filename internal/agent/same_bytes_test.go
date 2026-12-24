package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// A change made to the same file writes the same bytes each time: the keys
// magpie adds don't come out in the order a Go map happens to give. And a
// file that says the same with its keys in another order, one an older
// magpie wrote or the user's own, is left alone by a sync: an app that
// watches its config would load it again for nothing (#11288).
func TestSameChangeSameBytes(t *testing.T) {
	// a map of two or three keys mostly gives them in one order: enough
	// rounds to see another
	const rounds = 80
	stamp := regexp.MustCompile(`("updatedAt": ?)\d+`)
	same := func(t *testing.T, change func(), paths ...string) {
		t.Helper()
		var first []string
		for n := range rounds {
			change()
			for i, p := range paths {
				got := stamp.ReplaceAllString(readFile(p), "${1}0")
				if n == 0 {
					first = append(first, got)
				} else if got != first[i] {
					t.Fatalf("round %d wrote another %s:\n%s\nfirst:\n%s", n, filepath.Base(p), got, first[i])
				}
			}
		}
	}
	// left runs sync and wants each of paths as it is, not written again
	left := func(t *testing.T, what string, sync func() error, paths ...string) {
		t.Helper()
		old := time.Now().Add(-time.Hour).Truncate(time.Second)
		was := map[string]string{}
		for _, p := range paths {
			was[p] = readFile(p)
			if err := os.Chtimes(p, old, old); err != nil {
				t.Fatal(err)
			}
		}
		if err := sync(); err != nil {
			t.Fatal(err)
		}
		for _, p := range paths {
			if st, err := os.Stat(p); err != nil || !st.ModTime().Equal(old) || readFile(p) != was[p] {
				t.Errorf("%s: a sync with nothing new wrote %s:\n%s\nbefore:\n%s", what, filepath.Base(p), readFile(p), was[p])
			}
		}
	}

	t.Run("openclaw", func(t *testing.T) {
		home, path := openClawHomeWith(t, openClawConfig)
		a := openClaw(home)
		same(t, func() {
			writeFile(t, path, openClawConfig)
			if err := a.Apply("model", "magpie/kimi/k2"); err != nil {
				t.Fatal(err)
			}
		}, path)
		left(t, "as written", a.Sync, path)
		p, _ := edit.GetJSON(path, openClawProvider)
		for _, order := range [][]string{{"models", "baseUrl", "apiKey", "api"}, {"api", "models", "baseUrl", "apiKey"}} {
			if err := edit.SetJSON(path, edit.KV{Path: openClawProvider, Value: keysInOrder(t, p, order...)}); err != nil {
				t.Fatal(err)
			}
			left(t, strings.Join(order, ", "), a.Sync, path)
		}
	})

	t.Run("openchamber", func(t *testing.T) {
		home, _ := codexHome(t, "", "")
		dir := filepath.Join(home, ".config", "openchamber")
		prefs, settings := filepath.Join(dir, "preferences.json"), filepath.Join(dir, "settings.json")
		a := openChamber(home, filepath.Join(home, ".config"))
		same(t, func() {
			writeFile(t, prefs, `{"version":1,"fields":{"themeId":{"value":"flexoki","updatedAt":5}}}`)
			writeFile(t, settings, `{"themeId":"flexoki"}`)
			if err := a.Apply("small", "magpie/fake/m1"); err != nil {
				t.Fatal(err)
			}
		}, prefs, settings)
		left(t, "as written", a.Sync, prefs, settings)
	})

	// the windows of several models beside a 1M main, one entry each
	t.Run("claude", func(t *testing.T) {
		home, _ := codexHome(t, "", "")
		t.Setenv("CLAUDE_CONFIG_DIR", "")
		if err := provider.Save(provider.Provider{ID: "kimi", Name: "Kimi", Key: "k",
			Chat: "https://api.moonshot.cn/v1", Models: []string{"big", "mid", "small"}}); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive("kimi", "https://api.moonshot.cn/v1", []catalog.Model{
			{ID: "big", Context: 1000000}, {ID: "mid", Context: 256000}, {ID: "small", Context: 200000},
		}); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(home, ".claude", "settings.json")
		writeFile(t, path, `{}`)
		a := claude(home)
		for _, f := range [][2]string{{"model", "kimi/big"}, {"haiku", "kimi/small"}, {"sonnet", "kimi/mid"}} {
			if err := a.Apply(f[0], f[1]); err != nil {
				t.Fatal(err)
			}
		}
		windows, _ := edit.GetJSON(path, "modelSettings")
		var ids []string
		for _, id := range []string{"kimi/small", "kimi/mid", "kimi/big"} {
			if strings.Contains(windows, id) {
				ids = append(ids, id)
			}
		}
		if len(ids) < 2 {
			t.Fatalf("no two models with a window of their own: %s", readFile(path))
		}
		if err := edit.DelJSON(path, "modelSettings"); err != nil {
			t.Fatal(err)
		}
		without := readFile(path)
		same(t, func() {
			writeFile(t, path, without)
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
		}, path)
		left(t, "as written", a.Sync, path)
		if err := edit.SetJSON(path, edit.KV{Path: "modelSettings", Value: keysInOrder(t, windows, ids...)}); err != nil {
			t.Fatal(err)
		}
		left(t, strings.Join(ids, ", "), a.Sync, path)
	})
}

// keysInOrder is the object raw holds with its keys in the order given, which
// names them all.
func keysInOrder(t *testing.T, raw string, keys ...string) json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &m); err != nil || len(m) != len(keys) {
		t.Fatalf("keys %v of %s: %v", keys, raw, err)
	}
	var parts []string
	for _, k := range keys {
		parts = append(parts, strconv.Quote(k)+": "+string(m[k]))
	}
	return json.RawMessage("{" + strings.Join(parts, ", ") + "}")
}
