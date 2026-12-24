package cli

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// magpie quota and magpie accounts show nothing until every account has
// answered, so they ask all of them at once, where the app asks one after
// another: the vendor here answers nobody until each has asked, and a turn
// is an hour away.
func TestQuotaAndAccountsAskTogether(t *testing.T) {
	const n = 3
	for _, c := range []struct {
		name string
		args []string
		run  func(args []string) error
	}{
		{"quota", []string{"quota", "codex", "--json"}, quotaCmd},
		{"accounts", []string{"accounts", "codex", "--json"}, accountsCmd},
	} {
		t.Run(c.name, func(t *testing.T) {
			groupsHome(t)
			for _, k := range agentenv.Vars {
				t.Setenv(k, "")
				os.Unsetenv(k)
			}
			// no agent's CLI nor the keychain is asked: what answers is inert
			bin := t.TempDir()
			for _, name := range []string{"security", "secret-tool", "claude", "codex", "cursor-agent", "devin", "grok", "kiro-cli"} {
				testenv.Program(t, filepath.Join(bin, name), "#!/bin/sh\nexit 1\n")
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

			all := make(chan struct{})
			open := sync.OnceFunc(func() { close(all) })
			var mu sync.Mutex
			asked := map[string]bool{}
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/backend-api/wham/usage" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				mu.Lock()
				asked[r.Header.Get("ChatGPT-Account-Id")] = true
				if len(asked) == n {
					open()
				}
				mu.Unlock()
				<-all
				io.WriteString(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":12,"limit_window_seconds":18000,"reset_after_seconds":14400}}}`)
			}))
			t.Cleanup(up.Close)
			t.Cleanup(open)
			oldBase := provider.CodexBase
			provider.CodexBase = up.URL + "/backend-api/codex"
			t.Cleanup(func() { provider.CodexBase = oldBase })

			jwt := func(m map[string]any) string {
				b, _ := json.Marshal(m)
				return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
			}
			var ls []map[string]any
			for i := range n {
				user := fmt.Sprintf("%s-%d@example.com", c.name, i)
				ls = append(ls, map[string]any{"agent": "codex", "user": user, "plan": "plus", "seen": time.Now(), "on": true,
					"auth": map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
						"id_token":      jwt(map[string]any{"email": user}),
						"access_token":  jwt(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
						"refresh_token": "r-" + user, "account_id": "acct-" + user}}})
			}
			b, err := json.Marshal(ls)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "logins.json"), b, 0o600); err != nil {
				t.Fatal(err)
			}
			provider.ForgetAccounts()
			t.Cleanup(provider.ForgetAccounts)
			provider.AskUsage() // what another test read doesn't stand
			t.Cleanup(provider.PaceForTest(time.Hour, 24*time.Hour))

			out, err := stdoutOf(t, func() error { return c.run(c.args) })
			if err != nil {
				t.Fatal(err, out)
			}
			var rows []struct {
				User    string `json:"user"`
				Error   string `json:"error"`
				Windows []struct {
					Used float64 `json:"used"`
				} `json:"windows"`
			}
			if err := json.Unmarshal([]byte(out), &rows); err != nil {
				t.Fatal(err, out)
			}
			read := 0
			for _, r := range rows {
				if r.Error == "" && len(r.Windows) == 1 && r.Windows[0].Used == 12 {
					read++
				}
			}
			if read != n {
				t.Errorf("%d of %d accounts read:\n%s", read, n, out)
			}
		})
	}
}
