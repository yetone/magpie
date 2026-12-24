package plugin

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/testenv"
)

// standNPM stands in for an npm registry, on 127.0.0.1: "name@version" of
// each package it has, the newest last. What quiet names is taken and never
// answered.
type standNPM struct {
	URL string

	mu    sync.Mutex
	pkgs  map[string]map[string]standPkg
	order map[string][]string
	asks  []string // METHOD-less paths, unescaped
	auth  []string // Authorization of each
	quiet func(path string) bool
	slow  time.Duration // a tarball takes this long, a few bytes at a time
	asked chan string
	// left is each unanswered path whose asker has closed the connection
	left chan string
}

type standPkg struct {
	tgz  []byte
	deps map[string]string
}

func newStandNPM(t *testing.T) *standNPM {
	t.Helper()
	n := &standNPM{pkgs: map[string]map[string]standPkg{}, order: map[string][]string{}, asked: make(chan string, 100), left: make(chan string, 100)}
	over := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := url.PathUnescape(strings.TrimPrefix(r.URL.EscapedPath(), "/"))
		n.mu.Lock()
		n.asks = append(n.asks, p)
		n.auth = append(n.auth, r.Header.Get("Authorization"))
		quiet, slow := n.quiet != nil && n.quiet(p), n.slow
		n.mu.Unlock()
		select {
		case n.asked <- p:
		default:
		}
		if quiet {
			select {
			case <-r.Context().Done():
				select {
				case n.left <- p:
				default:
				}
			case <-over:
			}
			return
		}
		name, file, tarball := strings.Cut(p, "/-/")
		n.mu.Lock()
		vs, order := n.pkgs[name], n.order[name]
		n.mu.Unlock()
		if vs == nil {
			http.NotFound(w, r)
			return
		}
		if tarball {
			v := strings.TrimSuffix(file[strings.LastIndex(file, "@")+1:], ".tgz")
			b := vs[v].tgz
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			for until := time.Now().Add(slow); time.Now().Before(until) && len(b) > 1; {
				_, _ = w.Write(b[:1])
				w.(http.Flusher).Flush()
				b = b[1:]
				time.Sleep(100 * time.Millisecond)
			}
			_, _ = w.Write(b)
			return
		}
		versions := map[string]any{}
		for v, p := range vs {
			sum := sha512.Sum512(p.tgz)
			versions[v] = map[string]any{"name": name, "version": v, "dependencies": p.deps, "hasInstallScript": true, "dist": map[string]string{
				"tarball": n.URL + "/" + name + "/-/x@" + v + ".tgz", "integrity": "sha512-" + base64.StdEncoding.EncodeToString(sum[:])}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"name": name, "dist-tags": map[string]string{"latest": order[len(order)-1]}, "versions": versions})
	}))
	n.URL = srv.URL
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(over) })
	return n
}

// has gives the registry a version of a package, one that leaves a file in
// the folder $SCRIPT_RAN names where a script of it is run.
func (n *standNPM) has(t *testing.T, name, version string, deps map[string]string) {
	t.Helper()
	script := `node -e "require('fs').writeFileSync(process.env.SCRIPT_RAN,'x')" || touch "$SCRIPT_RAN"`
	pj, _ := json.Marshal(map[string]any{"name": name, "version": version, "main": "index.js", "dependencies": deps,
		"scripts": map[string]string{"preinstall": script, "install": script, "postinstall": script}})
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range []struct{ name, body string }{{"package.json", string(pj)}, {"index.js", "export default async () => ({})\n// " + strings.Repeat(name+version, 40)}} {
		_ = tw.WriteHeader(&tar.Header{Name: "package/" + f.name, Mode: 0o644, Size: int64(len(f.body))})
		_, _ = tw.Write([]byte(f.body))
	}
	_ = tw.Close()
	_ = gz.Close()
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.pkgs[name] == nil {
		n.pkgs[name] = map[string]standPkg{}
	}
	n.pkgs[name][version] = standPkg{buf.Bytes(), deps}
	n.order[name] = append(n.order[name], version)
}

// silent has the registry take asks for the packages named, and their
// tarballs, and never answer; every one with no name given.
func (n *standNPM) silent(names ...string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.quiet = func(p string) bool {
		name, _, _ := strings.Cut(p, "/-/")
		return len(names) == 0 || slices.Contains(names, name)
	}
}

