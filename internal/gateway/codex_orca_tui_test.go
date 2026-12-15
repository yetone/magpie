package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// The User-Agents are the ones codex-cli 0.172.0's `codex app-server` sent
// to a capturing server when initialized with Orca's clientInfo
// {"orca_desktop", "Orca", "0.0.0"} (codex_orca_agent_test.go), and the
// one the TUI's own app-server sends as codex-rs builds it (client_name
// "codex-tui", client_version its build's).
const (
	orcaCodexUA = "orca_desktop/0.172.0 (Mac OS 26.2.0; arm64) ghostty (orca_desktop; 0.0.0)"
	tuiCodexUA  = "codex-tui/0.172.0 (Mac OS 26.2.0; arm64) ghostty (codex-tui; 0.172.0)"
)

// ALL on Discord: Orca's Codex names itself orca_desktop to OpenAI, where
// Codex's own TUI says codex-tui. With "Send Codex requests as Codex TUI"
// on in Orca's row, a turn Orca's Codex relays to its own ChatGPT sign-in
// goes with the TUI's originator and User-Agent, and nothing else of it
// changes; off (the default), it goes as Orca's Codex sent it. Codex's
// own clients and another app that runs Codex go as they came either way.
func TestOrcaCodexGoesAsTUIWhenAsked(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	restingUntil.Lock()
	restingUntil.m = map[string]time.Time{}
	restingUntil.Unlock()
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "auth.json"), mustJSON(map[string]any{
		"auth_mode": "chatgpt", "tokens": map[string]any{
			"id_token": "h.e30.s", "access_token": "h.e30.s", "refresh_token": "r", "account_id": "acct-a"}}), 0o600)

	var mu sync.Mutex
	var got []http.Header
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		mu.Lock()
		got = append(got, r.Header.Clone())
		mu.Unlock()
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"gpt-6.2-sol"}}`,
			`data: {"type":"response.output_text.delta","delta":"pong"}`,
			`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
	}))
	t.Cleanup(up.Close)
	old := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = old })
	s := New()

	turn := func(originator, ua string) http.Header {
		t.Helper()
		mu.Lock()
		got = nil
		mu.Unlock()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-6.2-sol","stream":true,"input":"ping"}`))
		req.Header.Set("Authorization", "Bearer h.e30.s")
		req.Header.Set("chatgpt-account-id", "acct-a")
		req.Header.Set("originator", originator)
		req.Header.Set("User-Agent", ua)
		req.Header.Set("version", "0.172.0")
		req.Header.Set("session_id", "01a23b57-1bc6-7802-9bc0-bdb6123427f8")
		req.Header.Set("X-Codex-Window-Id", "01a23b57-1bc6-7802-9bc0-bdb6123427f8:0")
		s.Handler().ServeHTTP(rec, req)
		if !strings.Contains(rec.Body.String(), "pong") {
			t.Fatalf("%s's turn: %d %s", originator, rec.Code, rec.Body)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(got) != 1 {
			t.Fatalf("%s's turn reached the backend %d times", originator, len(got))
		}
		return got[0]
	}
	// what of a turn upstream sees besides the client's name
	rest := func(h http.Header) string {
		return h.Get("Authorization") + "|" + h.Get("chatgpt-account-id") + "|" + h.Get("version") + "|" +
			h.Get("session_id") + "|" + h.Get("X-Codex-Window-Id")
	}
	const wantRest = "Bearer h.e30.s|acct-a|0.172.0|01a23b57-1bc6-7802-9bc0-bdb6123427f8|01a23b57-1bc6-7802-9bc0-bdb6123427f8:0"
	others := []struct{ originator, ua string }{
		{"codex-tui", tuiCodexUA},
		{"codex_cli_rs", "codex_cli_rs/0.172.0 (Mac OS 26.2.0; arm64) ghostty"},
		{"lobehub-desktop", "lobehub-desktop/0.172.0 (Mac OS 26.2.0; arm64) ghostty (lobehub-desktop; 2.1.40)"},
		{"Kettu", "Kettu/0.172.0 (Mac OS 26.2.0; arm64) ghostty (Kettu; 0.1.10)"},
	}

	// off, the default: Orca's own name
	if provider.OrcaCodexAsTUI() {
		t.Fatal("on before anyone turned it on")
	}
	h := turn("orca_desktop", orcaCodexUA)
	if o, ua := h.Get("originator"), h.Get("User-Agent"); o != "orca_desktop" || ua != orcaCodexUA {
		t.Fatalf("off, Orca's Codex went as %q, %q", o, ua)
	}
	if r := rest(h); r != wantRest {
		t.Fatalf("off, the rest went as %q", r)
	}

	if err := provider.SetOrcaCodexAsTUI(true); err != nil {
		t.Fatal(err)
	}
	h = turn("orca_desktop", orcaCodexUA)
	if o, ua := h.Get("originator"), h.Get("User-Agent"); o != "codex-tui" || ua != tuiCodexUA {
		t.Fatalf("on, Orca's Codex went as %q, %q; want codex-tui, %q", o, ua, tuiCodexUA)
	}
	if r := rest(h); r != wantRest {
		t.Fatalf("on, the rest went as %q", r)
	}
	for _, c := range others {
		h := turn(c.originator, c.ua)
		if o, ua := h.Get("originator"), h.Get("User-Agent"); o != c.originator || ua != c.ua {
			t.Errorf("on, %s went as %q, %q", c.originator, o, ua)
		}
	}

	if err := provider.SetOrcaCodexAsTUI(false); err != nil {
		t.Fatal(err)
	}
	h = turn("orca_desktop", orcaCodexUA)
	if o, ua := h.Get("originator"), h.Get("User-Agent"); o != "orca_desktop" || ua != orcaCodexUA {
		t.Fatalf("turned off again, Orca's Codex went as %q, %q", o, ua)
	}
}

