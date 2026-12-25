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

// AdamLin on Discord: the Codex app's turns on gpt-6.2-sol at max, through
// the four ChatGPT accounts magpie pools, ended on 529
// server_is_overloaded, and never with the app on ChatGPT itself. Through
// the accounts each went out as codex_cli_rs, magpie's default, where the
// app says "Codex Desktop". Now every try says the app, the account that
// answers 529 is passed for the next, and the app gets the reply; another
// agent's turn is still said as Codex CLI.
func TestCodexAppTurnSaysTheAppOnEveryAccount(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	restingUntil.Lock()
	restingUntil.m = map[string]time.Time{}
	restingUntil.Unlock()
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
	var tries []string // account, originator, User-Agent of each turn
	overloaded := ""   // the account that answers 529
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		acct := r.Header.Get("chatgpt-account-id")
		if strings.HasSuffix(r.URL.Path, "/models") {
			io.WriteString(w, `{"models":[{"slug":"gpt-6.2-sol","visibility":"list"}]}`)
			return
		}
		mu.Lock()
		tries = append(tries, acct+" | "+r.Header.Get("originator")+" | "+r.Header.Get("User-Agent")+" | "+r.Header.Get("version"))
		busy := acct == overloaded
		mu.Unlock()
		if busy {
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
	taken := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := tries
		tries = nil
		return out
	}

	const appUA = "Codex Desktop/0.172.0 (Mac OS 26.6.0; arm64) unknown (Codex Desktop; 26.1126.11402)"
	app := func() string {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-6.2-sol","stream":true,"input":"ping","reasoning":{"effort":"max"},"prompt_cache_key":"thread-1"}`))
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		req.Header.Set("chatgpt-account-id", "acct-a")
		req.Header.Set("originator", "Codex Desktop")
		req.Header.Set("User-Agent", appUA)
		req.Header.Set("version", "0.172.0")
		s.Handler().ServeHTTP(rec, req)
		return rec.Body.String()
	}
	sentAsApp := func(try string) bool {
		f := strings.Split(try, " | ")
		return len(f) == 4 && f[1] == "Codex Desktop" &&
			f[2] == "Codex Desktop/"+f[3]+" (Mac OS 26.6.0; arm64) unknown (Codex Desktop; 26.1126.11402)"
	}

	if out := app(); !strings.Contains(out, "pong") {
		t.Fatalf("the app's turn: %s", out)
	}
	got := taken()
	if len(got) != 1 || !sentAsApp(got[0]) {
		t.Fatalf("the app's turn went as %q", got)
	}

	// the account it went to answers 529: the other is asked, as the app too
	mu.Lock()
	overloaded = strings.SplitN(got[0], " | ", 2)[0]
	mu.Unlock()
	if out := app(); !strings.Contains(out, "pong") {
		t.Fatalf("the app's turn, one account overloaded: %s", out)
	}
	got = taken()
	if len(got) != 2 || !strings.HasPrefix(got[0], overloaded+" ") || strings.HasPrefix(got[1], overloaded+" ") {
		t.Fatalf("one account overloaded, tried %q", got)
	}
	for _, g := range got {
		if !sentAsApp(g) {
			t.Errorf("one account overloaded, a try went as %q", g)
		}
	}

	// another agent's turn on the same accounts: Codex CLI, magpie's own
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"codex/gpt-6.2-sol","stream":true,"input":"ping"}`))
	req.Header.Set("Authorization", "Bearer "+TokenFor("opencode"))
	req.Header.Set("User-Agent", "opencode/1.0.0")
	s.Handler().ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("another agent's turn: %d %s", rec.Code, rec.Body)
	}
	for _, g := range taken() {
		if f := strings.Split(g, " | "); f[1] != "codex_cli_rs" || !strings.HasPrefix(f[2], "codex_cli_rs/") {
			t.Errorf("another agent's turn went as %q", g)
		}
	}

	// the app chosen in Settings: its own turn still says its own version,
	// a pre-release's tag with it, and its own build (feng on Discord). The
	// version is ahead of any Codex this machine may have.
	if err := provider.SetCodexClient("desktop"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { provider.SetCodexClient(""); provider.ForgetCodexClientsForTest() })
	const ahead = "9.180.0-alpha.5.1"
	const aheadUA = "Codex Desktop/" + ahead + " (Windows 10.0.26300; x86_64) unknown (Codex Desktop; 26.1218.51550)"
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-6.2-sol","stream":true,"input":"ping","prompt_cache_key":"t3"}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "acct-a")
	req.Header.Set("originator", "Codex Desktop")
	req.Header.Set("User-Agent", aheadUA)
	req.Header.Set("version", ahead)
	s.Handler().ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("the app's turn, the app chosen: %d %s", rec.Code, rec.Body)
	}
	got = taken()
	for _, g := range got {
		if !strings.HasSuffix(g, " | Codex Desktop | "+aheadUA+" | "+ahead) {
			t.Errorf("the app's turn, the app chosen, went as %q", g)
		}
	}
	if len(got) == 0 {
		t.Error("the app's turn, the app chosen, went nowhere")
	}

	// and another agent's right after it says the same version and build
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"codex/gpt-6.2-sol","stream":true,"input":"ping"}`))
	req.Header.Set("Authorization", "Bearer "+TokenFor("opencode"))
	req.Header.Set("User-Agent", "opencode/1.0.0")
	s.Handler().ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("another agent's turn, the app chosen: %d %s", rec.Code, rec.Body)
	}
	got = taken()
	for _, g := range got {
		if f := strings.Split(g, " | "); f[1] != "Codex Desktop" || !strings.HasPrefix(f[2], "Codex Desktop/"+ahead+" (") ||
			!strings.HasSuffix(f[2], " unknown (Codex Desktop; 26.1218.51550)") || f[3] != ahead {
			t.Errorf("another agent's turn, the app chosen, went as %q", g)
		}
	}
	if len(got) == 0 {
		t.Error("another agent's turn, the app chosen, went nowhere")
	}
}