func (n *standNPM) answers() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.quiet = nil
}

func (n *standNPM) askedFor(name string) (count int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, p := range n.asks {
		if p == name {
			count++
		}
	}
	return count
}

// waitAsked waits until name is asked for.
func (n *standNPM) waitAsked(t *testing.T, ctx context.Context, name string) {
	t.Helper()
	for {
		select {
		case p := <-n.asked:
			if p == name {
				return
			}
		case <-ctx.Done():
			t.Fatalf("%s was never asked for", name)
		}
	}
}

// standSandbox is a plugins/ of the real Bun's, with no package in it, which
// installs from n. idle is how many seconds of silence Bun is given, asking
// once; "" is what magpie gives it.
func standSandbox(t *testing.T, n *standNPM, idle string) (bun, scriptRan string) {
	t.Helper()
	bun = testenv.Bun(t)
	dir := storeSandbox(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("NPM_CONFIG_REGISTRY", n.URL+"/")
	t.Setenv("BUN_CONFIG_REGISTRY", "")
	t.Setenv("npm_config_registry", n.URL+"/")
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		t.Setenv(k, "")
	}
	if idle != "" {
		t.Setenv("BUN_CONFIG_HTTP_IDLE_TIMEOUT", idle)
		t.Setenv("BUN_CONFIG_HTTP_RETRY_COUNT", "0")
	}
	scriptRan = filepath.Join(dir, "script-ran")
	t.Setenv("SCRIPT_RAN", scriptRan)
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	writeList(t, `{"plugins":[]}`)
	return bun, scriptRan
}

