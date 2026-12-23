//go:build !windows

package agent

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// TestCodexPickerRealCodex looks at a real Codex CLI's /model, in a tmux of
// the test's own, for a model typed in magpie's ChatGPT subscription that
// ChatGPT's list has hidden, and takes a turn on it (sleepy_bin_cat on X:
// the list magpie built was tested, and Codex's picker lacked it). Each way
// magpie wires Codex: beside its ChatGPT sign-in, the same with the Codex
// app installed (model_catalog_json), and as its model provider. It runs
// only when MAGPIE_REAL_CODEX names a codex binary and tmux is there, or
// MAGPIE_REAL_TMUX names one, in a sandbox HOME; ChatGPT is a fake on
// loopback, and the TUI and its tmux are the test's and end with it.
// MAGPIE_REAL_CODEX_LIST, a file with ChatGPT's own answer to /models,
// stands in for the fake's list, for the real entries' texts and tools.
func TestCodexPickerRealCodex(t *testing.T) {
	exe := os.Getenv("MAGPIE_REAL_CODEX")
	if exe == "" {
		t.Skip("MAGPIE_REAL_CODEX names a codex CLI to run against a fake ChatGPT")
	}
	for _, way := range []string{"beside the sign-in", "with the Codex app's list", "as its provider"} {
		t.Run(way, func(t *testing.T) { codexPickerReal(t, exe, way) })
	}
}

// realCodex is a sandbox HOME with a real Codex CLI wired to magpie's
// gateway, a listener of the test's own, which has a fake ChatGPT behind.
type realCodex struct {
	t             *testing.T
	exe, tmux, up string
	home, dir     string
	config        func() string
	runs          int
	mu            sync.Mutex
	turns         []codexPickerTurn
	refused       []string // what else Codex asked for, other hosts too
}

