package agent

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// T3 Code gives an instance's launch arguments to Claude Code and Codex on
// their command lines, which every account on the computer reads with ps:
// while a key is asked here, to keep those accounts out, neither instance's
// has it. Codex reads it from its instance's environment (env_key), Claude
// Code by an apiKeyHelper from its own. Off again, both are as they were,
// and variables of the user's own stay through it.
func TestT3CodeKeyOnNoCommandLine(t *testing.T) {
	home := syncHome(t)
	t.Setenv("T3CODE_HOME", "")
	t.Setenv("MAGPIE_ADDR", "")
	setPort(t, 3591)
	was := t3OS
	t.Cleanup(func() { t3OS = was })
	t3OS = "linux"
	if err := provider.Save(provider.Provider{ID: "resp", Name: "Resp", Key: "k", Responses: "http://127.0.0.1:1/v1", Models: []string{"gpt-5.5"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".t3", "userdata", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := t3code(home)
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	type variable struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	type instance struct {
		Environment []variable `json:"environment"`
		Config      struct {
			LaunchArgs string `json:"launchArgs"`
		} `json:"config"`
	}
	read := func(key string) (out instance) {
		t.Helper()
		raw, ok := edit.GetJSON(path, key)
		if !ok {
			t.Fatalf("no %s in %s", key, readFile(path))
		}
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	value := func(i instance, name string) string {
		for _, v := range i.Environment {
			if v.Name == name {
				return v.Value
			}
		}
		return ""
	}
	// a variable of the user's own on each
	mine := map[string]any{"name": "HTTPS_PROXY", "value": "http://127.0.0.1:9", "sensitive": false}
	for _, key := range []string{t3Instance, t3CodexInstance} {
		var env []any
		if raw, ok := edit.GetJSON(path, key+".environment"); ok {
			if err := json.Unmarshal([]byte(raw), &env); err != nil {
				t.Fatal(err)
			}
		}
		if err := edit.SetJSON(path, edit.KV{Path: key + ".environment", Value: append(env, mine)}); err != nil {
			t.Fatal(err)
		}
	}
	sync := func(when string) {
		t.Helper()
		if err := a.Sync(); err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if why := a.Check(); why != "" || !a.Wired() {
			t.Errorf("%s: wired %v, check %q", when, a.Wired(), why)
		}
		for _, key := range []string{t3Instance, t3CodexInstance} {
			if value(read(key), "HTTPS_PROXY") == "" {
				t.Errorf("%s: %s lost the user's variable", when, key)
			}
		}
		at := readFile(path)
		if err := a.Sync(); err != nil || readFile(path) != at {
			t.Errorf("%s: another sync writes again (%v):\n%s\n%s", when, err, at, readFile(path))
		}
	}
	sync("before")
	claude, codex := read(t3Instance), read(t3CodexInstance)

	if err := settings.SetLocalKey(true); err != nil {
		t.Fatal(err)
	}
	k := gateway.LocalKey()
	sync("on")
	c, x := read(t3Instance), read(t3CodexInstance)
	for name, args := range map[string]string{"Claude Code": c.Config.LaunchArgs, "Codex": x.Config.LaunchArgs} {
		if args == "" || strings.Contains(args, k) {
			t.Errorf("on: %s's command line: %s", name, args)
		}
	}
	over := t3Overrides(t, x.Config.LaunchArgs)
	if _, ok := over["model_providers.magpie.experimental_bearer_token"]; ok || over["model_providers.magpie.env_key"] != t3TOML(t3KeyVar) || value(x, t3KeyVar) != k {
		t.Errorf("on: Codex takes its key from %v, %q in its environment", over, value(x, t3KeyVar))
	}
	key := t3Key(gateway.URL())
	s := t3SettingsOf(c.Config.LaunchArgs).inline
	env, _ := s["env"].(map[string]any)
	if tok, ok := env["ANTHROPIC_AUTH_TOKEN"]; !ok || tok != "" {
		t.Errorf("on: a token would win over the helper: %v", env)
	}
	// without one, T3's probe reads the user's own Claude sign-in
	if env["ANTHROPIC_API_KEY"] != gateway.TokenFor(gateway.T3Key) {
		t.Errorf("on: ANTHROPIC_API_KEY %v", env["ANTHROPIC_API_KEY"])
	}
	if !strings.Contains(key, k) || value(c, t3KeyVar) != key || value(c, "ANTHROPIC_AUTH_TOKEN") != key {
		t.Errorf("on: Claude Code's environment %+v, want the key %q", c.Environment, key)
	}
	if helper, _ := s["apiKeyHelper"].(string); runtime.GOOS != "windows" {
		cmd := exec.Command("/bin/sh", "-c", helper)
		cmd.Env = []string{t3KeyVar + "=" + value(c, t3KeyVar)}
		if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != key {
			t.Errorf("on: apiKeyHelper %q says %q (%v)", helper, out, err)
		}
	}

	// Windows shows another account no command line, and has no sh
	t3OS = "windows"
	args, _ := t3ClaudeArgs(c.Config.LaunchArgs, gateway.URL())
	s = t3SettingsOf(args).inline
	env, _ = s["env"].(map[string]any)
	if _, ok := env["ANTHROPIC_API_KEY"]; ok || env["ANTHROPIC_AUTH_TOKEN"] != key || s["apiKeyHelper"] != nil {
		t.Errorf("on Windows: %v", s)
	}
	t3OS = "linux"

	if err := settings.SetLocalKey(false); err != nil {
		t.Fatal(err)
	}
	sync("off")
	c, x = read(t3Instance), read(t3CodexInstance)
	if c.Config.LaunchArgs != claude.Config.LaunchArgs || x.Config.LaunchArgs != codex.Config.LaunchArgs {
		t.Errorf("off: launch arguments\n%s\n%s\nwere\n%s\n%s", c.Config.LaunchArgs, x.Config.LaunchArgs, claude.Config.LaunchArgs, codex.Config.LaunchArgs)
	}
	if !slices.Equal(x.Environment, codex.Environment) || value(c, t3KeyVar) != "" || strings.Contains(readFile(path), k) {
		t.Errorf("off: the key is left:\n%s", readFile(path))
	}
	// magpie's variable goes with the last of the environment
	if err := settings.SetLocalKey(true); err != nil {
		t.Fatal(err)
	}
	if err := edit.SetJSON(path, edit.KV{Path: t3CodexInstance + ".environment", Value: []any{}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil || value(read(t3CodexInstance), t3KeyVar) != gateway.LocalKey() {
		t.Fatalf("on again: %v\n%s", err, readFile(path))
	}
	if err := settings.SetLocalKey(false); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if raw, ok := edit.GetJSON(path, t3CodexInstance+".environment"); ok {
		t.Errorf("off again: environment %s", raw)
	}
}

// An ANTHROPIC_API_KEY or apiKeyHelper of the user's in magpie's instance's
// own --settings: the first stays, on and off; the second is theirs again
// only as far as magpie didn't need its place.
func TestT3ClaudeArgsKeepsTheUsersAPIKey(t *testing.T) {
	syncHome(t)
	t.Setenv("MAGPIE_ADDR", "")
	was := t3OS
	t.Cleanup(func() { t3OS = was })
	t3OS = "linux"
	in := `--settings '{"apiKeyHelper":"mine.sh","env":{"ANTHROPIC_API_KEY":"mine"}}'`
	look := func(args string) (key, helper any) {
		s := t3SettingsOf(args).inline
		env, _ := s["env"].(map[string]any)
		return env["ANTHROPIC_API_KEY"], s["apiKeyHelper"]
	}
	out, _ := t3ClaudeArgs(in, gateway.URL())
	if key, helper := look(out); key != "mine" || helper != "mine.sh" {
		t.Errorf("no key asked: %v %v", key, helper)
	}
	if err := settings.SetLocalKey(true); err != nil {
		t.Fatal(err)
	}
	gateway.LocalKey()
	out, _ = t3ClaudeArgs(in, gateway.URL())
	if key, helper := look(out); key != "mine" || helper != t3KeyHelper {
		t.Errorf("a key asked: %v %v", key, helper)
	}
	if err := settings.SetLocalKey(false); err != nil {
		t.Fatal(err)
	}
	out, _ = t3ClaudeArgs(out, gateway.URL())
	if key, helper := look(out); key != "mine" || helper != nil {
		t.Errorf("off again: %v %v", key, helper)
	}
}