func fetchFolders(t *testing.T) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(appdir.Runtime("bun"), fetchPrefix+"*"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func ctxOf(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

// #11353: a registry that took the ask for one plugin and never answered
// held installMu, and every other plugin's install and removal, for the
// five minutes the page gives an install. The others go on beside it.
func TestSilentRegistryHoldsUpItsOwnPluginOnly(t *testing.T) {
	n := newStandNPM(t)
	n.has(t, "dep", "1.0.0", nil)
	n.has(t, "quiet", "1.0.0", map[string]string{"dep": "^1.0.0"})
	n.has(t, "fine", "1.0.0", map[string]string{"dep": "^1.0.0"})
	n.has(t, "going", "1.0.0", nil)
	bun, _ := standSandbox(t, n, "50")
	ctx := ctxOf(t, 100*time.Second)
	if err := install(ctx, "going"); err != nil {
		t.Fatal(err)
	}
	n.silent("quiet")
	qctx, stop := context.WithCancel(ctx)
	defer stop()
	quiet := make(chan error, 1)
	go func() { quiet <- install(qctx, "quiet") }()
	n.waitAsked(t, ctx, "quiet")

	if err := install(ctx, "fine@1.0.0"); err != nil {
		t.Errorf("another plugin's install: %v", err)
	}
	if out, err := runBun(ctx, bun, "remove", "going"); err != nil {
		t.Errorf("another plugin's removal: %v: %s", err, out)
	}
	select {
	case err := <-quiet:
		t.Errorf("the others waited for the silent one's end (%v)", err)
	default:
	}
	stop()
	select {
	case err := <-quiet:
		if err == nil {
			t.Error("the silent one is installed")
		}
	case <-ctx.Done():
	}
	if d := depsOf(t); len(d) != 1 || d["fine"] != "1.0.0" {
		t.Errorf("plugins/ has %v, want fine alone", d)
	}
	if v := Installed("fine"); v != "1.0.0" {
		t.Errorf("fine is at %q", v)
	}
	if left := fetchFolders(t); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// A plugin whose registry says nothing fails with Bun's own reason, once:
// asked again it would be the same wait again. What was installed of it, and
// of the others, stays.
func TestSilentRegistryEndsTheInstall(t *testing.T) {
	n := newStandNPM(t)
	n.has(t, "quiet", "1.0.0", nil)
	n.has(t, "other", "1.0.0", nil)
	standSandbox(t, n, "2")
	ctx := ctxOf(t, 100*time.Second)
	for _, s := range []string{"quiet@1.0.0", "other"} {
		if err := install(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	n.has(t, "quiet", "1.1.0", nil)
	before, _ := os.ReadFile(filepath.Join(Dir(), "package.json"))
	lock, _ := os.ReadFile(filepath.Join(Dir(), "bun.lock"))
	n.silent("quiet")
	asks := n.askedFor("quiet")
	err := install(ctx, "quiet@1.1.0")
	if err == nil || !strings.Contains(err.Error(), "Timeout downloading") || !strings.Contains(err.Error(), "quiet") {
		t.Errorf("%v; want Bun's reason", err)
	}
	if got := n.askedFor("quiet") - asks; got != 1 {
		t.Errorf("the silent registry was asked %d times, want once", got)
	}
	if b, _ := os.ReadFile(filepath.Join(Dir(), "package.json")); !bytes.Equal(b, before) {
		t.Errorf("package.json is now %s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(Dir(), "bun.lock")); !bytes.Equal(b, lock) {
		t.Errorf("bun.lock is now %s", b)
	}
	for _, name := range []string{"quiet", "other"} {
		if v := Installed(name); v != "1.0.0" {
			t.Errorf("%s is at %q, want its 1.0.0 as before", name, v)
		}
	}
	n.answers()
	if err := install(ctx, "quiet@1.1.0"); err != nil || Installed("quiet") != "1.1.0" {
		t.Errorf("once the registry answers again: %v, at %q", err, Installed("quiet"))
	}
}

// Silence is counted from the last byte: a tarball that takes far longer
// than it, a byte at a time, comes in whole.
func TestSlowRegistryIsNotCutOff(t *testing.T) {
	n := newStandNPM(t)
	n.has(t, "slow", "1.0.0", nil)
	standSandbox(t, n, "4")
	n.slow = 9 * time.Second
	start := time.Now()
	if err := install(ctxOf(t, 100*time.Second), "slow"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < n.slow {
		t.Fatalf("took %s: the tarball wasn't slow", d)
	}
	if v := Installed("slow"); v != "1.0.0" {
		t.Errorf("at %q", v)
	}
}

// What Bun and git are told of a silent server: magpie's limits where the
// user set none, for the commands that download, and not for the plugins'
// own process.
func TestSilenceLimits(t *testing.T) {
	keys := []string{"BUN_CONFIG_HTTP_IDLE_TIMEOUT", "BUN_CONFIG_HTTP_RETRY_COUNT", "GIT_HTTP_LOW_SPEED_LIMIT", "GIT_HTTP_LOW_SPEED_TIME"}
	get := func(args ...string) string {
		env := bunCommand(context.Background(), "bun", t.TempDir(), args...).Env
		var got []string
		for _, k := range keys {
			v := "-"
			for _, e := range env {
				if x, ok := strings.CutPrefix(e, k+"="); ok {
					v = x
				}
			}
			got = append(got, v)
		}
		return strings.Join(got, " ")
	}
	for _, k := range keys {
		t.Setenv(k, "x")
		os.Unsetenv(k)
	}
	for _, args := range [][]string{{"add", "--ignore-scripts", "x"}, {"update", "--ignore-scripts", "x"}, {"remove", "--ignore-scripts", "x"}} {
		if got := get(args...); got != "60 2 1 60" {
			t.Errorf("bun %s: %s", args[0], got)
		}
	}
	if got := get("run", "host.js"); got != "- - - -" {
		t.Errorf("bun run: %s", got)
	}
	t.Setenv("BUN_CONFIG_HTTP_IDLE_TIMEOUT", "600")
	t.Setenv("GIT_HTTP_LOW_SPEED_TIME", "900")
	if got := get("add", "--ignore-scripts", "x"); got != "600 2 1 900" {
		t.Errorf("over the user's own: %s", got)
	}
}

// The package is fetched with the settings plugins/ has: a scope's own
// registry and its token, from the .npmrc there. The folder it is fetched in
// is the user's alone, and gone after; the token is in no log and no error.
func TestFetchUsesTheRegistryOfPlugins(t *testing.T) {
	const token = "npm_s3cretOfTheScope"
	pub, own := newStandNPM(t), newStandNPM(t)
	own.has(t, "@mine/plug", "1.0.0", nil)
	standSandbox(t, pub, "30")
	host := strings.TrimPrefix(own.URL, "http:")
	rc := "@mine:registry=" + own.URL + "/\n" + host + "/:_authToken=" + token + "\n"
	if err := os.WriteFile(filepath.Join(Dir(), ".npmrc"), []byte(rc), 0o600); err != nil {
		t.Fatal(err)
	}
	logged := logOf(t)
	ctx := ctxOf(t, 100*time.Second)
	own.silent()
	ictx, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- install(ictx, "@mine/plug") }()
	own.waitAsked(t, ctx, "@mine/plug")
	in := fetchFolders(t)
	if len(in) != 1 {
		t.Fatalf("fetched in %v", in)
	}
	if runtime.GOOS != "windows" {
		for p, want := range map[string]os.FileMode{in[0]: 0o700, filepath.Join(in[0], ".npmrc"): 0o600, filepath.Join(in[0], "package.json"): 0o600} {
			if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
				t.Errorf("%s: %v %v, want %v", filepath.Base(p), fi.Mode().Perm(), err, want)
			}
		}
	}
	stop()
	err := <-done
	if err == nil {
		t.Error("installed from a silent registry")
	}
	says := fmt.Sprint(err)

	// refused, then let in
	own.answers()
	if err := install(ctx, "@mine/none"); err == nil {
		t.Error("a package the registry hasn't is installed")
	} else {
		says += err.Error()
	}
	if err := install(ctx, "@mine/plug"); err != nil {
		t.Error(err)
	}
	if v := Installed("@mine/plug"); v != "1.0.0" {
		t.Errorf("at %q", v)
	}
	own.mu.Lock()
	for i, a := range own.auth {
		if a != "Bearer "+token {
			t.Errorf("%s asked as %q", own.asks[i], a)
		}
	}
	own.mu.Unlock()
	if len(pub.asks) != 0 {
		t.Errorf("the other registry was asked for %v", pub.asks)
	}
	if strings.Contains(says+logged(), token) {
		t.Errorf("the token is in what magpie says:\n%s\n%s", says, logged())
	}
	if left := fetchFolders(t); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// logOf gathers what is logged from here on.
func logOf(t *testing.T) func() string {
	t.Helper()
	var mu sync.Mutex
	var b bytes.Buffer
	log.SetOutput(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return b.Write(p)
	}))
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return b.String()
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// The folders a magpie that was killed left are taken out: they have the
// registry's token. One another magpie fetches in now stays. So for the
// clones git was at.
func TestSweepFetches(t *testing.T) {
	storeSandbox(t)
	root := appdir.Runtime("bun")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ran := exec.Command(self, "-test.run=^$")
	if err := ran.Run(); err != nil {
		t.Fatal(err)
	}
	mk := func(name string, old bool) string {
		d := filepath.Join(root, name)
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(d, ".npmrc"), []byte("x"), 0o600)
		if old {
			at := time.Now().Add(-2 * fetchLeft)
			if err := os.Chtimes(d, at, at); err != nil {
				t.Fatal(err)
			}
		}
		return d
	}
	me, parent := strconv.Itoa(os.Getpid()), strconv.Itoa(os.Getppid())
	inUse := mk(fetchPrefix+me+"-1", true)
	fetchDirsMu.Lock()
	fetchDirs[inUse] = true
	fetchDirsMu.Unlock()
	defer dropFetchDir(inUse)
	stay := []string{inUse, mk(fetchPrefix+parent+"-1", false), mk("1.5.0", true), mk("install-cache", true)}
	gone := []string{mk(fetchPrefix+me+"-2", false), mk(fetchPrefix+parent+"-2", true), mk(fetchPrefix+"what", true)}
	if runtime.GOOS != "windows" { // pidAlive takes any for running there
		gone = append(gone, mk(fetchPrefix+strconv.Itoa(ran.Process.Pid)+"-1", false))
	}
	sweepFetches()
	for _, d := range stay {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s was taken out", filepath.Base(d))
		}
	}
	for _, d := range gone {
		if _, err := os.Stat(d); err == nil {
			t.Errorf("%s is still there", filepath.Base(d))
		}
	}
}

// What a crash left of a clone goes: only what git made, under the name Bun
// has for it, in magpie's own install cache, and only once nobody can be
// using it.
func TestSweepClones(t *testing.T) {
	storeSandbox(t)
	root := installCacheDir()
	// mk makes a folder of an install that ended two days ago, with has in it
	mk := func(dir, name string, has ...string) string {
		t.Helper()
		d := filepath.Join(dir, name)
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, h := range has {
			p := filepath.Join(d, filepath.FromSlash(h))
			if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o700), os.WriteFile(p, []byte("x"), 0o600)); err != nil {
				t.Fatal(err)
			}
		}
		at := time.Now().Add(-2 * fetchLeft)
		if err := os.Chtimes(d, at, at); err != nil {
			t.Fatal(err)
		}
		return d
	}
	const pack = "objects/pack/tmp_pack_1"
	half := mk(root, ".f012b141aa163ab6-00000002.tmp", "README.md")
	lock := half + ".index.lock"
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	gone := []string{mk(root, ".f012b141aa163ab6-0000000A.tmp", pack), half, lock,
		mk(root, ".f012b141aa163ab6-00000003.tmp"), mk(root, ".f012b141aa163ab6-00000008.tmp", "package.json")}
	fresh := mk(root, ".f012b141aa163ab6-00000001.tmp", pack)
	if err := os.Chtimes(fresh, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	stay := map[string]string{
		"a new clone":                   fresh,
		"a whole clone":                 mk(root, "f012b141aa163ab6.git", pack),
		"a package":                     mk(root, "plug@1.0.0@@@1", "package.json"),
		"a clone's name and more":       mk(root, ".f012b141aa163ab6-00000004.tmp.kept", pack),
		"what git didn't make":          mk(root, ".f012b141aa163ab6-00000005.tmp", "notes.txt"),
		"a clone not in magpie's cache": mk(filepath.Dir(root), ".f012b141aa163ab6-00000006.tmp", pack),
	}
	is := func(p string) bool { _, err := os.Lstat(p); return err == nil }

	// a fetch of this magpie's is running
	running := mk(filepath.Dir(root), fetchPrefix+strconv.Itoa(os.Getpid())+"-1")
	fetchDirsMu.Lock()
	fetchDirs[running] = true
	fetchDirsMu.Unlock()
	sweepFetches()
	for _, d := range gone {
		if !is(d) {
			t.Errorf("%s was taken out while a fetch was running", filepath.Base(d))
		}
	}
	dropFetchDir(running)

	// a process names one: another magpie's git
	var used string
	end := func() {}
	if runtime.GOOS != "windows" {
		used = mk(root, ".f012b141aa163ab6-00000007.tmp", pack)
		git := exec.Command("sh", "-c", "read x", "git", "clone", "--", used)
		in, err := git.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := git.Start(); err != nil {
			t.Fatal(err)
		}
		end = sync.OnceFunc(func() { _ = in.Close(); _ = git.Wait() })
		defer end()
	}
	// a sweep that can't tell who runs takes nothing, and the next one does:
	// ps hung for a minute on a Mac at a load of 500
	sweep := func(gone ...string) {
		t.Helper()
		for end := time.Now().Add(3 * time.Minute); ; time.Sleep(100 * time.Millisecond) {
			sweepFetches()
			left := slices.DeleteFunc(slices.Clone(gone), func(d string) bool { return !is(d) })
			if len(left) == 0 {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("still there: %v", left)
			}
		}
	}
	sweep(gone...)
	for what, d := range stay {
		if !is(d) {
			t.Errorf("%s was taken out", what)
		}
	}
	if used != "" {
		if !is(used) {
			t.Error("a clone a running git writes was taken out")
		}
		end()
		sweep(used)
	}
}

// What an install saves and installs is what one bun add in plugins/ gives:
// the text in package.json, the lock, the versions. No script of a package
// is run at either step.
func TestFetchedInstallIsBunAdds(t *testing.T) {
	n := newStandNPM(t)
	n.has(t, "dep", "1.0.0", nil)
	n.has(t, "dep", "1.1.0", nil)
	n.has(t, "plug", "1.0.0", map[string]string{"dep": "^1.0.0"})
	n.has(t, "plug", "1.1.0", map[string]string{"dep": "^1.0.0"})
	n.has(t, "other", "1.0.0", map[string]string{"dep": "1.0.0"})
	for _, spec := range []string{"plug", "plug@latest", "plug@^1", "plug@1.0.0"} {
		t.Run(spec, func(t *testing.T) {
			bun, scriptRan := standSandbox(t, n, "30")
			ctx := ctxOf(t, 100*time.Second)
			plain := filepath.Join(t.TempDir(), "plain")
			if err := os.MkdirAll(plain, 0o755); err != nil {
				t.Fatal(err)
			}
			// a user who let these packages run their scripts
			pj := `{"name":"magpie-plugins","private":true,"trustedDependencies":["dep","other","plug"]}`
			for _, d := range []string{plain, Dir()} {
				if err := os.WriteFile(filepath.Join(d, "package.json"), []byte(pj), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for _, s := range []string{"other", spec} {
				if err := bunAddIn(ctx, bun, plain, s); err != nil {
					t.Fatal(err)
				}
				if err := install(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			for _, f := range []string{"package.json", "bun.lock", "node_modules/plug/package.json", "node_modules/dep/package.json"} {
				want, werr := os.ReadFile(filepath.Join(plain, f))
				got, err := os.ReadFile(filepath.Join(Dir(), f))
				if werr != nil || err != nil || !bytes.Equal(got, want) {
					t.Errorf("%s: %v %v\n%s\nwant bun add's\n%s", f, err, werr, got, want)
				}
			}
			if _, err := os.Stat(scriptRan); err == nil {
				t.Error("a package's script was run")
			}
		})
	}
}

// An install that works today works when plugins/ can't be done from the
// cache: another plugin's files are in neither, so Bun asks for them.
func TestInstallAskingForAnothersFiles(t *testing.T) {
	n := newStandNPM(t)
	n.has(t, "plug", "1.0.0", nil)
	n.has(t, "other", "1.0.0", nil)
	standSandbox(t, n, "30")
	ctx := ctxOf(t, 100*time.Second)
	if err := install(ctx, "other"); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{installCacheDir(), Target("other")} {
		if err := os.RemoveAll(d); err != nil {
			t.Fatal(err)
		}
	}
	if err := install(ctx, "plug"); err != nil {
		t.Error(err)
	}
	for _, name := range []string{"plug", "other"} {
		if v := Installed(name); v != "1.0.0" {
			t.Errorf("%s is at %q", name, v)
		}
	}
}

// A plugin on the list whose copy is gone comes back from Bun's cache while
// its registry says nothing, as it did.
func TestGoneCopyComesBackWhileTheRegistryIsSilent(t *testing.T) {
	for _, spec := range []string{"plug", "plug@^1", "plug@1.0.0"} {
		t.Run(spec, func(t *testing.T) {
			n := newStandNPM(t)
			n.has(t, "dep", "1.0.0", nil)
			n.has(t, "plug", "1.0.0", map[string]string{"dep": "^1.0.0"})
			standSandbox(t, n, "2")
			ctx := ctxOf(t, 100*time.Second)
			if err := install(ctx, spec); err != nil {
				t.Fatal(err)
			}
			want := depsOf(t)["plug"]
			if err := os.RemoveAll(Target("plug")); err != nil {
				t.Fatal(err)
			}
			// Bun takes a manifest under five minutes old without asking:
			// with dep's gone the fetch asks, and bun.lock knows dep
			// (its file is named by a hash, and names no plug)
			ms, _ := filepath.Glob(filepath.Join(installCacheDir(), "*.npm"))
			gone := 0
			for _, m := range ms {
				if b, err := os.ReadFile(m); err != nil || bytes.Contains(b, []byte("plug")) {
					continue
				}
				if err := os.Remove(m); err != nil {
					t.Fatal(err)
				}
				gone++
			}
			if gone != 1 || len(ms) != 2 {
				t.Fatalf("dep's manifest isn't told apart: %d of %v taken", gone, ms)
			}
			n.silent()
			asks := n.askedFor("dep")
			if err := install(ctx, spec); err != nil {
				t.Error(err)
			}
			if n.askedFor("dep") == asks {
				t.Error("the silent registry wasn't asked: nothing was tried")
			}
			if v := Installed("plug"); v != "1.0.0" {
				t.Errorf("at %q", v)
			}
			if d := depsOf(t)["plug"]; d != want {
				t.Errorf("saved as %q, was %q", d, want)
			}
		})
	}
}

// A git repository whose server says nothing holds up its own plugin too.
func TestSilentGitServerHoldsNoLock(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on PATH")
	}
	n := newStandNPM(t)
	n.silent()
	standSandbox(t, n, "50")
	ctx := ctxOf(t, 100*time.Second)
	ictx, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- install(ictx, "git+"+n.URL+"/o/r.git") }()
	n.waitAsked(t, ctx, "o/r.git/info/refs")
	if installMu.TryLock() {
		installMu.Unlock()
	} else {
		t.Error("installMu is held while the server is waited for")
	}
	stop()
	<-done
}

// An install stopped while git waits for a server ends git too, which takes
// the clone it began away: Bun's cache has none of the repository, and the
// next install clones it.
func TestStoppedInstallTakesItsGitWithIt(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git on PATH")
	}
	n := newStandNPM(t)
	n.silent()
	standSandbox(t, n, "50")
	ctx := ctxOf(t, 45*time.Second)
	ictx, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- install(ictx, "git+"+n.URL+"/o/r.git") }()
	n.waitAsked(t, ctx, "o/r.git/info/refs")
	if len(clones()) == 0 {
		t.Error("no clone was begun in Bun's cache")
	}
	stop()
	select {
	case <-n.left:
	case <-time.After(20 * time.Second):
		t.Error("git still waits for the server")
	}
	if err := <-done; err == nil {
		t.Error("the install stopped is done")
	}
	if left := clones(); len(left) > 0 {
		t.Errorf("left of the clone: %v", left)
	}
}

// clones are the repositories in Bun's cache, whole or not: Bun has git
// clone into a .tmp folder, and names it <id>.git once it is whole.
func clones() (names []string) {
	es, _ := os.ReadDir(installCacheDir())
	for _, e := range es {
		if x := filepath.Ext(e.Name()); x == ".git" || x == ".tmp" {
			names = append(names, e.Name())
		}
	}
	return names
}

// A git that ends with no time to take its clone away leaves none behind
// either. Linux's kernel kills git once Bun is dead, which on CI was before
// git had been asked to end (#11418), and Windows always kills it; here a
// stand-in ends as they do, on any Unix.
func TestStoppedInstallTakesAKilledGitsClone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in git is a shell script")
	}
	n := newStandNPM(t)
	standSandbox(t, n, "50")
	bin := t.TempDir()
	const git = `#!/bin/sh
case " $* " in *" clone "*) ;; *) exit 1 ;; esac
trap 'exit 1' TERM
for to; do :; done
mkdir -p "$to/objects/pack" && echo some > "$to/objects/pack/tmp_pack_1"
while :; do sleep 0.1; done
`
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(git), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx := ctxOf(t, 45*time.Second)
	ictx, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- install(ictx, "git+"+n.URL+"/o/r.git") }()
	for {
		if got, _ := filepath.Glob(filepath.Join(installCacheDir(), ".*.tmp", "objects", "pack", "tmp_pack_1")); len(got) == 1 {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("no clone was begun: %v", err)
		case <-ctx.Done():
			t.Fatal("no clone was begun")
		case <-time.After(20 * time.Millisecond):
		}
	}
	// another install's, still going
	const other = ".0123456789abcdef-00000001.tmp"
	if err := os.MkdirAll(filepath.Join(installCacheDir(), other, "objects"), 0o700); err != nil {
		t.Fatal(err)
	}
	stop()
	if err := <-done; err == nil {
		t.Error("the install stopped is done")
	}
	if left := clones(); !slices.Equal(left, []string{other}) {
		t.Errorf("left of the clone: %v, want another install's alone (%s)", left, other)
	}
}

