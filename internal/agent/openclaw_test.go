package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// openClawConfig is openclaw.json as OpenClaw 2026.10.8 writes it after
// `openclaw onboard --non-interactive --accept-risk --auth-choice
// deepseek-api-key …` (the folder and the gateway token changed).
const openClawConfig = `{
  "agents": {
    "entries": {
      "main": {
        "name": "main",
        "workspace": "/Users/u/.openclaw/workspace",
        "agentDir": "/Users/u/.openclaw/agents/main/agent",
        "identity": {
          "name": "main"
        }
      }
    },
    "defaults": {
      "workspace": "/Users/u/.openclaw/workspace",
      "models": {
        "deepseek/deepseek-v4-pro": {
          "alias": "DeepSeek"
        }
      },
      "model": {
        "primary": "deepseek/deepseek-v4-pro"
      }
    }
  },
  "plugins": {
    "entries": {
      "anthropic": {
        "config": {
          "sessionCatalog": {
            "enabled": false
          }
        }
      },
      "codex": {
        "config": {
          "sessionCatalog": {
            "enabled": false
          }
        }
      },
      "deepseek": {
        "enabled": true
      }
    }
  },
  "meta": {
    "migrations": {
      "modelPolicyAllowlist": true,
      "utilityModelSeparation": true
    },
    "lastTouchedVersion": "2026.10.8"
  },
  "gateway": {
    "mode": "local",
    "auth": {
      "mode": "token",
      "token": "gateway-token"
    },
    "port": 18799,
    "bind": "loopback",
    "tailscale": {
      "mode": "off"
    }
  },
  "tools": {
    "profile": "full"
  },
  "auth": {
    "profiles": {
      "deepseek:default": {
        "provider": "deepseek",
        "mode": "api_key"
      }
    }
  },
  "models": {
    "mode": "merge",
    "providers": {
      "deepseek": {
        "baseUrl": "https://api.deepseek.com",
        "api": "openai-completions",
        "models": []
      }
    }
  },
  "wizard": {
    "lastRunAt": "2026-10-28T20:43:15.671Z",
    "lastRunVersion": "2026.10.8",
    "lastRunCommand": "onboard",
    "lastRunMode": "local"
  }
}
`

