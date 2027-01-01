package gateway

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/sessions"
)

// codexRun is one start of the fake codex sendCodexTo sends a comment to.
type codexRun struct {
	dir, bin, tmp string
	args          []string
	opens         map[string]any // the profile's filesystem, nil without one
}

// codexOff is what Codex 0.180.0 prints of its features when started with
// codexNoCommands, the lines magpie reads and one on each side.
const codexOff = `shell_snapshot                           stable             true
shell_tool                               stable             false
unified_exec                             stable             true
view_image                               stable             false
workspace_dependencies                   stable             true
`

// codexOff138 is the same from 0.138.0, whose image viewer has no switch.
const codexOff138 = `shell_snapshot                           stable             true
shell_tool                               stable             false
unified_exec                             stable             false
workspace_dependencies                   stable             true
`

// featuresSay has the codex sendCodexTo starts print said of its features,
// and gives back what it was asked with.
func featuresSay(t *testing.T, said string) *[][]string {
	was := codexFeatures
	t.Cleanup(func() { codexFeatures = was })
	asked := new([][]string)
	codexFeatures = func(_ context.Context, dir, _ string, args ...string) string {
		*asked = append(*asked, append([]string{dir}, args...))
		return said
	}
	return asked
}

// sendCodexTo sends a comment to a codex of the version said, started in
// dir, whose starts answer as the answers say: "" for done, anything else
// an error on stderr.
func sendCodexTo(t *testing.T, bin, said, dir string, answers ...string) ([]codexRun, string, error) {
	t.Helper()
	look, ses, run, start, ver := sendLook, sendSessions, sendRun, SendStart, codexVersion
	defer func() { sendLook, sendSessions, sendRun, SendStart, codexVersion = look, ses, run, start, ver }()
	SendStart = nil
	at := time.Now()
	sendLook = func(string) string { return bin }
	sendSessions = func() []sessions.Session { return stdinSessions(t, "codex", dir, at) }
	codexVersion = func(string) string { return said }
	var got []codexRun
	sendRun = func(_ context.Context, cwd, _ string, env []string, name string, args ...string) ([]byte, []byte, error) {
		r := codexRun{dir: cwd, bin: name, args: args}
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, "TMPDIR="); ok {
				r.tmp = v
				if st, err := os.Stat(v); err != nil || !st.IsDir() {
					t.Errorf("the run's temp folder isn't there: %v", err)
				}
			}
		}
		for i, a := range args {
			if v, ok := strings.CutPrefix(a, "permissions."+codexProfile+".filesystem="); ok && args[i-1] == "-c" {
				var conf struct{ F map[string]any }
				if err := toml.Unmarshal([]byte("F="+v), &conf); err != nil {
					t.Fatalf("the profile isn't TOML: %v\n%s", err, v)
				}
				r.opens = conf.F
			}
		}
		got = append(got, r)
		if a := answers[min(len(got), len(answers))-1]; a != "" {
			return nil, []byte(a), errors.New("exit status 1")
		}
		last := args[slices.Index(args, "-o")+1]
		if err := os.WriteFile(last, []byte("Done.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return nil, nil, nil
	}
	out, err := sendAgent(context.Background(), stdinArtifact("codex_cli_rs/0.180.0", dir, at), stdinThread, "codex")
	return got, out, err
}

// fakeCodex is a file codex is found as.
func fakeCodex(t *testing.T, path ...string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(append([]string{dir}, path...)...)
	putFile(t, bin, "")
	return bin
}