// A turn of Orca's Codex that magpie's other ChatGPT accounts take (its
// own answers 529) is signed by magpie: off, as Codex CLI, as before; on,
// as the Codex TUI on every try, the name kept the way a real TUI turn's
// is (provider.keepCodexClient).
func TestOrcaCodexAsTUIOnPooledAccounts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	restingUntil.Lock()
	restingUntil.m = map[string]time.Time{}
	restingUntil.Unlock()
	t.Cleanup(func() {
		restingUntil.Lock()
		restingUntil.m = map[string]time.Time{}
		restingUntil.Unlock()
	})
	claims := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	auth := func(email, acct string) map[string]any {
		return map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
			"id_token": claims(map[string]any{"email": email,
				"https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "pro"}}),
			"access_token":  claims(map[string]any{"exp": time.Now().Add(time.Hour).Unix(), "who": acct}),
			"refresh_token": "r-" + acct, "account_id": acct}}
	}
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "auth.json"), mustJSON(auth("a@example.com", "acct-a")), 0o600)
	os.MkdirAll(filepath.Dir(provider.Path()), 0o755)
	os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "logins.json"), mustJSON([]map[string]any{
		{"agent": "codex", "user": "b@example.com", "plan": "pro", "on": true, "seen": time.Now(), "auth": auth("b@example.com", "acct-b")},
	}), 0o600)

	var mu sync.Mutex
	var tries []string // account | originator | User-Agent
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if strings.HasSuffix(r.URL.Path, "/models") {
			io.WriteString(w, `{"models":[{"slug":"gpt-6.2-sol","visibility":"list"}]}`)
			return
		}
		acct := r.Header.Get("chatgpt-account-id")
		mu.Lock()
		tries = append(tries, acct+" | "+r.Header.Get("originator")+" | "+r.Header.Get("User-Agent"))
		mu.Unlock()
		if acct == "acct-a" {
			w.Header().Set("Retry-After", "322")
			w.WriteHeader(529)
			io.WriteString(w, `{"error":{"type":"service_unavailable_error","code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later."}}`)
			return
		}
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"gpt-6.2-sol"}}`,
			`data: {"type":"response.output_text.delta","delta":"pong"}`,
			`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
	}))
	t.Cleanup(up.Close)
	old := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = old })
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := New()
	turn := func() []string {
		t.Helper()
		restingUntil.Lock()
		restingUntil.m = map[string]time.Time{}
		restingUntil.Unlock()
		mu.Lock()
		tries = nil
		mu.Unlock()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-6.2-sol","stream":true,"input":"ping","prompt_cache_key":"thread-1"}`))
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		req.Header.Set("chatgpt-account-id", "acct-a")
		req.Header.Set("originator", "orca_desktop")
		req.Header.Set("User-Agent", orcaCodexUA)
		req.Header.Set("version", "0.172.0")
		s.Handler().ServeHTTP(rec, req)
		if !strings.Contains(rec.Body.String(), "pong") {
			t.Fatalf("Orca's turn: %d %s", rec.Code, rec.Body)
		}
		mu.Lock()
		defer mu.Unlock()
		return tries
	}
	pooled := func(got []string) []string {
		var out []string
		for _, g := range got {
			if strings.HasPrefix(g, "acct-b | ") {
				out = append(out, g)
			}
		}
		if len(out) == 0 {
			t.Fatalf("no try went to the pooled account: %q", got)
		}
		return out
	}

	for _, g := range pooled(turn()) {
		if f := strings.Split(g, " | "); f[1] != "codex_cli_rs" || !strings.HasPrefix(f[2], "codex_cli_rs/") {
			t.Errorf("off, a pooled try went as %q", g)
		}
	}
	if err := provider.SetOrcaCodexAsTUI(true); err != nil {
		t.Fatal(err)
	}
	for _, g := range turn() {
		if f := strings.Split(g, " | "); f[1] != "codex-tui" || !strings.HasPrefix(f[2], "codex-tui/") ||
			!strings.HasSuffix(f[2], " (Mac OS 26.2.0; arm64) ghostty (codex-tui; 0.172.0)") || strings.Contains(f[2], "orca") {
			t.Errorf("on, a try went as %q", g)
		}
	}
}

