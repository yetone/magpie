package agent

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	syncatomic "sync/atomic"
	"testing"
)

// The disconnect preview's process (DryRun) asks no running Nowledge Mem.
// Mem listens at its own address, which the copy's home doesn't move, and
// each Details or Collapse on the Agents page took magpie out of the
// user's running Mem, which then read as switched off outside magpie
// (windy on Discord). A switch made in Mem itself is still told.
func TestPreviewLeavesARunningMem(t *testing.T) {
	home, dir := memTestHome(t)
	f := &fakeMem{dir: dir}
	f.add("openai_compatible", "openai_compatible", "qwen3", "https://example.com/v1", 0.2)
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	t.Setenv("NMEM_API_URL", srv.URL)
	was := memLive
	memLive = memConnect // the real client, over the network, as a user's
	t.Cleanup(func() {
		memLive = was
		dryProviders = nil
		disconnectDryRun.Store(false)
	})
	a := nowledgeMem(home)
	if err := a.Apply("model", "magpie/deepseek/pro"); err != nil { // as the Agents page picks it
		t.Fatal(err)
	}
	if d := f.read(); d.Active != "magpie" || d.Providers["magpie"] == nil {
		t.Fatalf("not connected: %+v", d)
	}
	f.mu.Lock()
	f.ops = nil
	f.mu.Unlock()

	err := DryRun("nowledge-mem")
	if err != nil && strings.Contains(err.Error(), "unknown agent") {
		t.Fatal(err) // the dry run has to have found Mem to mean anything
	}
	disconnectDryRun.Store(false)
	f.mu.Lock()
	ops := f.ops
	f.mu.Unlock()
	if len(ops) > 0 {
		t.Errorf("the preview reached the running Mem: %v", ops)
	}
	if d := f.read(); d.Active != "magpie" || d.Providers["magpie"] == nil || !d.Enabled {
		t.Fatalf("the preview took magpie out of Mem: %+v", d)
	}
	if got := a.Field("model").Get(); got != "magpie/deepseek/pro" || !a.Wired() || a.Drift() != nil {
		t.Fatalf("after the preview: %q wired %v drift %+v", got, a.Wired(), a.Drift())
	}

	// the user picks their own provider again in Mem's Settings > AI
	res, err := http.Post(srv.URL+"/remote-llm/activate", "application/json", strings.NewReader(`{"provider":"openai_compatible"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if d := a.Drift(); d == nil || d.Kind != "replaced" {
		t.Errorf("a switch in Mem itself not told: %+v", d)
	}
}

// liveTransport sends nothing from the preview's process, and everything
// from any other.
func TestLiveTransportInThePreview(t *testing.T) {
	var hits syncatomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { disconnectDryRun.Store(false) })
	c := &http.Client{Transport: liveTransport(nil)}
	for _, m := range []string{"GET", "POST", "PUT", "DELETE"} {
		disconnectDryRun.Store(true)
		req, _ := http.NewRequest(m, srv.URL, strings.NewReader("{}"))
		if _, err := c.Do(req); !errors.Is(err, errPreviewLive) {
			t.Errorf("%s in the preview: %v", m, err)
		}
		disconnectDryRun.Store(false)
		req, _ = http.NewRequest(m, srv.URL, strings.NewReader("{}"))
		res, err := c.Do(req)
		if err != nil {
			t.Fatalf("%s outside the preview: %v", m, err)
		}
		res.Body.Close()
	}
	if n := hits.Load(); n != 4 {
		t.Errorf("%d requests reached the server, want the 4 sent outside the preview", n)
	}
}

// What changes an app's settings outside the copy's files is refused or
// left alone in the preview's process: macOS's defaults writes the user's
// own domain whatever HOME says, launchctl the user's session.
func TestPreviewWritesNoSystemSettings(t *testing.T) {
	t.Cleanup(func() { disconnectDryRun.Store(false) })
	disconnectDryRun.Store(true)
	if err := tinycastWrite(tinycastPrefs{}, nil, true); !errors.Is(err, errPreviewLive) {
		t.Errorf("Tinycast's defaults: %v", err)
	}
	if err := popAgentWrite(popAgentPrefs{}, nil, true); !errors.Is(err, errPreviewLive) {
		t.Errorf("PopAgent's defaults: %v", err)
	}
	was := cursorLocalUserEnv
	t.Cleanup(func() { cursorLocalUserEnv = was })
	set := 0
	cursorLocalUserEnv = func(map[string]string) error { set++; return nil }
	if err := cursorLocalSetEnv(nil); err != nil || set != 0 {
		t.Errorf("the user's session set from the preview: %v, %d", err, set)
	}
	var asked syncatomic.Int32
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked.Add(1) }))
	t.Cleanup(daemon.Close)
	miniqDir := t.TempDir()
	port := daemon.Listener.Addr().(*net.TCPAddr).Port
	os.WriteFile(filepath.Join(miniqDir, "daemon.json"), []byte(`{"port":`+strconv.Itoa(port)+`,"token":"t"}`), 0o600)
	if _, ok, err := miniqRPC(miniqDir, "settings.update", nil); ok || err != nil || asked.Load() > 0 {
		t.Errorf("miniQ asked from the preview: %v %v, %d", ok, err, asked.Load())
	}
	if _, err := dimConnect(t.TempDir(), true); !errors.Is(err, errPreviewLive) {
		t.Errorf("Dim's daemon from the preview: %v", err)
	}
	if _, err := scienceHere().run("claude-science", "", "stop"); !errors.Is(err, errPreviewLive) {
		t.Errorf("claude-science from the preview: %v", err)
	}
}

// Every HTTP client magpie reaches a running agent with goes through
// liveTransport, and every other connection is one of those known to be
// kept from the preview: a new one is judged for it here.
func TestAgentConnectionsKnowThePreview(t *testing.T) {
	// magpie's own gateway, asked whether it answers, and the release
	// channels CLIs update from: no agent's
	gateway := map[string]bool{"reach.go": true, "codex_proxy.go": true, "cliupdate.go": true}
	// connections that aren't HTTP clients, each kept from the preview
	// where it is made (miniqRPC, dimConnect), or magpie's own gateway
	// (wsl.go's wslViaListening)
	dials := map[string]bool{"miniq.go": true, "dim_daemon_other.go": true, "dim_daemon_windows.go": true, "wsl.go": true, "avibe.go": true, "shelley.go": true}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var bad, dialed []string
	// a transport's own dial, held off the network in tests (netguard.Dial):
	// it connects for its client, which is judged as any other
	held := map[ast.Node]bool{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CompositeLit:
				if isSel(n.Type, "http", "Transport") {
					for _, e := range n.Elts {
						if kv, ok := e.(*ast.KeyValueExpr); ok && isIdent(kv.Key, "DialContext") {
							if call, ok := kv.Value.(*ast.CallExpr); ok && isSel(call.Fun, "netguard", "Dial") {
								held[call] = true
							}
						}
					}
				}
				if !isSel(n.Type, "http", "Client") || gateway[name] {
					return true
				}
				guarded := false
				for _, e := range n.Elts {
					if kv, ok := e.(*ast.KeyValueExpr); ok && isIdent(kv.Key, "Transport") {
						if call, ok := kv.Value.(*ast.CallExpr); ok && isIdent(call.Fun, "liveTransport") {
							guarded = true
						}
					}
				}
				if !guarded {
					bad = append(bad, fset.Position(n.Pos()).String())
				}
			case *ast.CallExpr:
				if s, ok := n.Fun.(*ast.SelectorExpr); ok && (strings.HasPrefix(s.Sel.Name, "Dial") || s.Sel.Name == "DialContext") && !dials[name] && !held[n] {
					dialed = append(dialed, fset.Position(n.Pos()).String())
				}
			}
			return true
		})
	}
	sort.Strings(bad)
	for _, p := range bad {
		t.Errorf("%s: an http.Client without Transport: liveTransport(…) reaches a running agent from the disconnect preview", p)
	}
	for _, p := range dialed {
		t.Errorf("%s: a connection made outside an HTTP client: keep it from the disconnect preview (disconnectDryRun) and list the file here", p)
	}
}

func isSel(e ast.Expr, pkg, name string) bool {
	s, ok := e.(*ast.SelectorExpr)
	return ok && s.Sel.Name == name && isIdent(s.X, pkg)
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}