// Codex's workspace-write sandbox keeps its commands from writing outside
// the folder and lets them read the whole disk, so a page's own words
// could have a comment's run put ~/.ssh in the page, whose scripts send it
// anywhere (#12171). Its commands open the folder, the run's own temp
// folder and what programs need of the system.
func TestSentCodexOpensItsFolderAlone(t *testing.T) {
	dir, bin := t.TempDir(), fakeCodex(t, "bin", "codex")
	got, said, err := sendCodexTo(t, bin, "codex-cli 0.180.0", dir, "")
	if err != nil || said != "Done." || len(got) != 1 {
		t.Fatalf("%d runs, %q, %v", len(got), said, err)
	}
	r := got[0]
	if !slices.Contains(r.args, `default_permissions="`+codexProfile+`"`) || !slices.Contains(r.args, `sandbox_mode="workspace-write"`) {
		t.Errorf("started with %q", r.args)
	}
	want := map[string]any{":minimal": "read", ":tmpdir": "write", "/tmp": "deny", "/var/tmp": "deny", bin: "read"}
	if runtime.GOOS == "darwin" {
		want["/private/tmp"], want["/private/var/tmp"], want["/System/Library/OpenSSL"] = "deny", "deny", "read"
	}
	inside, _ := r.opens[":workspace_roots"].(map[string]any)
	delete(r.opens, ":workspace_roots")
	if a, b := jsonOf(r.opens), jsonOf(want); a != b {
		t.Errorf("opens %s\nwant %s", a, b)
	}
	// what runs later as the user, or tells a later agent what to do
	if inside["."] != "write" || inside[".git"] != "read" || inside[".codex"] != "read" || inside[".vscode"] != "read" {
		t.Errorf("in its folder: %v", inside)
	}
	// the temp folder every program shares is not the run's
	if r.tmp == "" || r.tmp == os.TempDir() {
		t.Errorf("its temp folder is %q", r.tmp)
	}
	if _, err := os.Stat(r.tmp); !os.IsNotExist(err) {
		t.Errorf("its temp folder is left behind: %v", err)
	}
}

// In the user's home, where there's no project to keep to, it reads what
// isn't hidden or an app's own, and writes nothing.
func TestSentCodexInTheHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, n := range []string{".ssh/id", ".zshrc", "plan.md", `a "b".md`, appHomes()[0] + "/x"} {
		if runtime.GOOS == "windows" && strings.Contains(n, `"`) {
			continue
		}
		putFile(t, filepath.Join(home, filepath.FromSlash(n)), "x")
	}
	got, _, err := sendCodexTo(t, fakeCodex(t, "codex"), "codex-cli 0.180.0", home, "")
	if err != nil || len(got) != 1 {
		t.Fatalf("%d runs, %v", len(got), err)
	}
	want := map[string]any{"plan.md": "read", `a "b".md`: "read"}
	if runtime.GOOS == "windows" {
		delete(want, `a "b".md`)
	}
	if a, b := jsonOf(got[0].opens[":workspace_roots"]), jsonOf(want); a != b {
		t.Errorf("opens %s of the home, want %s", a, b)
	}
}

// The program is given as it is on the disk, with the package it is in: on
// Linux the sandbox starts it again from inside.
func TestSentCodexReachesItself(t *testing.T) {
	bin := fakeCodex(t, "lib", "node_modules", "@openai", "codex", "bin", "codex.js")
	link := filepath.Join(t.TempDir(), "codex")
	if err := os.Symlink(bin, link); err != nil {
		t.Skip("no links here:", err)
	}
	got, _, err := sendCodexTo(t, link, "0.180.0", t.TempDir(), "")
	if err != nil || len(got) != 1 {
		t.Fatalf("%d runs, %v", len(got), err)
	}
	if pkg := filepath.Dir(filepath.Dir(filepath.Dir(bin))); got[0].bin != bin || got[0].opens[pkg] != "read" {
		t.Errorf("started %s, which opens %v", got[0].bin, got[0].opens)
	}
}

