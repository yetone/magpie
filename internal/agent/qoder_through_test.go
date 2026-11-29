package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// Qoder's BYOK provider takes bili's prefix, which must survive a model
// pick, a sync and a gateway port change (#7884).
func TestQoderKeepsBiliPrefix(t *testing.T) {
	for _, build := range []qoderBuild{qoderGlobal, qoderChina} {
		t.Run(build.id, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
			t.Setenv("QODER_CONFIG_DIR", "")
			t.Setenv("QODERCN_CONFIG_DIR", "")
			if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash"}}); err != nil {
				t.Fatal(err)
			}
			a := qoderSite(home, build)
			if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
				t.Fatal(err)
			}
			const prefix = "http://127.0.0.1:8787/bili/"
			const slot = "providers.magpie.baseUrl"
			if err := edit.SetJSON(a.Path,
				edit.KV{Path: slot, Value: prefix + gatewayV1()},
				edit.KV{Path: "providers.mine", Value: map[string]any{"baseUrl": "https://mine.example/v1", "apiKey": "mine"}},
				edit.KV{Path: "theme", Value: "dark"}); err != nil {
				t.Fatal(err)
			}
			check := func(when, want string) {
				t.Helper()
				if got, _ := edit.GetJSON(a.Path, slot); got != want {
					t.Fatalf("%s: baseUrl = %q, want %q", when, got, want)
				}
				if got := a.Check(); got != "" {
					t.Fatalf("%s: wiring %s", when, got)
				}
				if u, _ := edit.GetJSON(a.Path, "providers.mine.baseUrl"); u != "https://mine.example/v1" {
					t.Fatalf("%s: own provider = %q", when, u)
				}
				if theme, _ := edit.GetJSON(a.Path, "theme"); theme != "dark" {
					t.Fatalf("%s: theme = %q", when, theme)
				}
			}
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			check("sync", prefix+gatewayV1())
			if err := a.Field("model").Set("magpie/deepseek/flash"); err != nil {
				t.Fatal(err)
			}
			check("pick", prefix+gatewayV1())
			for range 2 {
				if err := QoderThrough(a, prefix); err != nil {
					t.Fatal(err)
				}
			}
			check("on again", prefix+gatewayV1())
			if got := QoderURL(a); got != prefix+gatewayV1() {
				t.Fatalf("QoderURL = %q", got)
			}
			if err := edit.SetJSON(a.Path, edit.KV{Path: slot, Value: prefix + "http://127.0.0.1:19425/v1"}); err != nil {
				t.Fatal(err)
			}
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			check("moved gateway", prefix+gatewayV1())
			if err := QoderThrough(a, ""); err != nil {
				t.Fatal(err)
			}
			check("off", gatewayV1())
			if err := edit.SetJSON(a.Path, edit.KV{Path: slot, Value: "https://elsewhere.example/bili/" + gatewayV1()}); err != nil {
				t.Fatal(err)
			}
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			check("foreign prefix", gatewayV1())
		})
	}
}

func TestQoderThroughRequiresConnection(t *testing.T) {
	for _, a := range []*Agent{nil, {ID: "codex"}} {
		if err := QoderThrough(a, "http://127.0.0.1:8787/bili/"); err == nil {
			t.Fatal("a different agent was accepted")
		}
	}
	if got := QoderURL(nil); got != "" {
		t.Fatalf("nil QoderURL = %q", got)
	}
	for _, build := range []qoderBuild{qoderGlobal, qoderChina} {
		a := qoderSite(t.TempDir(), build)
		if err := QoderThrough(a, "http://127.0.0.1:8787/bili/"); err == nil {
			t.Fatalf("%s was connected by enabling bili", build.id)
		}
		if _, err := os.Stat(a.Path); !os.IsNotExist(err) {
			t.Fatalf("%s: settings made for a disconnected agent: %v", build.id, err)
		}
	}
}
