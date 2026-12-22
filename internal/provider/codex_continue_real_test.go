//go:build !windows

package provider

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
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
	"github.com/yetone/magpie/internal/proc"
)

// TestCodexContinueRealCodex runs codexContinueStep against a real Codex
// CLI: its TUI in a tmux of the test's own, the managed app-server it
// starts, and a fake OpenAI on loopback that answers the first account's
// turn with Codex's usage_limit_reached 429 and the second's with a reply.
// It runs only when MAGPIE_REAL_CODEX names a codex binary (and tmux is
// there), in a sandbox HOME and CODEX_HOME; nothing reaches the network,
// and the TUI, its app-server and the tmux server are the test's and end
// with it.
func TestCodexContinueRealCodex(t *testing.T) {
	exe := os.Getenv("MAGPIE_REAL_CODEX")
	if exe == "" {
		t.Skip("MAGPIE_REAL_CODEX names a codex CLI to run against a fake OpenAI")
	}
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("the Codex TUI runs in tmux")
	}
	isolate(t)
	// magpie runs the daemon's restart as a process of its own (disclaimed),
	// so on macOS one that reaches a removable volume waits on a consent
	// prompt nobody sees; MAGPIE_REAL_CODEX_TMP puts the sandbox elsewhere
	// when the test's temp folder is on such a drive
	home := t.TempDir()
	if base := os.Getenv("MAGPIE_REAL_CODEX_TMP"); base != "" {
		d, err := os.MkdirTemp(base, "magpie-cc-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(d) })
		home = d
	}
	// ps shows the path with its links resolved
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	}
	codexHomeDir := filepath.Join(home, ".codex")
	work := filepath.Join(home, "work")
	for _, d := range []string{codexHomeDir, work} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}

	// the fake OpenAI
	var mu sync.Mutex
	type seen struct{ account, text string }
	var turns []seen
	spent := map[string]bool{"acct-a": true}
	dec, _ := zstd.NewReader(nil)
	defer dec.Close()
	accountOf := func(r *http.Request) string {
		if a := r.Header.Get("Chatgpt-Account-Id"); a != "" {
			return a
		}
		return "?"
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		acct := accountOf(r)
		switch {
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/backend-api/wham/accounts/check"):
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{
				"accounts":           []any{map[string]any{"id": acct, "workspace_backend_origin": "NO_CONSTRAINT", "account_routing_override": "NO_CONSTRAINT", "plan_type": "plus", "structure": "personal", "can_access_with_session": true}},
				"account_ordering":   []string{acct},
				"default_account_id": acct,
			})
		case r.Method == "POST" && strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "/responses"):
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get("Content-Encoding") == "zstd" {
				if b, err := dec.DecodeAll(body, nil); err == nil {
					body = b
				}
			}
			mu.Lock()
			turns = append(turns, seen{acct, lastUserText(body)})
			out := spent[acct]
			mu.Unlock()
			if out {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				io.WriteString(w, `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","plan_type":"plus","resets_at":2000000000}}`)
				return
			}
			var req struct{ Model string }
			json.Unmarshal(body, &req)
			w.Header().Set("Content-Type", "text/event-stream")
			for _, e := range []map[string]any{
				{"type": "response.created", "response": map[string]any{"id": "resp_1", "model": req.Model}},
				{"type": "response.output_item.done", "item": map[string]any{"type": "message", "role": "assistant", "id": "m1", "content": []any{map[string]any{"type": "output_text", "text": "continued fine"}}}},
				{"type": "response.completed", "response": map[string]any{"id": "resp_1", "model": req.Model, "usage": map[string]any{"input_tokens": 5, "output_tokens": 1, "total_tokens": 6}}},
			} {
				b, _ := json.Marshal(e)
				fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e["type"], b)
			}
		default:
			// a WebSocket ask included: Codex falls back to HTTP
			http.Error(w, `{"detail":"not here"}`, http.StatusNotFound)
		}
	}))
	// Codex's TLS (webpki) takes no CA certificate as a server's, which
	// httptest's own is: a CA of the test's own signs one for 127.0.0.1
	ca, leaf := testCA(t)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{leaf}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	cert := filepath.Join(home, "cert.pem")
	if err := os.WriteFile(cert, ca, 0o600); err != nil {
		t.Fatal(err)
	}

	env := map[string]string{
		"HOME": home, "CODEX_HOME": codexHomeDir,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"), "XDG_CACHE_HOME": filepath.Join(home, ".cache"),
		"SSL_CERT_FILE": cert, "CODEX_CA_CERTIFICATE": cert,
		// a refresh never goes to OpenAI
		"CODEX_REFRESH_TOKEN_URL_OVERRIDE": srv.URL + "/oauth/token",
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
	for _, k := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "https_proxy", "http_proxy", "all_proxy", "OPENAI_API_KEY"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	writeAuth := func(acct string) {
		t.Helper()
		b64 := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
		now := time.Now()
		tok := b64(map[string]any{"alg": "RS256", "typ": "JWT"}) + "." + b64(map[string]any{
			"email": acct + "@example.com", "exp": now.Add(30 * 24 * time.Hour).Unix(), "iat": now.Unix(),
			"https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "plus", "chatgpt_account_id": acct, "chatgpt_user_id": "user-" + acct},
		}) + ".c2ln"
		writeFile(t, filepath.Join(codexHomeDir, "auth.json"), map[string]any{
			"auth_mode": "chatgpt", "OPENAI_API_KEY": nil,
			"tokens":       map[string]any{"id_token": tok, "access_token": tok, "refresh_token": "rt-" + acct, "account_id": acct},
			"last_refresh": now.UTC().Format(time.RFC3339),
		})
	}
	writeAuth("acct-a")

	oldList, oldExe, oldEnv, oldPath := listProcesses, codexExecutable, daemonLoginEnv, daemonLoginPath
	oldLoaded, oldSettle := codexContinueLoaded, codexContinueSettle
	t.Cleanup(func() {
		listProcesses, codexExecutable, daemonLoginEnv, daemonLoginPath = oldList, oldExe, oldEnv, oldPath
		codexContinueLoaded, codexContinueSettle = oldLoaded, oldSettle
		DismissCodexDaemon()
		codexContinueDone(codexContinuePending())
		codexApp.Lock()
		codexApp.switched, codexApp.spent, codexApp.auto = false, false, false
		codexApp.Unlock()
	})
	codexExecutable = func() string { return exe }
	daemonLoginEnv = func(string) string { return "" }
	daemonLoginPath = func() string { return "" }
	codexContinueLoaded, codexContinueSettle = 90*time.Second, 3*time.Second
	if err := SetSwitchOnly("codex", true); err != nil {
		t.Fatal(err)
	}
	if err := SetCodexContinue("codex", CodexContinueWord); err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf("openai_base_url = %q\nchatgpt_base_url = %q\ncheck_for_update_on_startup = false\n[analytics]\nenabled = false\n[feedback]\nenabled = false\n[tui]\nscreen_reader_detection_done = true\n[projects.%q]\ntrust_level = \"trusted\"\n",
		srv.URL+"/backend-api/codex", srv.URL+"/backend-api/", work)
	if err := os.WriteFile(filepath.Join(codexHomeDir, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	// the TUI, in a tmux server of the test's own
	sock := "magpie-cc-" + strconv.Itoa(os.Getpid())
	var line []string
	for k, v := range env {
		line = append(line, k+"="+shellQuote(v))
	}
	cmd := "cd " + shellQuote(work) + " && exec env " + strings.Join(line, " ") + " " + shellQuote(exe) + " 'say hi'"
	if out, err := exec.Command(tmux, "-L", sock, "-f", "/dev/null", "new-session", "-d", "-x", "160", "-y", "50", cmd).CombinedOutput(); err != nil {
		t.Fatalf("tmux: %v %s", err, out)
	}
	pane := func() string {
		b, _ := exec.Command(tmux, "-L", sock, "capture-pane", "-p").Output()
		return string(b)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the TUI:\n%s", pane())
		}
		exec.Command(tmux, "-L", sock, "kill-server").Run()
		stop := exec.Command(exe, "app-server", "daemon", "stop")
		stop.Stdin = nil
		stop.Run()
		// what the TUI started (the app-server, its pid-update-loop) runs
		// from this test's CODEX_HOME, and ends with it whatever stop said
		time.Sleep(time.Second)
		out, _ := exec.Command("ps", "-axo", "pid=,command=").Output()
		for _, l := range strings.Split(string(out), "\n") {
			f := strings.Fields(l)
			if len(f) < 2 || !strings.Contains(l, codexHomeDir) {
				continue
			}
			if id, err := strconv.Atoi(f[0]); err == nil && id != os.Getpid() {
				if p, err := os.FindProcess(id); err == nil {
					p.Kill()
				}
			}
		}
		os.Remove(filepath.Join("/tmp", "tmux-"+strconv.Itoa(os.Getuid()), sock)) // tmux keeps its socket there
	})
	b, err := exec.Command(tmux, "-L", sock, "list-panes", "-F", "#{pane_pid}").Output()
	if err != nil {
		t.Fatal(err)
	}
	tui, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	// magpie sees only this test's Codex: the TUI and its app-server
	listProcesses = func(ctx context.Context) ([]proc.Process, error) {
		ps, err := proc.List(ctx, "codex")
		if err != nil {
			return nil, err
		}
		mine := daemonPIDs(codexHomeDir)
		var out []proc.Process
		for _, p := range ps {
			if p.PID == tui || containsInt(mine, p.PID) {
				out = append(out, p)
			}
		}
		return out, nil
	}

	waitFor := func(what string, within time.Duration, ok func() bool) {
		t.Helper()
		end := time.Now().Add(within)
		for !ok() {
			if time.Now().After(end) {
				t.Fatalf("no %s in %s", what, within)
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	var stopped []codexStoppedTurn
	waitFor("turn stopped on the usage limit", 90*time.Second, func() bool {
		stopped = codexStoppedTurns(codexHomeDir, time.Now().Add(-time.Hour))
		return len(stopped) == 1
	})

	// magpie's switch: Codex signed in to the other account
	writeAuth("acct-b")
	noteCodexSwitch("acct-a@example.com", "acct-b@example.com")
	noteCodexContinue("acct-a@example.com", "acct-b@example.com", time.Now())
	if CodexDaemonStale() == "" {
		t.Fatal("the app-server isn't seen left on the used-up account")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if n := codexContinueStep(ctx, time.Now()); n != 1 {
		t.Fatalf("went on with %d turns, want 1", n)
	}
	waitFor("继续 on the new account", 60*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, s := range turns {
			if s.account == "acct-b" && s.text == CodexContinueWord {
				return true
			}
		}
		return false
	})
	// the turn magpie started is the one Codex ran and finished: its id,
	// from turn/start, is the rollout's turn_id
	g, ok := readCodexContinued()
	if !ok || len(g.Started) != 1 {
		t.Fatalf("started turns kept: %v %v", g.Started, ok)
	}
	var started string
	for k := range g.Started {
		started = strings.TrimPrefix(k, stopped[0].thread+"/")
	}
	waitFor("task_complete without an error for turn "+started, 60*time.Second, func() bool {
		return rolloutTurnEndedWell(stopped[0].path, started)
	})
	if !strings.Contains(pane(), CodexContinueWord) {
		t.Errorf("the TUI doesn't show the turn:\n%s", pane())
	}
	// once only, and the turn magpie started is never gone on with
	if n := codexContinueStep(ctx, time.Now()); n != 0 {
		t.Errorf("a second look went on with %d", n)
	}
	mu.Lock()
	defer mu.Unlock()
	// Codex also asks for a title on its own (sometimes after the 继续), so
	// only the user's turns are counted
	var a, cont int
	for _, s := range turns {
		switch {
		case s.account == "acct-a" && s.text == "say hi":
			a++
		case s.text == "继续":
			if s.account != "acct-b" {
				t.Errorf("继续 went on %s", s.account)
			}
			cont++
		}
	}
	if cont != 1 {
		t.Errorf("继续 sent %d times, want 1 (%+v)", cont, turns)
	}
	if a == 0 {
		t.Errorf("acct-a had no turn (%+v)", turns)
	}
}

// testCA makes a CA and a server certificate it signs for 127.0.0.1,
// answering the CA's PEM.
func testCA(t *testing.T) ([]byte, tls.Certificate) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	caT := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "magpie test CA"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	caDER, err := x509.CreateCertificate(rand.Reader, caT, caT, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, _ := x509.ParseCertificate(caDER)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafT := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "127.0.0.1"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, DNSNames: []string{"localhost"},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, leafT, caCert, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), tls.Certificate{Certificate: [][]byte{der, caDER}, PrivateKey: key}
}

// rolloutTurnEndedWell says whether Codex wrote a task_complete with no
// error for turn in the rollout at path.
func rolloutTurnEndedWell(path, turn string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, l := range bytes.Split(b, []byte("\n")) {
		var e struct {
			Type    string `json:"type"`
			Payload struct {
				Type   string          `json:"type"`
				TurnID string          `json:"turn_id"`
				Error  json.RawMessage `json:"error"`
			} `json:"payload"`
		}
		if json.Unmarshal(l, &e) != nil || e.Type != "event_msg" || e.Payload.Type != "task_complete" || e.Payload.TurnID != turn {
			continue
		}
		return len(e.Payload.Error) == 0 || string(e.Payload.Error) == "null"
	}
	return false
}

// lastUserText is the text of a Responses request's last user message.
func lastUserText(body []byte) string {
	var r struct {
		Input []struct {
			Role    string `json:"role"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"input"`
	}
	if json.Unmarshal(body, &r) != nil {
		return ""
	}
	for i := len(r.Input) - 1; i >= 0; i-- {
		if r.Input[i].Role != "user" {
			continue
		}
		var b bytes.Buffer
		for _, c := range r.Input[i].Content {
			b.WriteString(c.Text)
		}
		return b.String()
	}
	return ""
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func containsInt(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