// A Codex that can't be kept to the folder runs no command at all: an old
// one passes over the profile without a word, and Windows' sandbox
// without an administrator's setup refuses to start under it.
func TestSentCodexWithoutAProfileHasNoCommands(t *testing.T) {
	asked := featuresSay(t, codexOff)
	const refused = "Error: thread/start failed: sandbox cannot enforce split filesystem read restrictions directly; refusing to run unsandboxed"
	bare := func(r codexRun) bool {
		return r.opens == nil && !strings.Contains(strings.Join(r.args, " "), "default_permissions") && slices.Contains(r.args, "features.shell_tool=false") && slices.Contains(r.args, "features.view_image=false")
	}
	for _, said := range []string{"codex-cli 0.137.9", "", "codex-cli dev"} {
		got, out, err := sendCodexTo(t, fakeCodex(t, "codex"), said, t.TempDir(), "")
		if err != nil || out != "Done." || len(got) != 1 || !bare(got[0]) {
			t.Errorf("%q: %d runs %+v, %v", said, len(got), got, err)
		}
	}
	got, out, err := sendCodexTo(t, fakeCodex(t, "codex"), "codex-cli 0.161.0", t.TempDir(), refused, "")
	if err != nil || out != "Done." || len(got) != 2 || got[0].opens == nil || !bare(got[1]) {
		t.Errorf("refused the profile: %d runs %+v, %v", len(got), got, err)
	}
	// Codex was asked about the very settings it is run with
	for _, a := range *asked {
		if !slices.Equal(a[1:], codexNoCommands) {
			t.Errorf("asked with %q", a)
		}
	}
	if len(*asked) != 4 {
		t.Errorf("asked %d times", len(*asked))
	}
	// any other failure is the answer, not a reason to try again
	got, _, err = sendCodexTo(t, fakeCodex(t, "codex"), "codex-cli 0.180.0", t.TempDir(), "Error: usage limit reached")
	if err == nil || !strings.Contains(err.Error(), "usage limit") || len(got) != 1 {
		t.Errorf("a failed run: %d runs, %v", len(got), err)
	}
}

// A Codex that doesn't say its commands and its image viewer are off isn't
// started without the profile: it would open any picture on the disk, and
// what it sees goes into the page (#12174).
func TestSentCodexThatStillOpensImagesIsNotRun(t *testing.T) {
	const refused = "Error: thread/start failed: refusing to run unsandboxed"
	for name, said := range map[string]string{
		"0.138, no switch for the viewer": codexOff138,
		"the viewer stays on":             strings.Replace(codexOff, "view_image                               stable             false", "view_image                               stable             true", 1),
		"the commands stay on":            strings.Replace(codexOff, "shell_tool                               stable             false", "shell_tool                               stable             true", 1),
		"nothing printed":                 "",
		"an error":                        "error: unrecognized subcommand 'features'\n",
	} {
		featuresSay(t, said)
		got, _, err := sendCodexTo(t, fakeCodex(t, "codex"), "codex-cli 0.137.9", t.TempDir(), "")
		if err == nil || !strings.Contains(err.Error(), "Update Codex") || len(got) != 0 {
			t.Errorf("%s: %d runs, %v", name, len(got), err)
		}
		got, _, err = sendCodexTo(t, fakeCodex(t, "codex"), "codex-cli 0.161.0", t.TempDir(), refused, "")
		if err == nil || !strings.Contains(err.Error(), "Update Codex") || len(got) != 1 || got[0].opens == nil {
			t.Errorf("%s, refused the profile: %d runs, %v", name, len(got), err)
		}
	}
	// under the profile the viewer is held with the commands: no question
	asked := featuresSay(t, "")
	if got, out, err := sendCodexTo(t, fakeCodex(t, "codex"), "codex-cli 0.180.0", t.TempDir(), ""); err != nil || out != "Done." || len(got) != 1 || len(*asked) != 0 {
		t.Errorf("under the profile: %d runs, asked %d times, %v", len(got), len(*asked), err)
	}
}

