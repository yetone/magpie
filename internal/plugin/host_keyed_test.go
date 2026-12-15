package plugin

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// While a key is asked on this computer too (Settings › Network and
// sharing › Advanced › Require a key on this computer), a plugin that
// reads only MAGPIE_ADDR and calls the gateway with no key, or with
// magpie's bare token, was refused: chat, fingerprint and agent-console
// among them (mrchi110108 on X, #10253). The host's preload (opens.js)
// puts the key on every such call, in the host and in a Bun program a
// plugin starts, through fetch and node:http alike, and leaves a call with
// a key of its own, or to another port, as it was.
func TestPluginCallsToTheGatewayCarryTheKeyHere(t *testing.T) {
	sandbox(t)
	t.Setenv("MAGPIE_KEY", "")
	os.Unsetenv("MAGPIE_KEY")
	was := proxyLookNone
	proxyLookNone = 0
	t.Cleanup(func() { proxyLookNone = was })

	var mu sync.Mutex
	seen := map[string]string{}
	record := func(where string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			seen[where+r.URL.Path] = r.Header.Get("Authorization") + "|" + r.Header.Get("X-Api-Key")
			mu.Unlock()
			w.Write([]byte(`{}`))
		}
	}
	gw := httptest.NewServer(record("gw"))
	defer gw.Close()
	other := httptest.NewServer(record("other"))
	defer other.Close()
	addr := strings.TrimPrefix(gw.URL, "http://")
	port := addr[strings.LastIndex(addr, ":")+1:]
	t.Setenv("MAGPIE_ADDR", addr)
	t.Setenv("OTHER_URL", other.URL)

	key := "local-" + strings.Repeat("cd", 24)
	hk := HostKey
	HostKey = func() string { return key }
	t.Cleanup(func() { HostKey = hk })
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	out := filepath.Join(t.TempDir(), "done")
	t.Setenv("KEYED_PROBE_OUT", out)
	dir := filepath.Join(t.TempDir(), "keyed-probe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"package.json": `{"name": "keyed-probe", "version": "0.0.1", "type": "module", "main": "./index.mjs"}`,
		// as magpie-chat's server and agent-console's daemon call the
		// gateway: by MAGPIE_ADDR, with no key or with the bare token
		"index.mjs": `import { writeFileSync } from "node:fs"
import http from "node:http"
const gw = "http://" + process.env.MAGPIE_ADDR
const errs = []
const go = async (what, p) => { try { await p } catch (e) { errs.push(what + ": " + e) } }
await go("none", fetch(gw + "/none"))
await go("localhost", fetch("http://localhost:" + new URL(gw).port + "/localhost"))
await go("request", fetch(new Request(gw + "/request")))
await go("token", fetch(gw + "/token", { headers: { authorization: "Bearer magpie-agent-console", "x-api-key": "magpie-agent-console" } }))
await go("bare", fetch(gw + "/bare", { headers: { "x-api-key": "magpie" } }))
await go("own", fetch(gw + "/own", { headers: { authorization: "Bearer sk-magpie-key-0123" } }))
await go("query", fetch(gw + "/query?key=sk-magpie-key-0123"))
await go("other", fetch(process.env.OTHER_URL + "/other"))
await go("http", new Promise((ok, bad) => http.get(gw + "/http", (r) => { r.resume(); r.on("end", ok) }).on("error", bad)))
await go("http-opts", new Promise((ok, bad) => http.request({ hostname: "127.0.0.1", port: Number(new URL(gw).port), path: "/http-opts", headers: { "x-api-key": "magpie-chat" } }, (r) => { r.resume(); r.on("end", ok) }).on("error", bad).end()))
const child = Bun.spawn([process.execPath, "-e", "await fetch('" + gw + "/child')"], { stderr: "pipe" })
if (await child.exited !== 0) errs.push("child: " + await new Response(child.stderr).text())
writeFileSync(process.env.KEYED_PROBE_OUT, JSON.stringify(errs))
export default { id: "keyed-probe", server: async () => ({}) }
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func() map[string]string {
		t.Helper()
		os.Remove(out)
		mu.Lock()
		clear(seen)
		mu.Unlock()
		if err := Warm(ctx); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("the plugin didn't load: %v", err)
		}
		var errs []string
		if json.Unmarshal(b, &errs) != nil || len(errs) > 0 {
			t.Fatalf("the plugin's calls failed: %s", b)
		}
		mu.Lock()
		defer mu.Unlock()
		return maps.Clone(seen)
	}
	if _, err := Add(ctx, dir); err != nil {
		t.Fatal(err)
	}
	got := run()
	bearer := "Bearer " + key + "|"
	for path, want := range map[string]string{
		"gw/none":      bearer,
		"gw/localhost": bearer,
		"gw/request":   bearer,
		"gw/http":      bearer,
		"gw/child":     bearer,
		// the bare token, as an agent's, is the key with the agent after it
		"gw/token":     "Bearer " + key + "-agent-console|" + key + "-agent-console",
		"gw/bare":      "|" + key,
		"gw/http-opts": "|" + key + "-chat",
		// a key of the call's own, and another port, as they were
		"gw/own":      "Bearer sk-magpie-key-0123|",
		"gw/query":    "|",
		"other/other": "|",
	} {
		if got[path] != want {
			t.Errorf("%s (gateway on port %s) carried %q, want %q", path, port, got[path], want)
		}
	}

	// no key asked: every call goes as the plugin made it
	key = ""
	Restart()
	got = run()
	for path, want := range map[string]string{
		"gw/none":  "|",
		"gw/child": "|",
		"gw/token": "Bearer magpie-agent-console|magpie-agent-console",
	} {
		if got[path] != want {
			t.Errorf("no key asked, %s carried %q, want %q", path, got[path], want)
		}
	}
}
