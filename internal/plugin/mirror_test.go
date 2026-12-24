package plugin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/source"
)

// with 「国内镜像」, bun installs from npmmirror, unless the environment
// names a registry of its own
func TestBunInstallsFromChinaMirror(t *testing.T) {
	was := source.China
	t.Cleanup(func() { source.China = was })
	t.Setenv("BUN_CONFIG_REGISTRY", "")
	t.Setenv("NPM_CONFIG_REGISTRY", "")
	reg := func() []string {
		var out []string
		for _, kv := range bunCommand(context.Background(), "bun", t.TempDir(), "add", "x").Env {
			if k, _, _ := strings.Cut(kv, "="); k == "BUN_CONFIG_REGISTRY" && kv != "BUN_CONFIG_REGISTRY=" {
				out = append(out, kv)
			}
		}
		return out
	}
	source.China = func() bool { return false }
	if r := reg(); len(r) != 0 {
		t.Fatalf("switch off: %q", r)
	}
	source.China = func() bool { return true }
	if r := reg(); !slices.Equal(r, []string{"BUN_CONFIG_REGISTRY=https://registry.npmmirror.com/"}) {
		t.Fatalf("switch on: %q", r)
	}
	t.Setenv("NPM_CONFIG_REGISTRY", "https://npm.example/")
	if r := reg(); len(r) != 0 {
		t.Fatalf("a registry of the user's own: %q", r)
	}
}

// bunCommandAsBuilt is bunCommand as magpie has it, before any test
// stubs it.
var bunCommandAsBuilt = bunCommand

// With 「国内镜像」, npmmirror copies a version some time after npm has it,
// days after at times (magpie-models-price 2.1.4: on npm, still 2.1.3 on
// npmmirror four days on). npm's own is asked beside the mirror and the
// newer answer is npm's newest; the mirror's stands where npm doesn't
// answer within npmGrace of it, or fails.
func TestNPMLatestPastALaggingMirror(t *testing.T) {
	was := source.China
	t.Cleanup(func() { source.China = was })
	source.China = func() bool { return true }
	t.Setenv("BUN_CONFIG_REGISTRY", "")
	t.Setenv("NPM_CONFIG_REGISTRY", "")
	var mode atomic.Value
	mode.Store("up")
	hang := make(chan struct{})
	defer close(hang)
	fakeNPM(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/downloads/") {
			w.Write([]byte(`{"downloads":5}`))
			return
		}
		switch mode.Load() {
		case "hang":
			select {
			case <-hang:
			case <-r.Context().Done():
			}
			return
		case "down":
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		// after the mirror, within npmGrace of it
		time.Sleep(50 * time.Millisecond)
		w.Write([]byte(`{"version":"2.1.4"}`))
	})
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"version":"2.1.3"}`))
	}))
	defer mirror.Close()
	mirrorOf, grace := npmMirrorOf, npmGrace
	npmMirrorOf = func(u string) string {
		if rest, ok := strings.CutPrefix(u, npmRegistry); ok {
			return mirror.URL + rest
		}
		return ""
	}
	npmGrace = 300 * time.Millisecond
	t.Cleanup(func() { npmMirrorOf, npmGrace = mirrorOf, grace })
	for _, c := range []struct{ mode, want string }{{"up", "2.1.4"}, {"hang", "2.1.3"}, {"down", "2.1.3"}} {
		mode.Store(c.mode)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		start := time.Now()
		got, err := npmAsk(ctx, "magpie-models-price")
		cancel()
		if err != nil || got.Version != c.want {
			t.Errorf("npm %s: %q, %v; want %s", c.mode, got.Version, err, c.want)
		}
		if took := time.Since(start); c.mode == "hang" && took > 5*time.Second {
			t.Errorf("npm hanging: waited %v for it", took)
		}
	}
}

// A version npm has and npmmirror hasn't copied yet is added from npm's
// own registry: with 「国内镜像」 bun installs from the mirror, which has no
// such version (Bun 1.4.5: `No version matching "2.1.4" found for
// specifier …`), and the page's newest, now asked of npm too, couldn't be
// installed. A registry the user names stays the only one.
func TestAddPastALaggingMirror(t *testing.T) {
	was := source.China
	t.Cleanup(func() { source.China = was })
	source.China = func() bool { return true }
	t.Setenv("BUN_CONFIG_REGISTRY", "")
	t.Setenv("NPM_CONFIG_REGISTRY", "")
	depsSandbox(t, nil, `{"plugins":[]}`)
	fakeNPM(t, npmAnswer)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "bun.log")
	bunCommand = func(ctx context.Context, bun, dir string, args ...string) *exec.Cmd {
		built := bunCommandAsBuilt(ctx, bun, dir, args...)
		cmd := exec.CommandContext(ctx, self, args...)
		cmd.Dir = dir
		cmd.Env = append(built.Env, "MAGPIE_FAKE_BUN=1", "MAGPIE_FAKE_BUN_LOG="+log, "MAGPIE_FAKE_BUN_MIRROR_LACKS=2.1.4")
		return cmd
	}
	const spec = "magpie-models-price@2.1.4"
	if _, err := AddExact(ctxMinute(t), spec); err != nil {
		t.Fatalf("add of a version the mirror lacks: %v", err)
	}
	if d := depsOf(t); d["magpie-models-price"] != spec {
		t.Fatalf("not a dependency at 2.1.4: %v", d)
	}
	b, _ := os.ReadFile(log)
	var from []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if what, r, ok := strings.Cut(l, " registry="); ok {
			what, _, _ = strings.Cut(what, "add ")
			from = append(from, what+r)
		}
	}
	// the add in plugins/ is of the registry it was had from, or Bun
	// wouldn't find it in its cache
	if want := []string{"fetch: " + source.NPMMirror + "/", "fetch: " + npmDefault + "/", npmDefault + "/"}; !slices.Equal(from, want) {
		t.Fatalf("added from %q, want the mirror and then npm's own: %q", from, want)
	}
	// a registry of the user's own is never put aside
	t.Setenv("NPM_CONFIG_REGISTRY", "https://npm.example/")
	if r := registryEnvFor(npmOwn(context.Background()), nil); r != nil {
		t.Fatalf("npm's own over the user's registry: %q", r)
	}
}
