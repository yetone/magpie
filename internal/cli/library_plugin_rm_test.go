package cli

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/testenv"
)

func putFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ylorn's plugin: hooks/hooks.json alone, with one PreToolUse hook whose
// matcher only Claude Code has a meaning for.
const probeHooks = `{"hooks":{"PreToolUse":[{"matcher":"ZZNever","hooks":[{"type":"command","command":"true"}]}]}}`

// slowCodex stands in for Codex's plugin commands: each takes half a second,
// and leaves config.toml as Codex 0.180.0 does.
const slowCodex = `#!/bin/sh
PATH=/usr/bin:/bin
f="$CODEX_HOME/config.toml"
sleep 0.5
case "$*" in
"plugin marketplace add "*) printf '\n[marketplaces.magpie-library]\nsource_type = "local"\nsource = "%s"\n' "$(cd "$4" && pwd -P)" >> "$f" ;;
"plugin marketplace remove "*) : > "$f" ;;
"plugin add "*) printf '\n[plugins."%s"]\nenabled = true\n' "$3" >> "$f" ;;
"plugin remove "*) sed '/^\[plugins\./,$d' "$f" > "$f.new" && mv "$f.new" "$f" ;;
*) echo "not faked: $*" >&2; exit 1 ;;
esac
`

// magpie library plugin rm ends with the plugin out of Codex's own plugins,
// and import with it in: both ended before Codex's command had run, and the
// plugin stayed in config.toml until the next sync (ylorn on Discord).
func TestLibraryPluginRmTakesItOutOfCodex(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for Codex is a shell script")
	}
	proj := projectSandbox(t)
	h := os.Getenv("HOME")
	testenv.Program(t, filepath.Join(h, "bin", "codex"), slowCodex)
	was := library.NativeDelivery(true)
	t.Cleanup(func() { library.Settled(); library.NativeDelivery(was) })
	kit := filepath.Join(filepath.Dir(proj), "pkgs", "hookprobe")
	putFile(t, filepath.Join(kit, ".claude-plugin/plugin.json"), `{"name":"hookprobe","version":"1.0.0"}`)
	putFile(t, filepath.Join(kit, "hooks/hooks.json"), probeHooks)

	cmd := func(args ...string) {
		t.Helper()
		old := os.Stdout
		null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer null.Close()
		os.Stdout = null
		err = run(append([]string{"library", "plugin"}, args...))
		os.Stdout = old
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	config := func() string {
		t.Helper()
		f, err := os.Open(filepath.Join(h, ".codex/config.toml"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		b, _ := io.ReadAll(f)
		return string(b)
	}
	cmd("import", kit, "agents=codex")
	if got := config(); !strings.Contains(got, `[plugins."hookprobe@magpie-library"]`) {
		t.Fatalf("imported, and codex hasn't it:\n%s", got)
	}
	cmd("rm", "hookprobe")
	if got := config(); strings.Contains(got, "magpie-library") {
		t.Errorf("removed, and codex still has it:\n%s", got)
	}
}