// openClawHomeWith is a HOME with OpenClaw's ~/.openclaw holding body as
// its openclaw.json ("" for none), and magpie with a provider of two
// models, one of them with effort levels.
func openClawHomeWith(t *testing.T, body string) (home, path string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	for _, k := range []string{"OPENCLAW_CONFIG_PATH", "OPENCLAW_STATE_DIR", "OPENCLAW_PROFILE", "OPENCLAW_HOME"} {
		t.Setenv(k, "")
	}
	if err := provider.Save(provider.Provider{ID: "kimi", Name: "Kimi", Key: "k",
		Chat: "https://api.moonshot.cn/v1", Models: []string{"k2", "k2.5-vision"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("kimi", "https://api.moonshot.cn/v1", []catalog.Model{
		{ID: "k2", Context: 262144, Efforts: []string{"low", "medium", "high"}},
		{ID: "k2.5-vision", Images: true},
	}); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(home, ".openclaw", "openclaw.json")
	if body != "" {
		writeFile(t, path, body)
	}
	return home, path
}

func openClawParse(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s is not JSON: %v\n%s", path, err, b)
	}
	return m
}

func openClawAt_(m map[string]any, keys ...string) any {
	var v any = m
	for _, k := range keys {
		o, _ := v.(map[string]any)
		v = o[k]
	}
	return v
}

// Connecting OpenClaw adds magpie as a provider of its own — the gateway,
// with a key naming OpenClaw, and every one of magpie's models — and makes
// the model picked the primary. The rest of OpenClaw's file stays, and
// Disconnect gives it back byte for byte.
func TestOpenClaw(t *testing.T) {
	home, path := openClawHomeWith(t, openClawConfig)
	a := openClaw(home)
	if a.Path != path || !a.Detected() {
		t.Fatalf("path %q, detected %v", a.Path, a.Detected())
	}
	f := a.Field("model")
	if got := f.Get(); got != "deepseek/deepseek-v4-pro" || a.Wired() || a.Check() != "" {
		t.Fatalf("before: %q wired %v check %q", got, a.Wired(), a.Check())
	}
	var own, ours bool
	for _, o := range f.Options(a.Values()) {
		own = own || o.Value == "deepseek/deepseek-v4-pro"
		ours = ours || o.Value == "magpie/kimi/k2"
	}
	if !own || !ours {
		t.Fatalf("options: own %v magpie %v", own, ours)
	}

	if err := a.Pick("model", "magpie/kimi/k2"); err != nil {
		t.Fatal(err)
	}
	m := openClawParse(t, path)
	if p := openClawAt_(m, "agents", "defaults", "model"); !reflect.DeepEqual(p, map[string]any{"primary": "magpie/kimi/k2"}) {
		t.Fatalf("agents.defaults.model: %v", p)
	}
	if !a.Wired() || f.Get() != "magpie/kimi/k2" {
		t.Fatalf("wired %v, model %q", a.Wired(), f.Get())
	}
	if c := a.Check(); c != "" {
		t.Fatalf("check: %s", c)
	}
	p, _ := openClawAt_(m, "models", "providers", "magpie").(map[string]any)
	if p["baseUrl"] != here(home).v1() || p["api"] != "openai-completions" || p["apiKey"] != agentKeyAt("openclaw", here(home).gw()) {
		t.Fatalf("magpie's provider: %v", p)
	}
	models := map[string]map[string]any{}
	for _, x := range p["models"].([]any) {
		e := x.(map[string]any)
		models[e["id"].(string)] = e
	}
	k2, vision := models["kimi/k2"], models["kimi/k2.5-vision"]
	if len(models) != 2 || k2 == nil || vision == nil {
		t.Fatalf("models: %v", models)
	}
	if k2["name"] != openClawLabel(t, "kimi/k2") || k2["contextWindow"] != float64(262144) || k2["reasoning"] != true {
		t.Fatalf("k2: %v", k2)
	}
	if vision["contextWindow"] != float64(openClawContext) || !reflect.DeepEqual(vision["input"], []any{"text", "image"}) || vision["reasoning"] != false {
		t.Fatalf("k2.5-vision: %v", vision)
	}
	// as `openclaw models set` does, beside the user's own entry
	if ms := openClawAt_(m, "agents", "defaults", "models"); !reflect.DeepEqual(ms, map[string]any{
		"deepseek/deepseek-v4-pro": map[string]any{"alias": "DeepSeek"}, "magpie/kimi/k2": map[string]any{}}) {
		t.Fatalf("agents.defaults.models: %v", ms)
	}
	for _, k := range []string{"plugins", "meta", "gateway", "tools", "auth", "wizard"} {
		var want map[string]any
		json.Unmarshal([]byte(openClawConfig), &want)
		if !reflect.DeepEqual(m[k], want[k]) {
			t.Fatalf("%s changed: %v", k, m[k])
		}
	}
	if d := openClawAt_(m, "models", "providers", "deepseek"); d == nil {
		t.Fatal("the user's own provider is gone")
	}

	// switching between magpie's models keeps what OpenClaw was on before;
	// a model ref with a dot is one key
	if err := a.Pick("model", "magpie/kimi/k2.5-vision"); err != nil {
		t.Fatal(err)
	}
	if got := f.Get(); got != "magpie/kimi/k2.5-vision" {
		t.Fatalf("model %q", got)
	}
	ms, _ := openClawAt_(openClawParse(t, path), "agents", "defaults", "models").(map[string]any)
	if _, on := ms["magpie/kimi/k2.5-vision"]; !on || len(ms) != 2 {
		t.Fatalf("agents.defaults.models after a switch: %v", ms)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != openClawConfig {
		t.Fatalf("Disconnect left:\n%s", got)
	}
	if a.Wired() {
		t.Fatal("still wired")
	}
}

// openClawLabel is the name agents' lists give the model of that id as
// OpenClaw is told them (provider.LabelsFor), the one the gateway's
// /v1/models says as magpie_label, which must not be the id itself.
func openClawLabel(t *testing.T, id string) string {
	t.Helper()
	for _, m := range sharedModels("openclaw") {
		if m.ID == id {
			if m.Name == "" || m.Name == id {
				t.Fatalf("%s has no label of its own: %q", id, m.Name)
			}
			return m.Name
		}
	}
	t.Fatalf("no %s in OpenClaw's list", id)
	return ""
}

// openClawNames is the name of each of magpie's model entries in path, by
// id.
func openClawNames(t *testing.T, path string) map[string]any {
	t.Helper()
	out := map[string]any{}
	ms, _ := openClawAt_(openClawParse(t, path), "models", "providers", "magpie", "models").([]any)
	for _, x := range ms {
		e := x.(map[string]any)
		out[e["id"].(string)] = e["name"]
	}
	return out
}

// openClawSetName writes name as the name of magpie's model entry of that
// id in path, as a user (or another agent for them) edits it by hand.
func openClawSetName(t *testing.T, path, id string, name any) {
	t.Helper()
	m := openClawParse(t, path)
	for _, x := range openClawAt_(m, "models", "providers", "magpie", "models").([]any) {
		if e := x.(map[string]any); e["id"] == id {
			e["name"] = name
		}
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	writeFile(t, path, string(b)+"\n")
}

// Each of magpie's models is named in OpenClaw as agents' lists name it
// (EKvan on Discord: WorkBuddy showed "DeepSeek V4.1 Flash · routing
// group", OpenClaw's picker the bare id). A name the user wrote stays
// through a sync; the bare id magpie wrote before, and a label magpie
// wrote that has changed since, follow magpie's.
func TestOpenClawModelNames(t *testing.T) {
	home, path := openClawHomeWith(t, openClawConfig)
	a := openClaw(home)
	if err := a.Pick("model", "magpie/kimi/k2"); err != nil {
		t.Fatal(err)
	}
	k2, vision := openClawLabel(t, "kimi/k2"), openClawLabel(t, "kimi/k2.5-vision")
	if got := openClawNames(t, path); !reflect.DeepEqual(got, map[string]any{"kimi/k2": k2, "kimi/k2.5-vision": vision}) {
		t.Fatalf("names: %v", got)
	}

	// a file magpie wrote before it named them: the bare ids
	openClawSetName(t, path, "kimi/k2", "kimi/k2")
	openClawSetName(t, path, "kimi/k2.5-vision", "kimi/k2.5-vision")
	forget(here(home).key("openclaw:" + path + ":names"))
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := openClawNames(t, path); !reflect.DeepEqual(got, map[string]any{"kimi/k2": k2, "kimi/k2.5-vision": vision}) {
		t.Fatalf("names after a sync over bare ids: %v", got)
	}

	// one named by hand, as EKvan had WorkBuddy name them, stays
	mine := k2 + ":kimi/k2"
	openClawSetName(t, path, "kimi/k2", mine)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := openClawNames(t, path); got["kimi/k2"] != mine || got["kimi/k2.5-vision"] != vision {
		t.Fatalf("names after a sync over the user's own: %v", got)
	}

	// the provider renamed in magpie: magpie's label follows, the user's
	// stays
	if err := provider.Save(provider.Provider{ID: "kimi", Name: "Moonshot", Key: "k",
		Chat: "https://api.moonshot.cn/v1", Models: []string{"k2", "k2.5-vision"}}); err != nil {
		t.Fatal(err)
	}
	renamed := openClawLabel(t, "kimi/k2.5-vision")
	if renamed == vision {
		t.Fatalf("the label didn't change with the provider's name: %q", renamed)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := openClawNames(t, path); got["kimi/k2"] != mine || got["kimi/k2.5-vision"] != renamed {
		t.Fatalf("names after the provider was renamed: %v", got)
	}

	// a sync with nothing new doesn't write
	before, _ := os.Stat(path)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(path); !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("a sync with nothing to change wrote the file")
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if p := openClawAt_(openClawParse(t, path), "models", "providers", "magpie"); p != nil {
		t.Fatalf("Disconnect left magpie's provider: %v", p)
	}
	if v := stashShared()[here(home).key("openclaw:"+path+":names")]; v != "" {
		t.Fatalf("Disconnect left the names magpie wrote stashed: %s", v)
	}
}

// A model OpenClaw names as a bare string stays a string, and one with no
// model at all, or no file at all, is given back as it was.
func TestOpenClawShapes(t *testing.T) {
	for name, body := range map[string]string{
		"string":   "{\n  \"agents\": {\n    \"defaults\": {\n      \"model\": \"anthropic/claude-opus-4-6\"\n    }\n  }\n}\n",
		"fallback": "{\n  \"agents\": {\n    \"defaults\": {\n      \"model\": {\n        \"primary\": \"anthropic/claude-opus-4-6\",\n        \"fallbacks\": [\"openai/gpt-5.5\"]\n      }\n    }\n  }\n}\n",
		"no model": "{\n  \"gateway\": {\n    \"port\": 18789\n  }\n}\n",
		"no file":  "",
	} {
		t.Run(name, func(t *testing.T) {
			home, path := openClawHomeWith(t, body)
			if body == "" {
				os.MkdirAll(filepath.Dir(path), 0o700) // detected
			}
			a := openClaw(home)
			if err := a.Pick("model", "magpie/kimi/k2"); err != nil {
				t.Fatal(err)
			}
			m := openClawParse(t, path)
			got := openClawAt_(m, "agents", "defaults", "model")
			switch name {
			case "fallback":
				if !reflect.DeepEqual(got, map[string]any{"primary": "magpie/kimi/k2", "fallbacks": []any{"openai/gpt-5.5"}}) {
					t.Fatalf("model: %v", got)
				}
			default:
				if got != "magpie/kimi/k2" {
					t.Fatalf("model: %v", got)
				}
			}
			if body == "" && runtime.GOOS != "windows" {
				if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
					t.Fatalf("a new openclaw.json holding a key: %v %v", st.Mode(), err)
				}
			}
			if err := a.Disconnect(); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(path)
			if body == "" {
				if !os.IsNotExist(err) {
					t.Fatalf("magpie's own file is left: %v\n%s", err, b)
				}
				return
			}
			if string(b) != body {
				t.Fatalf("Disconnect left:\n%s\nwant:\n%s", b, body)
			}
		})
	}
}

// A model allow-list that has nothing of magpie's gets magpie's models
// in, or OpenClaw refuses them; Disconnect takes them out again.
func TestOpenClawAllowList(t *testing.T) {
	body := "{\n  \"agents\": {\n    \"defaults\": {\n      \"model\": \"deepseek/deepseek-v4-pro\",\n      \"modelPolicy\": {\n        \"allow\": [\n          \"deepseek/*\"\n        ]\n      }\n    }\n  }\n}\n"
	home, path := openClawHomeWith(t, body)
	a := openClaw(home)
	if err := a.Pick("model", "magpie/kimi/k2"); err != nil {
		t.Fatal(err)
	}
	allow := openClawAt_(openClawParse(t, path), "agents", "defaults", "modelPolicy", "allow")
	if !reflect.DeepEqual(allow, []any{"deepseek/*", "magpie/*"}) {
		t.Fatalf("allow: %v", allow)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	m := openClawParse(t, path)
	if allow := openClawAt_(m, "agents", "defaults", "modelPolicy", "allow"); !reflect.DeepEqual(allow, []any{"deepseek/*"}) {
		t.Fatalf("allow after Disconnect: %v", allow)
	}
	if got := openClawAt_(m, "agents", "defaults", "model"); got != "deepseek/deepseek-v4-pro" {
		t.Fatalf("model after Disconnect: %v", got)
	}
}

// openClawSetAllow writes allow as the allow list at keys in path, as
// OpenClaw's migration or Doctor would.
func openClawSetAllow(t *testing.T, path string, allow []any, keys ...string) {
	t.Helper()
	m := openClawParse(t, path)
	o := m
	for _, k := range keys[:len(keys)-1] {
		n, _ := o[k].(map[string]any)
		if n == nil {
			n = map[string]any{}
			o[k] = n
		}
		o = n
	}
	o[keys[len(keys)-1]] = allow
	b, _ := json.MarshalIndent(m, "", "  ")
	writeFile(t, path, string(b)+"\n")
}

// An allow list that names some of magpie's models, but not all of them,
// gets magpie/* (EKvan on Discord): OpenClaw's migration copies the old
// model map in as exact refs, and Doctor turns those into
// magpie/group/*, either of which hid every auto/ group. A pick in magpie
// and a catalog sync both let all of magpie's in; Disconnect takes it out
// again and leaves the list as it was.
func TestOpenClawAllowListNamingSomeOfMagpies(t *testing.T) {
	for _, allow := range [][]any{
		{"deepseek/*", "magpie/kimi/k2"},
		{"deepseek/*", "magpie/kimi/*"},
	} {
		t.Run("pick "+allow[1].(string), func(t *testing.T) {
			home, path := openClawHomeWith(t, openClawConfig)
			openClawSetAllow(t, path, allow, "agents", "defaults", "modelPolicy", "allow")
			a := openClaw(home)
			if err := a.Pick("model", "magpie/kimi/k2"); err != nil {
				t.Fatal(err)
			}
			got := openClawAt_(openClawParse(t, path), "agents", "defaults", "modelPolicy", "allow")
			if want := append(slices.Clone(allow), "magpie/*"); !reflect.DeepEqual(got, want) {
				t.Fatalf("allow: %v, want %v", got, want)
			}
			if err := a.Disconnect(); err != nil {
				t.Fatal(err)
			}
			if got := openClawAt_(openClawParse(t, path), "agents", "defaults", "modelPolicy", "allow"); !reflect.DeepEqual(got, allow) {
				t.Fatalf("allow after Disconnect: %v", got)
			}
		})
	}
	t.Run("sync", func(t *testing.T) {
		home, path := openClawHomeWith(t, openClawConfig)
		a := openClaw(home)
		if err := a.Pick("model", "magpie/kimi/k2"); err != nil {
			t.Fatal(err)
		}
		// OpenClaw's migration, after magpie connected it
		allow := []any{"deepseek/deepseek-v4-pro", "magpie/kimi/k2"}
		openClawSetAllow(t, path, allow, "agents", "defaults", "modelPolicy", "allow")
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		got := openClawAt_(openClawParse(t, path), "agents", "defaults", "modelPolicy", "allow")
		if want := append(slices.Clone(allow), "magpie/*"); !reflect.DeepEqual(got, want) {
			t.Fatalf("allow after a sync: %v, want %v", got, want)
		}
		// taken out again by hand: a sync leaves it out
		openClawSetAllow(t, path, allow, "agents", "defaults", "modelPolicy", "allow")
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		if got := openClawAt_(openClawParse(t, path), "agents", "defaults", "modelPolicy", "allow"); !reflect.DeepEqual(got, allow) {
			t.Fatalf("a sync put magpie/* back after it was taken out: %v", got)
		}
		// a pick in magpie lets them in again
		if err := a.Pick("model", "magpie/kimi/k2.5-vision"); err != nil {
			t.Fatal(err)
		}
		got = openClawAt_(openClawParse(t, path), "agents", "defaults", "modelPolicy", "allow")
		if want := append(slices.Clone(allow), "magpie/*"); !reflect.DeepEqual(got, want) {
			t.Fatalf("allow after a pick: %v, want %v", got, want)
		}
		if err := a.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if got := openClawAt_(openClawParse(t, path), "agents", "defaults", "modelPolicy", "allow"); !reflect.DeepEqual(got, allow) {
			t.Fatalf("allow after Disconnect: %v", got)
		}
	})
	// an agent's own list replaces the default one for it: one naming
	// some of magpie's gets the rest, one naming none stays off magpie
	t.Run("agent's own", func(t *testing.T) {
		home, path := openClawHomeWith(t, openClawConfig)
		openClawSetAllow(t, path, []any{"magpie/group/*"}, "agents", "entries", "main", "modelPolicy", "allow")
		openClawSetAllow(t, path, []any{"deepseek/*"}, "agents", "entries", "work.bot", "modelPolicy", "allow")
		a := openClaw(home)
		if err := a.Pick("model", "magpie/kimi/k2"); err != nil {
			t.Fatal(err)
		}
		m := openClawParse(t, path)
		if got := openClawAt_(m, "agents", "entries", "main", "modelPolicy", "allow"); !reflect.DeepEqual(got, []any{"magpie/group/*", "magpie/*"}) {
			t.Fatalf("main's allow: %v", got)
		}
		if got := openClawAt_(m, "agents", "entries", "work.bot", "modelPolicy", "allow"); !reflect.DeepEqual(got, []any{"deepseek/*"}) {
			t.Fatalf("an agent kept off magpie got it: %v", got)
		}
		if got := openClawAt_(m, "agents", "defaults", "modelPolicy"); got != nil {
			t.Fatalf("no default list, but one was written: %v", got)
		}
		if err := a.Disconnect(); err != nil {
			t.Fatal(err)
		}
		if got := openClawAt_(openClawParse(t, path), "agents", "entries", "main", "modelPolicy", "allow"); !reflect.DeepEqual(got, []any{"magpie/group/*"}) {
			t.Fatalf("main's allow after Disconnect: %v", got)
		}
	})
}

// A model of OpenClaw's own picked while it is on magpie takes magpie
// out, and keeps the fallbacks.
func TestOpenClawOwnModelTakesMagpieOut(t *testing.T) {
	home, path := openClawHomeWith(t, openClawConfig)
	a := openClaw(home)
	if err := a.Pick("model", "magpie/kimi/k2"); err != nil {
		t.Fatal(err)
	}
	if err := a.Pick("model", "deepseek/deepseek-v4-flash"); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(openClawConfig, `"primary": "deepseek/deepseek-v4-pro"`, `"primary": "deepseek/deepseek-v4-flash"`, 1)
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if a.Wired() {
		t.Fatal("still wired")
	}
}

// What the user sets in magpie's provider — a header, a timeout, a
// model's maxTokens — is theirs: a catalog sync rewrites the endpoint and
// the models, not those. A sync with nothing to change doesn't write.
func TestOpenClawSyncKeepsTheirs(t *testing.T) {
	home, path := openClawHomeWith(t, openClawConfig)
	a := openClaw(home)
	if err := a.Pick("model", "magpie/kimi/k2"); err != nil {
		t.Fatal(err)
	}
	m := openClawParse(t, path)
	p := openClawAt_(m, "models", "providers", "magpie").(map[string]any)
	p["headers"] = map[string]any{"X-Mine": "1"}
	p["timeoutSeconds"] = 600
	p["baseUrl"] = "http://127.0.0.1:1/v1"
	for _, x := range p["models"].([]any) {
		if e := x.(map[string]any); e["id"] == "kimi/k2" {
			e["maxTokens"] = 32000
			e["reasoning"] = false
		}
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	writeFile(t, path, string(b)+"\n")
	if c := a.Check(); !strings.Contains(c, "baseUrl") {
		t.Fatalf("check with the URL changed: %q", c)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	p = openClawAt_(openClawParse(t, path), "models", "providers", "magpie").(map[string]any)
	if p["baseUrl"] != here(home).v1() || p["timeoutSeconds"] != float64(600) || !reflect.DeepEqual(p["headers"], map[string]any{"X-Mine": "1"}) {
		t.Fatalf("after a sync: %v", p)
	}
	for _, x := range p["models"].([]any) {
		if e := x.(map[string]any); e["id"] == "kimi/k2" && (e["maxTokens"] != float64(32000) || e["reasoning"] != true) {
			t.Fatalf("k2 after a sync: %v", e)
		}
	}
	if a.Check() != "" {
		t.Fatalf("check: %s", a.Check())
	}
	st, _ := os.Stat(path)
	before, _ := os.ReadFile(path)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	st2, _ := os.Stat(path)
	if after, _ := os.ReadFile(path); string(after) != string(before) || !st2.ModTime().Equal(st.ModTime()) {
		t.Fatal("a sync with nothing to change wrote the file")
	}
}

// openclaw.json in JSON5, which OpenClaw reads and magpie can't, is left
// as it is, and said so.
func TestOpenClawJSON5LeftAlone(t *testing.T) {
	body := "// mine\n{\n  agents: { defaults: { model: 'deepseek/deepseek-v4-pro' } },\n}\n"
	home, path := openClawHomeWith(t, body)
	a := openClaw(home)
	if err := a.Pick("model", "magpie/kimi/k2"); err == nil {
		t.Fatal("a JSON5 file was written")
	}
	if got, _ := os.ReadFile(path); string(got) != body {
		t.Fatalf("changed:\n%s", got)
	}
	if c := a.Check(); !strings.Contains(c, "JSON5") {
		t.Fatalf("check: %q", c)
	}
}

// openclaw.json is where OpenClaw itself looks: $OPENCLAW_CONFIG_PATH, its
// state folder, a named profile's folder, ~ as $OPENCLAW_HOME.
func TestOpenClawPaths(t *testing.T) {
	home := t.TempDir()
	at := here(home)
	env := map[string]string{}
	set := func(k, v string) { env[k] = v; t.Setenv(k, v) }
	for _, k := range []string{"OPENCLAW_CONFIG_PATH", "OPENCLAW_STATE_DIR", "OPENCLAW_PROFILE", "OPENCLAW_HOME"} {
		set(k, "")
	}
	check := func(wantDir, wantPath string) {
		t.Helper()
		dir, path := openClawPaths(at)
		if dir != wantDir || path != wantPath {
			t.Fatalf("%v: %s %s, want %s %s", env, dir, path, wantDir, wantPath)
		}
	}
	def := filepath.Join(home, ".openclaw")
	check(def, filepath.Join(def, "openclaw.json"))
	set("OPENCLAW_PROFILE", "default")
	check(def, filepath.Join(def, "openclaw.json"))
	set("OPENCLAW_PROFILE", "../x")
	check(def, filepath.Join(def, "openclaw.json"))
	set("OPENCLAW_PROFILE", "Work")
	w := filepath.Join(home, ".openclaw-Work")
	check(w, filepath.Join(w, "openclaw.json"))
	set("OPENCLAW_HOME", "~/oc")
	w = filepath.Join(home, "oc", ".openclaw-Work")
	check(w, filepath.Join(w, "openclaw.json"))
	set("OPENCLAW_STATE_DIR", "~/state")
	s := filepath.Join(home, "oc", "state")
	check(s, filepath.Join(s, "openclaw.json"))
	set("OPENCLAW_CONFIG_PATH", filepath.Join(home, "cfg", "my.json"))
	check(s, filepath.Join(home, "cfg", "my.json"))
}