func newRealCodex(t *testing.T, exe, way string) *realCodex {
	t.Helper()
	tmux := os.Getenv("MAGPIE_REAL_TMUX")
	if tmux == "" {
		p, err := exec.LookPath("tmux")
		if err != nil {
			t.Skip("the Codex TUI runs in tmux")
		}
		tmux = p
	}

	// ChatGPT, with the list it had on 2026-12-23
	entry := func(slug, name, visibility string, at int) map[string]any {
		e := map[string]any{"slug": slug, "display_name": name, "description": name + ".", "visibility": visibility, "priority": at,
			"supported_in_api": true, "shell_type": "unified_exec", "default_reasoning_level": "low", "default_reasoning_summary": "none",
			"supported_reasoning_levels": []map[string]any{{"effort": "low", "description": "Fast"}, {"effort": "high", "description": "Deep"}},
			"base_instructions":          "You are Codex, an agent based on GPT-5.",
			"support_verbosity":          true, "default_verbosity": "low", "apply_patch_tool_type": "freeform", "web_search_tool_type": "text_and_image",
			"truncation_policy": map[string]any{"mode": "tokens", "limit": 10000}, "supports_parallel_tool_calls": true,
			"supports_reasoning_summaries": true, "context_window": 272000, "max_context_window": 872000, "effective_context_window_percent": 95,
			"experimental_supported_tools": []string{}, "input_modalities": []string{"text", "image"}, "supports_search_tool": true, "upgrade": nil}
		if visibility == "hide" && slug != "codex-auto-review" {
			e["upgrade"] = map[string]any{"model": "gpt-6.2-sol", "migration_markdown": name + " retires on December 23, 2026.", "retirement_at": "2026-12-23T20:00:00Z"}
		}
		return e
	}
	list, _ := json.Marshal(map[string]any{"models": []any{entry("gpt-6.2-sol", "GPT-6.2-Sol", "list", 1), entry("gpt-5.6-luna", "GPT-5.6-Luna", "list", 2),
		entry("gpt-5.6-sol", "GPT-5.6-Sol", "hide", 3), entry("gpt-5.6-terra", "GPT-5.6-Terra", "hide", 4), entry("codex-auto-review", "Codex Auto Review", "hide", 5)}})
	if f := os.Getenv("MAGPIE_REAL_CODEX_LIST"); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		list = b
	}
	dec, err := zstd.NewReader(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dec.Close)
	rc := &realCodex{t: t, exe: exe, tmux: tmux}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/codex/models"):
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("ETag", `"real-1"`)
			w.Write(list)
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/responses"):
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get("Content-Encoding") == "zstd" {
				if b, err := dec.DecodeAll(body, nil); err == nil {
					body = b
				}
			}
			var q codexPickerTurn
			json.Unmarshal(body, &q)
			q.body, q.header = body, r.Header.Clone()
			rc.mu.Lock()
			rc.turns = append(rc.turns, q)
			rc.mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("X-Models-Etag", `"real-1"`)
			for _, e := range []map[string]any{
				{"type": "response.created", "response": map[string]any{"id": "resp_1", "model": q.Model}},
				{"type": "response.output_item.done", "item": map[string]any{"type": "message", "role": "assistant", "id": "m1", "content": []any{map[string]any{"type": "output_text", "text": "answered by " + q.Model}}}},
				{"type": "response.completed", "response": map[string]any{"id": "resp_1", "model": q.Model, "usage": map[string]any{"input_tokens": 5, "output_tokens": 1, "total_tokens": 6}}},
			} {
				b, _ := json.Marshal(e)
				fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e["type"], b)
			}
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/accounts/check"):
			// asked before Codex opens. The workspace's own address must be
			// https, so it is one that leads nowhere; Codex goes to magpie's
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"accounts":[{"id":"acct-one","workspace_backend_origin":"https://chatgpt.invalid","account_routing_override":"NO_CONSTRAINT"}],"default_account_id":"acct-one"}`)
		default:
			// a WebSocket ask included: Codex falls back to HTTP
			rc.mu.Lock()
			rc.refused = append(rc.refused, r.Method+" "+r.Host+r.URL.Path)
			rc.mu.Unlock()
			http.Error(w, `{"detail":"not here"}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(up.Close)
	base := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = base })

	b64 := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	now := time.Now()
	tok := b64(map[string]any{"alg": "RS256", "typ": "JWT"}) + "." + b64(map[string]any{
		"email": "one@example.com", "exp": now.Add(30 * 24 * time.Hour).Unix(), "iat": now.Unix(),
		"https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "plus", "chatgpt_account_id": "acct-one", "chatgpt_user_id": "user-one"},
	}) + ".c2ln"
	auth, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "OPENAI_API_KEY": nil,
		"tokens":       map[string]any{"id_token": tok, "access_token": tok, "refresh_token": "rt-one", "account_id": "acct-one"},
		"last_refresh": now.UTC().Format(time.RFC3339)})

	// magpie's gateway, at a port of the test's own
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAGPIE_ADDR", ln.Addr().String())
	// a short folder: Codex's app-server listens on a Unix socket in its
	// home, whose path has room for about 100 bytes
	home, err := os.MkdirTemp(cmp.Or(os.Getenv("MAGPIE_REAL_HOMES"), "/tmp"), "cx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	}
	home, config := codexHomeAt(t, home, string(auth), "")
	rc.up, rc.home, rc.dir, rc.config = up.URL, home, filepath.Join(home, ".codex"), config
	os.MkdirAll(rc.work(), 0o755)
	srv := httptest.NewUnstartedServer(gateway.New().Handler())
	srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)

	app := way == "with the Codex app's list"
	readers, desk := codexReaders, CodexDesktopList
	t.Cleanup(func() { codexReaders, CodexDesktopList = readers, desk })
	CodexDesktopList = gateway.CodexDesktopCatalog
	codexReaders = func(place) []CodexReader {
		out := []CodexReader{{Kind: "cli", Version: "0.177.4"}}
		if app {
			out = append(out, CodexReader{Kind: "app", Version: "0.177.4"})
		}
		return out
	}
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	rc.typed()
	if way == "as its provider" {
		if err := codex(home).Apply("login", "api"); err != nil {
			t.Fatal(err)
		}
		if err := codex(home).Fields[0].Set("codex/gpt-6.2-sol"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(config(), "model_provider") {
			t.Fatalf("magpie isn't Codex's provider:\n%s", config())
		}
	} else if ok, err := codex(home).Join(); err != nil || !ok {
		t.Fatalf("not joined: %v", err)
	}
	if app {
		for end := time.Now().Add(20 * time.Second); !strings.Contains(config(), "model_catalog_json"); time.Sleep(200 * time.Millisecond) {
			SyncCatalog()
			if time.Now().After(end) {
				t.Fatalf("the Codex app's list isn't named:\n%s", config())
			}
		}
	}
	// what keeps this Codex off the network and its first-run questions
	// away; magpie's own lines stay as it wrote them
	own := fmt.Sprintf("chatgpt_base_url = %q\ncheck_for_update_on_startup = false\ncli_auth_credentials_store = \"file\"\nmcp_oauth_credentials_store = \"file\"\n", up.URL+"/backend-api/") + config() +
		fmt.Sprintf("\n[analytics]\nenabled = false\n[feedback]\nenabled = false\n[tui]\nscreen_reader_detection_done = true\n[projects.%q]\ntrust_level = \"trusted\"\n", rc.work())
	if err := os.WriteFile(filepath.Join(rc.dir, "config.toml"), []byte(own), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("Codex's config:\n%s", own)

	// the codex magpie finds is this one, and what it starts is kept to
	// the fake too
	bin := filepath.Join(home, "bin")
	os.MkdirAll(bin, 0o755)
	if err := os.Symlink(exe, filepath.Join(bin, "codex")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	for _, kv := range rc.outside() {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}

	t.Cleanup(func() {
		// what the TUI started (an app-server and its updater, which its
		// own stop leaves) runs from a copy in this test's CODEX_HOME, and
		// ends with it
		stop := exec.Command(exe, "app-server", "daemon", "stop")
		stop.Env = append(os.Environ(), "HOME="+home, "CODEX_HOME="+rc.dir)
		stop.Run()
		ps, _ := exec.Command("ps", "-axo", "pid=,command=").Output()
		for _, l := range strings.Split(string(ps), "\n") {
			pid, cmd, _ := strings.Cut(strings.TrimSpace(l), " ")
			if n, err := strconv.Atoi(pid); err == nil && strings.HasPrefix(strings.TrimSpace(cmd), home+"/") {
				if p, err := os.FindProcess(n); err == nil {
					p.Kill()
				}
			}
		}
		rc.mu.Lock()
		defer rc.mu.Unlock()
		t.Logf("the fake turned away: %s", strings.Join(rc.refused, ", "))
	})
	return rc
}

// outside is the environment that keeps Codex to the fake: any other host
// is asked of it, and turned away, and so is a refresh of the sign-in.
func (rc *realCodex) outside() []string {
	return []string{"NO_PROXY=127.0.0.1,localhost", "HTTP_PROXY=" + rc.up, "HTTPS_PROXY=" + rc.up, "ALL_PROXY=" + rc.up,
		"CODEX_REFRESH_TOKEN_URL_OVERRIDE=" + rc.up + "/oauth/token"}
}

// plainNames is a screen with GPT-5.6-Sol, as ChatGPT names it, and
// GPT-5.6 Sol, as magpie does, read alike.
func plainNames(s string) string { return strings.ReplaceAll(strings.ToLower(s), "-", " ") }

func (rc *realCodex) work() string { return filepath.Join(rc.home, "work") }

// typed saves ids as the editor does as they are typed in it, beside two
// picked from the list, and does what the app does after any change.
func (rc *realCodex) typed(ids ...string) {
	rc.t.Helper()
	p, err := provider.Find("codex")
	if err != nil {
		rc.t.Fatal(err)
	}
	p.Models, p.ByHand = append([]string{"gpt-6.2-sol", "gpt-5.6-luna"}, ids...), ids
	if err := provider.Save(*p); err != nil {
		rc.t.Fatal(err)
	}
	SyncCatalog()
}

// start opens Codex's TUI in a tmux server of its own.
func (rc *realCodex) start(args ...string) *codexPane {
	rc.t.Helper()
	rc.runs++
	sock := fmt.Sprintf("magpie-pick-%d-%d-%d", os.Getpid(), time.Now().UnixNano()%1e6, rc.runs)
	run := []string{"-L", sock, "-f", "/dev/null", "new-session", "-d", "-x", "150", "-y", "50", "-c", rc.work(), "env", "-i",
		"HOME=" + rc.home, "CODEX_HOME=" + rc.dir, "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "TERM=xterm-256color", "LANG=en_US.UTF-8",
		"TERMINFO_DIRS=/usr/share/terminfo"}
	run = append(run, rc.outside()...)
	// one that ends by itself leaves its last words on the screen
	run = append(run, "/bin/sh", "-c", `"$0" "$@"; echo "Codex ended: $?"; sleep 600`, rc.exe)
	cmd := exec.Command(rc.tmux, append(run, args...)...)
	cmd.Env = append(os.Environ(), "TERMINFO_DIRS=/usr/share/terminfo", "TERM=xterm-256color")
	if out, err := cmd.CombinedOutput(); err != nil {
		rc.t.Fatalf("tmux: %v %s", err, out)
	}
	c := &codexPane{t: rc.t, tmux: rc.tmux, sock: sock}
	rc.t.Cleanup(c.end)
	c.wait("its composer", 180*time.Second, func(s string) bool {
		// the model's name stands under it once Codex has its list
		return strings.Contains(s, "›") && strings.Contains(strings.ToLower(s), "gpt-")
	})
	return c
}

// asked is the last turn ChatGPT was sent for model with said in it.
func (rc *realCodex) asked(model, said string) *codexPickerTurn {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	for i := len(rc.turns) - 1; i >= 0; i-- {
		if rc.turns[i].Model == model && strings.Contains(string(rc.turns[i].body), said) {
			return &rc.turns[i]
		}
	}
	return nil
}

func codexPickerReal(t *testing.T, exe, way string) {
	rc := newRealCodex(t, exe, way)
	// before it is typed, Codex's picker hasn't it
	c := rc.start()
	if s := plainNames(c.picker()); strings.Contains(s, "gpt 5.6 sol") || strings.Contains(s, "review") {
		t.Fatalf("not typed, /model shows:\n%s", s)
	}
	c.key("Escape")

	// typed while this Codex is open: it asks for the list again after a
	// turn, whose reply says the list's tag, unless it reads a file
	rc.typed("gpt-5.6-sol")
	c.say("reply ok, first")
	c.wait("an answer", 60*time.Second, func(s string) bool { return strings.Contains(s, "answered by") })
	time.Sleep(3 * time.Second)
	open := c.picker()
	t.Logf("the open Codex's /model after a turn:\n%s", open)
	if has := strings.Contains(plainNames(open), "gpt 5.6 sol"); !has && way == "beside the sign-in" {
		t.Errorf("typed, the open Codex's /model lacks it after a turn")
	}
	c.end()

	// a Codex started after it was typed has it at once, on the app-server
	// the first one left running too: magpie restarts that one where it
	// read a file, once no Codex is on it (KeepCodexDaemonCurrent)
	for end := time.Now().Add(60 * time.Second); way != "beside the sign-in"; time.Sleep(time.Second) {
		if d := codexDaemonCheck(filepath.Join(rc.dir, "config.toml")); d.Restarted {
			break
		} else if time.Now().After(end) {
			t.Fatalf("Codex's app-server isn't restarted: %+v", d)
		}
	}
	c = rc.start()
	s := c.picker()
	t.Logf("a new Codex's /model:\n%s", s)
	if low := plainNames(s); !strings.Contains(low, "gpt 5.6 sol") || strings.Contains(low, "terra") || strings.Contains(low, "review") {
		t.Fatalf("typed, /model shows:\n%s", s)
	}
	// and it is picked, by its number in the list
	n := ""
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(plainNames(l), "gpt 5.6 sol") {
			n, _, _ = strings.Cut(strings.TrimLeft(l, " ›│"), ".")
		}
	}
	c.key(n)
	time.Sleep(time.Second)
	if strings.Contains(strings.ToLower(c.text()), "reasoning") {
		c.key("Enter")
		time.Sleep(time.Second)
	}
	t.Logf("picked:\n%s", c.text())
	c.say("reply ok, on it")
	c.wait("an answer by gpt-5.6-sol", 60*time.Second, func(s string) bool { return strings.Contains(s, "answered by gpt-5.6-sol") })
	mine, other := rc.asked("gpt-5.6-sol", "reply ok"), rc.asked("gpt-6.2-sol", "reply ok")
	if mine == nil || other == nil {
		t.Fatal("ChatGPT wasn't asked both")
	}
	// what a turn on it carries, beside a turn on a listed one
	a, b := mine.sizes(), other.sizes()
	t.Logf("gpt-5.6-sol's turn: %s\ngpt-6.2-sol's turn: %s", a, b)
	if out := os.Getenv("MAGPIE_REAL_CODEX_OUT"); out != "" {
		name := strings.ReplaceAll(way, " ", "-")
		os.WriteFile(filepath.Join(out, name+"-typed.json"), mine.body, 0o600)
		os.WriteFile(filepath.Join(out, name+"-listed.json"), other.body, 0o600)
	}
}

// codexPickerTurn is one Responses request ChatGPT was sent.
type codexPickerTurn struct {
	Model        string            `json:"model"`
	Instructions string            `json:"instructions"`
	Tools        []json.RawMessage `json:"tools"`
	Input        []json.RawMessage `json:"input"`
	body         []byte
	header       http.Header
}

func (q codexPickerTurn) sizes() string {
	tools, input := 0, 0
	for _, b := range q.Tools {
		tools += len(b)
	}
	for _, b := range q.Input {
		input += len(b)
	}
	return fmt.Sprintf("%d bytes: instructions %d, %d tools %d, input %d", len(q.body), len(q.Instructions), len(q.Tools), tools, input)
}

// codexPane is a Codex TUI in a tmux server of its own.
type codexPane struct {
	t          *testing.T
	tmux, sock string
	ended      bool
}

func (c *codexPane) text() string {
	b, _ := exec.Command(c.tmux, "-L", c.sock, "capture-pane", "-p").Output()
	return string(b)
}

func (c *codexPane) key(k string) {
	c.t.Helper()
	if out, err := exec.Command(c.tmux, "-L", c.sock, "send-keys", k).CombinedOutput(); err != nil {
		c.t.Fatalf("send %s: %v %s", k, err, out)
	}
}

// say types text and sends it, an Enter apart: one within the typing is a
// new line to Codex.
func (c *codexPane) say(text string) {
	c.t.Helper()
	if out, err := exec.Command(c.tmux, "-L", c.sock, "send-keys", "-l", text).CombinedOutput(); err != nil {
		c.t.Fatalf("type: %v %s", err, out)
	}
	c.wait("the text typed", 20*time.Second, func(s string) bool { return strings.Contains(s, text) })
	time.Sleep(time.Second)
	c.key("Enter")
}

func (c *codexPane) wait(what string, within time.Duration, ok func(string) bool) {
	c.t.Helper()
	for end := time.Now().Add(within); ; time.Sleep(300 * time.Millisecond) {
		s := c.text()
		if ok(s) {
			return
		}
		if time.Now().After(end) || strings.Contains(s, "Codex ended:") {
			c.t.Fatalf("no %s in %s:\n%s", what, within, s)
		}
	}
}

// picker opens /model and is what it shows.
func (c *codexPane) picker() string {
	c.t.Helper()
	c.say("/model")
	c.wait("/model's list", 30*time.Second, func(s string) bool { return strings.Contains(s, "Select Model") })
	time.Sleep(time.Second)
	return c.text()
}

func (c *codexPane) end() {
	if c.ended {
		return
	}
	c.ended = true
	exec.Command(c.tmux, "-L", c.sock, "kill-server").Run()
	os.Remove(filepath.Join("/tmp", "tmux-"+strconv.Itoa(os.Getuid()), c.sock)) // tmux keeps its socket there
}