// The runs of the fake bun that change plugins/, --offline and all.
func bunRuns(t *testing.T, dir string) []string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, "bun.log.all"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// The version installed is the one fetched. Bun 1.4.2 with its cache turned
// off installs the older one bun.lock has, offline, and says it is done: the
// add is made online then, as it is when Bun can't do it offline at all, and
// as it was before by a Bun without the flag.
func TestOfflineAddThatFallsShort(t *testing.T) {
	const spec, newest = "magpie-models-price", "1.2.0"
	fetch := "fetch: add --ignore-scripts " + spec
	online, offline := "add --ignore-scripts "+spec, "add --ignore-scripts --offline "+spec
	for _, c := range []struct {
		name, env, version string
		want               []string
	}{
		{"done", "", BunVersion, []string{fetch, offline}},
		{"older", "MAGPIE_FAKE_BUN_OFFLINE_OLD=1.1.0", BunVersion, []string{fetch, offline, online}},
		{"fails", "MAGPIE_FAKE_BUN_OFFLINE_FAILS=1", BunVersion, []string{fetch, offline, online}},
		{"no flag", "MAGPIE_FAKE_BUN_OFFLINE_OLD=1.1.0", "1.4.0", []string{fetch, online}},
		{"unknown bun", "MAGPIE_FAKE_BUN_OFFLINE_OLD=1.1.0", "", []string{fetch, online}},
		{"the flag's first", "", offlineSince, []string{fetch, offline}},
	} {
		t.Run(c.name, func(t *testing.T) {
			depsSandbox(t, nil, `{"plugins":[]}`)
			self := os.Getenv("MAGPIE_BUN")
			bunMu.Lock()
			envBunVersion[self] = c.version
			bunMu.Unlock()
			t.Cleanup(func() {
				bunMu.Lock()
				envBunVersion[self] = BunVersion
				bunMu.Unlock()
			})
			t.Setenv("MAGPIE_FAKE_BUN_LATEST", newest)
			if k, v, ok := strings.Cut(c.env, "="); ok {
				t.Setenv(k, v)
			}
			if err := install(ctxMinute(t), spec); err != nil {
				t.Fatal(err)
			}
			if v := Installed(spec); v != newest {
				t.Errorf("at %q, want the %s fetched", v, newest)
			}
			if got := bunRuns(t, os.Getenv("HOME")); !slices.Equal(got, c.want) {
				t.Errorf("bun ran\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
}

// What one install fetched stays in Bun's cache while it waits for its turn:
// an install that is done takes nothing out from under it.
func TestCacheIsNotPrunedUnderAFetch(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	fetched := filepath.Join(installCacheDir(), "@magpie-community", "opencode-kiro-auth@0.1.5@@registry.npmjs.org@@@1")
	if err := os.MkdirAll(fetched, 0o755); err != nil {
		t.Fatal(err)
	}
	cacheUse.RLock()
	err := install(ctxMinute(t), pkg+"@1.2.3")
	_, serr := os.Stat(fetched)
	cacheUse.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	if serr != nil {
		t.Error("another install's package was taken out of the cache")
	}
	if err := install(ctxMinute(t), pkg+"@1.2.4"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fetched); err == nil {
		t.Error("never taken out")
	}
}

// A community package npm doesn't have comes from the dist branch, which is
// waited for with installMu free too.
func TestDistInNPMsPlaceIsHadBeforeTheLock(t *testing.T) {
	depsSandbox(t, nil, `{"plugins":[]}`)
	t.Setenv("MAGPIE_FAKE_BUN_NPM404", distOnly)
	fakeDist(t, map[string][]string{distOnly: {"0.1.286"}}, false)
	inner := distBase
	asked, release := make(chan string, 8), make(chan struct{})
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.URL.Path
		<-release
		http.Redirect(w, r, inner+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(front.Close)
	distBase = front.URL // put back by fakeDist
	done := make(chan error, 1)
	ctx := ctxMinute(t)
	go func() { done <- install(ctx, distOnly+"@0.1.286") }()
	free := false
	select {
	case <-asked:
		if free = installMu.TryLock(); free {
			installMu.Unlock()
		}
	case <-ctx.Done():
		t.Error("the dist branch was never asked")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("install: %v", err)
	}
	if !free {
		t.Error("installMu is held while the dist branch is asked")
	}
	if !fromDist(distOnly) {
		t.Errorf("not the dist branch's: %v", depsOf(t))
	}
	for _, l := range bunRuns(t, os.Getenv("HOME")) {
		if strings.HasPrefix(l, "add ") && !strings.Contains(l, "./dist/") {
			t.Errorf("npm asked again with installMu held: %s", l)
		}
	}
}
