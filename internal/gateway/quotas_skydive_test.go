package gateway

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// An account's Skydive allowance (#11412) stays on the computer that read
// it: with it on and read, the quotas the gateway answers, to this computer
// and to another with a key, hold Codex's windows alone, and asking for them
// asks ChatGPT for no Skydive.
func TestQuotasLeaveSkydiveOut(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	const me = "sky-11412@example.com"
	jwt := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	dir := filepath.Join(os.Getenv("HOME"), ".codex")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), mustJSON(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token":      jwt(map[string]any{"email": me, "https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "pro", "chatgpt_account_id": "acct-11412"}}),
		"access_token":  jwt(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
		"refresh_token": "r", "account_id": "acct-11412"}}), 0o600); err != nil {
		t.Fatal(err)
	}
	provider.ForgetAccounts()
	t.Cleanup(provider.ForgetAccounts)
	var codex, skydive atomic.Int32
	chatgpt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != "/backend-api/wham/usage":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Query().Get("source") == "skydive":
			skydive.Add(1)
			w.Write([]byte(`{"rate_limit":{"primary_window":{"used_percent":100,"limit_window_seconds":172800,"reset_after_seconds":3600,"is_trial":true}}}`))
		default:
			codex.Add(1)
			w.Write([]byte(`{"plan_type":"pro","rate_limit":{"primary_window":{"used_percent":37,"limit_window_seconds":18000,"reset_after_seconds":3600}}}`))
		}
	}))
	t.Cleanup(chatgpt.Close)
	codexBaseIs(t, chatgpt.URL+"/backend-api/codex")
	_, secrets := newCaller(t, "Owner")
	if err := settings.SetSkydive(true); err != nil {
		t.Fatal(err)
	}
	provider.RefreshUsage(t.Context(), "codex", me)
	left, _ := provider.SkydiveLeft(t.Context(), []string{me})
	if len(left) != 1 || len(left[0].Windows) != 1 || left[0].Windows[0].Name != "2 days" || skydive.Load() != 1 {
		t.Fatalf("read %+v, asked %d times", left, skydive.Load())
	}

	// Codex's read again with Skydive's known
	was := codex.Load()
	provider.AskUsage()
	provider.RefreshUsage(t.Context(), "codex", me)
	if codex.Load() == was {
		t.Fatal("Codex's allowance wasn't read again")
	}

	h := lanGuard(New().Handler())
	for _, from := range []string{"127.0.0.1:5000", "192.168.1.9:5000"} {
		for _, path := range []string{"/v1/magpie/quotas", "/v1/magpie/quotas?kept=1", "/v1/magpie/quotas/history", provider.RemoteCardsPath, AccountsPath} {
			r := httptest.NewRequest("GET", path, nil)
			r.RemoteAddr = from
			r.Header.Set("Authorization", "Bearer "+secrets[0])
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			body := w.Body.String()
			if w.Code != 200 || !strings.Contains(body, me) {
				t.Errorf("%s from %s: %d %s", path, from, w.Code, body)
			}
			for _, s := range []string{"2 days", "skydive", "Skydive", "is_trial", `"trial"`} {
				if strings.Contains(body, s) {
					t.Errorf("%s from %s has %q: %s", path, from, s, body)
				}
			}
		}
	}
	if n := skydive.Load(); n != 1 {
		t.Errorf("the gateway's answers asked for Skydive's: %d", n)
	}
}
