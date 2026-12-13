package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// A plugin with a service of its own is told where magpie's gateway is:
// Magiczerowxy/magpie-chat's chat server asks MAGPIE_ADDR, then 3425, so
// with the port set in Settings its model list was empty and every
// message failed (yuesh1_ on X, Magiczerowxy/magpie-chat#1). The host is
// told Settings' port, started again when it moves, and a MAGPIE_ADDR
// magpie runs under, on loopback when it listens on every interface.
func TestHostToldTheGatewayAddress(t *testing.T) {
	sandbox(t)
	t.Setenv("MAGPIE_ADDR", "")
	os.Unsetenv("MAGPIE_ADDR")
	was := proxyLookNone
	proxyLookNone = 0
	t.Cleanup(func() { proxyLookNone = was })
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	out := filepath.Join(t.TempDir(), "addr")
	t.Setenv("ADDR_PROBE_OUT", out)
	dir := filepath.Join(t.TempDir(), "addr-probe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"package.json": `{"name": "addr-probe", "version": "0.0.1", "type": "module", "main": "./index.mjs"}`,
		// as magpie-chat's index.mjs, which starts its server on import
		"index.mjs": `import { writeFileSync } from "node:fs"
writeFileSync(process.env.ADDR_PROBE_OUT, process.env.MAGPIE_ADDR ?? "unset")
export default { id: "addr-probe", server: async () => ({}) }
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	setPort := func(p int) {
		t.Helper()
		s := settings.Load()
		s.Port = p
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	told := func() string {
		t.Helper()
		if err := Warm(ctx); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("the plugin didn't load: %v", err)
		}
		return string(b)
	}

	setPort(3591)
	if _, err := Add(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if got := told(); got != "127.0.0.1:3591" {
		t.Fatalf("with Settings' port 3591 the plugin was told MAGPIE_ADDR=%s", got)
	}
	// the port moves in Settings: the page opened next has a host told so
	setPort(3592)
	if got := told(); got != "127.0.0.1:3592" {
		t.Errorf("after the port moved to 3592 the plugin was told MAGPIE_ADDR=%s", got)
	}
	// magpie's own MAGPIE_ADDR comes first, reached on loopback
	t.Setenv("MAGPIE_ADDR", "0.0.0.0:4999")
	Restart()
	if got := told(); got != "127.0.0.1:4999" {
		t.Errorf("under MAGPIE_ADDR=0.0.0.0:4999 the plugin was told MAGPIE_ADDR=%s", got)
	}
}

// While a key is asked of this computer's apps too (Settings → Network
// and sharing → Advanced → Require a key on this computer, mrchi110108 on
// X), a plugin's own calls to the gateway need it: the host is told it as
// MAGPIE_KEY, which the community plugins' servers send, and a host
// started before it was asked, or before it no longer was, gives way to
// one told so.
func TestHostToldTheKeyHere(t *testing.T) {
	sandbox(t)
	t.Setenv("MAGPIE_ADDR", "")
	os.Unsetenv("MAGPIE_ADDR")
	t.Setenv("MAGPIE_KEY", "")
	os.Unsetenv("MAGPIE_KEY")
	was := proxyLookNone
	proxyLookNone = 0
	t.Cleanup(func() { proxyLookNone = was })
	key := ""
	hk := HostKey
	HostKey = func() string { return key }
	t.Cleanup(func() { HostKey = hk })
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	out := filepath.Join(t.TempDir(), "key")
	t.Setenv("KEY_PROBE_OUT", out)
	dir := filepath.Join(t.TempDir(), "key-probe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"package.json": `{"name": "key-probe", "version": "0.0.1", "type": "module", "main": "./index.mjs"}`,
		"index.mjs": `import { writeFileSync } from "node:fs"
writeFileSync(process.env.KEY_PROBE_OUT, process.env.MAGPIE_KEY ?? "unset")
export default { id: "key-probe", server: async () => ({}) }
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	told := func() string {
		t.Helper()
		if err := Warm(ctx); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("the plugin didn't load: %v", err)
		}
		return string(b)
	}
	if _, err := Add(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if got := told(); got != "unset" {
		t.Fatalf("no key asked, yet the plugin was told MAGPIE_KEY=%s", got)
	}
	key = "local-" + strings.Repeat("ab", 24)
	if got := told(); got != key {
		t.Errorf("a key asked here, the plugin was told MAGPIE_KEY=%s", got)
	}
	// a key of the user's own, in magpie's env, stays theirs
	t.Setenv("MAGPIE_KEY", "sk-magpie-mine")
	Restart()
	if got := told(); got != "sk-magpie-mine" {
		t.Errorf("under MAGPIE_KEY=sk-magpie-mine the plugin was told MAGPIE_KEY=%s", got)
	}
	t.Setenv("MAGPIE_KEY", "")
	os.Unsetenv("MAGPIE_KEY")
	key = ""
	if got := told(); got != "unset" {
		t.Errorf("no key asked any more, yet the plugin was told MAGPIE_KEY=%s", got)
	}
}