// A key+URL relay that is passed the agent's User-Agent is passed the
// TUI's for Orca's Codex when the switch is on, and every other agent's
// as it came.
func TestOrcaCodexAsTUIOnKeyRelay(t *testing.T) {
	setHome(t, t.TempDir())
	f := &fake{t: t, reply: sse(
		`data: {"type":"response.created","response":{"id":"r1","model":"m1"}}`,
		`data: {"type":"response.completed","response":{"id":"r1","output":[],"usage":{"input_tokens":5,"output_tokens":2}}}`)}
	setup(t, provider.Responses, f)
	ask := func(ua string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"fake/m1","stream":true,"input":"hi"}`))
		req.Header.Set("Authorization", "Bearer "+Token)
		req.Header.Set("User-Agent", ua)
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", ua, rec.Code, rec.Body)
		}
		return f.head.Get("User-Agent")
	}
	if got := ask(orcaCodexUA); got != orcaCodexUA {
		t.Fatalf("off, the relay was passed %q", got)
	}
	if err := provider.SetOrcaCodexAsTUI(true); err != nil {
		t.Fatal(err)
	}
	if got := ask(orcaCodexUA); got != tuiCodexUA {
		t.Fatalf("on, the relay was passed %q, want %q", got, tuiCodexUA)
	}
	for _, ua := range []string{tuiCodexUA, "claude-cli/2.1.300 (external, orca)", "opencode/1.0.0"} {
		if got := ask(ua); got != ua {
			t.Errorf("on, %q went to the relay as %q", ua, got)
		}
	}
}

func TestTUIUserAgent(t *testing.T) {
	for in, want := range map[string]string{
		orcaCodexUA: tuiCodexUA,
		"orca_desktop/0.174.0-alpha.2 (Windows 10.0.26100; x86_64) WindowsTerminal (orca_desktop; 1.4.304)": "codex-tui/0.174.0-alpha.2 (Windows 10.0.26100; x86_64) WindowsTerminal (codex-tui; 0.174.0-alpha.2)",
		// no suffix: only the product
		"orca_desktop/0.172.0 (Mac OS 26.2.0; arm64) ghostty": "codex-tui/0.172.0 (Mac OS 26.2.0; arm64) ghostty",
		// anyone else's, as it came
		tuiCodexUA:             tuiCodexUA,
		"Orca_Desktop/0.172.0": "Orca_Desktop/0.172.0",
		"lobehub-desktop/0.172.0 (orca_desktop; 1)": "lobehub-desktop/0.172.0 (orca_desktop; 1)",
		"": "",
	} {
		if got := tuiUserAgent(in); got != want {
			t.Errorf("tuiUserAgent(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"orca_desktop": "codex-tui", "codex_cli_rs": "codex_cli_rs", "Codex Desktop": "Codex Desktop", "": ""} {
		if got := tuiOriginator(in); got != want {
			t.Errorf("tuiOriginator(%q) = %q, want %q", in, got, want)
		}
	}
}
