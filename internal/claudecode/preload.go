package claudecode

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/proc"
)

// The Claude subscription's runs stream a reply as Anthropic sends it, and
// carry the turn's safeguards and effort, through the helper's tap: a
// script Bun loads before Claude Code, named by BUN_OPTIONS (claudetui's
// tap.go). Claude Code 2.1.339 and later ignore BUN_OPTIONS (#9445): with
// no tap a reply is told whole once it ends, so a client waits for all of
// it before its first word, and the safeguards are not set. Each build
// magpie downloads is asked whether it loads such a script before it is
// run; one that doesn't is listed (Root/no-preload), never downloaded
// again or run while one that does is here, and lastLoading is
// downloaded in its place. A later release that loads it again is taken
// as before.

// lastLoading is the newest release known to load BUN_OPTIONS' preload:
// 2.1.338 was never released, and 2.1.339, 2.1.340 and 2.1.341 don't.
const lastLoading = "2.1.337"

// refusedFile lists, one a line, the versions found not to load the
// preload.
func refusedFile() string { return filepath.Join(Root(), "no-preload") }

// refused is the versions found not to load the preload.
func refused() []string {
	b, err := os.ReadFile(refusedFile())
	if err != nil {
		return nil
	}
	var vs []string
	for _, l := range strings.Fields(string(b)) {
		if versionRe.MatchString(l) {
			vs = append(vs, l)
		}
	}
	return vs
}

func isRefused(v string) bool { return slices.Contains(refused(), v) }

// HeldBack is the newest release after v found not to load the tap, ""
// when there is none: magpie's download stays at v because of it, which
// the Agents card says (wallance on Discord read 2.1.337 beside a
// Claude Code at 2.1.353 as magpie not keeping it current).
func HeldBack(v string) string {
	held := ""
	if !versionRe.MatchString(v) {
		return ""
	}
	for _, r := range refused() {
		if newer(r, v) && (held == "" || newer(r, held)) {
			held = r
		}
	}
	return held
}

// refuse lists v, written whole to a file beside the list and renamed over
// it: a Downloaded reading it meanwhile reads the old list or the new one.
func refuse(v string) {
	vs := refused()
	if slices.Contains(vs, v) {
		return
	}
	vs = append(vs, v)
	if os.MkdirAll(Root(), 0o755) != nil {
		return
	}
	tmp := refusedFile() + ".tmp"
	if os.WriteFile(tmp, []byte(strings.Join(vs, "\n")+"\n"), 0o644) != nil {
		os.Remove(tmp)
		return
	}
	if os.Rename(tmp, refusedFile()) != nil {
		os.Remove(tmp)
	}
}

// loadsPreload is whether the Claude Code at path loads a script BUN_OPTIONS
// names with --preload; known is false when that couldn't be found out (it
// didn't run, or took too long), which changes nothing. A var for tests.
var loadsPreload = func(path string) (loads, known bool) {
	st, err := os.Stat(path)
	if err != nil {
		return false, false
	}
	stamp := fmt.Sprint(path, st.Size(), st.ModTime().UnixNano())
	preloads.Lock()
	e, ok := preloads.m[stamp]
	preloads.Unlock()
	if ok {
		return e, true
	}
	loads, known = probePreload(path)
	if known {
		preloads.Lock()
		preloads.m[stamp] = loads
		preloads.Unlock()
	}
	return loads, known
}

var preloads = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

// preloadWait bounds the probe: a ~200 MB build's first start on a
// container's slow disk takes a few seconds.
var preloadWait = 30 * time.Second

// probePreload runs path --version with BUN_OPTIONS naming a script that
// prints a word of its own and exits: a build that loads it says that word
// and never starts, one that doesn't says its version.
func probePreload(path string) (loads, known bool) {
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return false, false
	}
	word := "claude-preload-" + hex.EncodeToString(nonce[:])
	dir, err := appdir.MkdirTemp("", "claude-preload-")
	if err != nil {
		return false, false
	}
	defer os.RemoveAll(dir)
	script := filepath.Join(dir, "probe.js")
	if os.WriteFile(script, []byte("console.log("+fmt.Sprintf("%q", word)+");\nprocess.exit(0);\n"), 0o600) != nil {
		return false, false
	}
	if runtime.GOOS == "windows" {
		script = filepath.ToSlash(script)
	}
	// BUN_OPTIONS is split at whitespace, with no quoting
	if strings.ContainsAny(script, " \t\r\n") {
		return false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), preloadWait)
	defer cancel()
	cmd := proc.ProbeContext(ctx, path, "--version")
	cmd.Stdin = nil
	env := make([]string, 0, len(os.Environ())+3)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "BUN_OPTIONS=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "BUN_OPTIONS=--preload "+script, "DISABLE_AUTOUPDATER=1", "NO_COLOR=1")
	out, err := proc.CombinedOutputOf(cmd)
	if ctx.Err() != nil {
		return false, false
	}
	if bytes.Contains(out, []byte(word)) {
		return true, true
	}
	// one that ran and said nothing, or couldn't start, says nothing either
	if err != nil || semverOf(string(out)) == "" {
		return false, false
	}
	return false, true
}
