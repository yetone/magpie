package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// The host's Bun transpiles on its own thread: on its pool of threads what
// each of them took stayed with the process. The user's own word on it is
// kept, and host.js isn't told to take that away.
func TestHostTranspilesOnOneThread(t *testing.T) {
	env := hostEnv([]string{"PATH=/usr/bin", "MAGPIE_HOST_ONLY=PATH"})
	for _, want := range []string{syncTranspile + "=1", "MAGPIE_HOST_ONLY=" + syncTranspile} {
		if !slices.Contains(env, want) {
			t.Errorf("no %s in %q", want, env)
		}
	}
	if slices.Contains(env, "MAGPIE_HOST_ONLY=PATH") {
		t.Errorf("the environment's own MAGPIE_HOST_ONLY passed on: %q", env)
	}
	env = hostEnv([]string{"PATH=/usr/bin", syncTranspile + "=0"})
	if !slices.Contains(env, syncTranspile+"=0") || slices.Contains(env, syncTranspile+"=1") {
		t.Errorf("the user's own %s=0 is not what the host has: %q", syncTranspile, env)
	}
	for _, e := range env {
		if strings.HasPrefix(e, "MAGPIE_HOST_ONLY=") {
			t.Errorf("host.js is told to take out the user's own: %s", e)
		}
	}
}

// A Bun that doesn't know the variable would have its pool again without a
// word: this one names it.
func TestBunKnowsSyncTranspile(t *testing.T) {
	b, err := os.ReadFile(testenv.Bun(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(b) < 10<<20 {
		t.Skip("bun here is a script that starts another")
	}
	if !bytes.Contains(b, []byte(syncTranspile)) {
		t.Errorf("Bun has no %s any more: measure the host again (docs/subsystems/provider-plugins.md)", syncTranspile)
	}
}

// hostOnlySeen loads a plugin that starts programs in each way it can, and
// gives what syncTranspile and MAGPIE_HOST_ONLY are in the plugin and in
// each of them.
func hostOnlySeen(t *testing.T) map[string][]string {
	t.Helper()
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dir := t.TempDir()
	out := filepath.Join(dir, "seen.json")
	t.Setenv("ENVCO_OUT", out)
	if err := os.WriteFile(filepath.Join(dir, "say.js"), []byte(`const e = process.env
console.log(JSON.stringify([e.`+syncTranspile+` ?? "", e.MAGPIE_HOST_ONLY ?? ""]))
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(`import { execFileSync } from "node:child_process"
import { writeFileSync } from "node:fs"
const say = import.meta.dir + "/say.js", bun = process.execPath
const seen = {
  plugin: [process.env.`+syncTranspile+` ?? "", process.env.MAGPIE_HOST_ONLY ?? ""],
  spawn: JSON.parse(await new Response(Bun.spawn([bun, say], { stdout: "pipe" }).stdout).text()),
  spawnSync: JSON.parse(Bun.spawnSync([bun, say]).stdout.toString()),
  node: JSON.parse(execFileSync(bun, [say]).toString()),
  shell: JSON.parse(await Bun.$`+"`${bun} ${say}`"+`.text()),
}
writeFileSync(process.env.ENVCO_OUT, JSON.stringify(seen))
export const Envco = async () => ({
  config: async (cfg) => {
    cfg.provider ??= {}
    cfg.provider.envco ??= { name: "Envco", npm: "@ai-sdk/openai-compatible", api: "http://127.0.0.1:9/v1", models: { "env-1": {} } }
  },
  auth: { provider: "envco", methods: [{ type: "api", label: "API key" }] },
})
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(ctx, filepath.Join(dir, "index.js")); err != nil {
		t.Fatal(err)
	}
	// Add only lists it: signing in is what has the host load it.
	if _, err := APIKey(ctx, "envco", 0, nil, "k1", NewAccount); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var seen map[string][]string
	if err := json.Unmarshal(b, &seen); err != nil || len(seen) != 5 {
		t.Fatalf("%q: %v", b, err)
	}
	return seen
}

// What magpie sets for the host's Bun stays with it: neither a plugin nor a
// program it starts, another Bun among them, has it.
func TestHostOnlyVariablesStayWithTheHost(t *testing.T) {
	t.Setenv(syncTranspile, "") // brought back when the test ends
	os.Unsetenv(syncTranspile)
	for who, got := range hostOnlySeen(t) {
		if !slices.Equal(got, []string{"", ""}) {
			t.Errorf("%s has %q", who, got)
		}
	}
}

// The user's own goes to all of them, as the rest of the environment does.
func TestUsersSyncTranspileReachesPlugins(t *testing.T) {
	t.Setenv(syncTranspile, "0")
	for who, got := range hostOnlySeen(t) {
		if !slices.Equal(got, []string{"0", ""}) {
			t.Errorf("%s has %q, want the user's own 0", who, got)
		}
	}
}