// saidHere is what path answers to body sent by a Claude Code of this
// computer, to the address ip of its own.
func saidHere(h http.Handler, ip, path, body string, hdr ...string) string {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(&net.TCPAddr{IP: net.ParseIP(ip), Port: 3425})))
	r.RemoteAddr, r.Host = ip+":50000", ip+":3425"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("User-Agent", "claude-cli/2.1.0 (external, cli)")
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Body.String()
}

// What a comment's run reads goes into a page, whose scripts may send it
// anywhere, so of magpie's own MCP servers it is given the artifact tools
// and web search: not the user's memory, past sessions, settings, mail or
// signed-in browser, nor what opens files anywhere for it (#12171).
func TestHeldRunGetsTheArtifactToolsAndSearch(t *testing.T) {
	h := artifacts(t)
	body := toolsCall("nope", `{}`)
	closed := func(path string) bool {
		t.Helper()
		b := saidHere(h, "127.0.0.1", path, body)
		if strings.TrimSpace(b) == "" {
			t.Fatalf("%s said nothing", path)
		}
		return strings.Contains(b, SentClosed)
	}
	paths := map[string]bool{MemoryMCPPath: true, SessionsMCPPath: true, SettingsMCPPath: true, MailboxMCPPath: true, BrowserMCPPath: true,
		ImageMCPPath: true, VisionMCPPath: true, ToolsMCPPath: true, SearchMCPPath: false, ArtifactsMCPPath: false}
	for p := range paths {
		if closed(p) {
			t.Errorf("%s: closed to the user's own agent", p)
		}
	}
	_, end := startSentRun("claude", &artifact.Artifact{ID: "a", Versions: []artifact.Version{{N: 1}}})
	for p, want := range paths {
		if got := closed(p); got != want {
			t.Errorf("%s: closed to a comment's run %v, want %v", p, got, want)
		}
	}
	end()
	if closed(MemoryMCPPath) {
		t.Error("still closed once the run is over")
	}
}

// Nor through the router, which runs them at their own routes for a caller
// with a gateway key at another of this computer's addresses. Those run by
// a command are the Library's to close (internal/library's tests).
func TestHeldRunGetsNoMoreThroughTheRouter(t *testing.T) {
	s, e := easeled(t)
	t.Cleanup(s.imageStore.running.Wait)
	servers := []HubServer{{Name: "image", Program: true, Own: ImageMCPPath}, {Name: "vision", Program: true, Own: VisionMCPPath}, {Name: "search", Program: true, Own: SearchMCPPath}}
	withHub(t, &fakeHub{on: true, tools: map[string][]HubTool{"claude": nil}, servers: map[string][]HubServer{"claude": servers}})
	h := lanGuard(s.Handler())
	_, secrets := newCaller(t, "Full")
	closed := func(tool, args string) bool {
		t.Helper()
		b := saidHere(h, "192.0.2.7", HubMCPPath+"claude", toolsCall(tool, args), "Authorization", "Bearer "+secrets[0])
		if !strings.Contains(b, `"result"`) || strings.Contains(b, "nknown tool") {
			t.Fatalf("%s: %.300s", tool, b)
		}
		return strings.Contains(b, SentClosed)
	}
	const draw = "image__" + GenerateImageTool
	if closed(draw, `{"prompt":"a magpie"}`) || len(e.got("/v1/images/generations")) != 1 {
		t.Error("nothing is drawn for the user's own agent")
	}
	_, end := startSentRun("claude", &artifact.Artifact{ID: "a", Versions: []artifact.Version{{N: 1}}})
	defer end()
	if !closed(draw, `{"prompt":"a magpie"}`) || len(e.got("/v1/images/generations")) != 1 {
		t.Error("image generation is open to a comment's run")
	}
	if !closed("vision__"+visionMCPTool, `{"image":"/etc/hosts"}`) {
		t.Error("image recognition, which opens files, is open to a comment's run")
	}
	if closed("search__"+searchMCPTool, `{}`) {
		t.Error("web search is closed to a comment's run")
	}
}
