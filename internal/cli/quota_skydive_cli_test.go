package cli

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agentenv"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// magpie quota tells a ChatGPT account's Skydive allowance in its line and
// under a key of its own in --json, never among its windows (#11412), and
// says unknown for what ChatGPT didn't tell; with Skydive off nothing is
// asked and nothing of it is there. magpie quota refresh is the same.
func TestQuotaTellsSkydive(t *testing.T) {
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

	var asked atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != "/backend-api/wham/usage":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Query().Get("source") != "skydive":
			fmt.Fprint(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":12,"limit_window_seconds":18000,"reset_after_seconds":14400}}}`)
		case r.Header.Get("ChatGPT-Account-Id") == "acct-quiet":
			asked.Add(1)
			w.WriteHeader(http.StatusForbidden)
		default:
			asked.Add(1)
			fmt.Fprint(w, `{"rate_limit":{"primary_window":{"used_percent":38,"limit_window_seconds":604800,"reset_after_seconds":86400,"is_trial":true},"secondary_window":{"limit_window_seconds":1209600}}}`)
		}
	}))
	t.Cleanup(up.Close)
	oldBase := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = oldBase })

	jwt := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	var ls []map[string]any
	for _, name := range []string{"told", "quiet"} {
		user := name + "@example.com"
		ls = append(ls, map[string]any{"agent": "codex", "user": user, "plan": "plus", "seen": time.Now(), "on": true,
			"auth": map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
				"id_token":      jwt(map[string]any{"email": user}),
				"access_token":  jwt(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
				"refresh_token": "r-" + name, "account_id": "acct-" + name}}})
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

	run := func(args ...string) string {
		t.Helper()
		provider.AskUsage() // what was read before doesn't stand
		out, err := stdoutOf(t, func() error { return quotaCmd(args) })
		if err != nil {
			t.Fatal(err, out)
		}
		return regexp.MustCompile("\x1b\\[[0-9;]*m").ReplaceAllString(out, "")
	}
	line := func(out, user string) string {
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, user) {
				return l
			}
		}
		return ""
	}
	type row struct {
		User    string `json:"user"`
		Error   string `json:"error"`
		Windows []struct {
			Name string  `json:"name"`
			Used float64 `json:"used"`
		} `json:"windows"`
		Skydive *provider.SkydiveUsage `json:"skydive"`
	}
	rows := func(out string) map[string]row {
		t.Helper()
		var rs []row
		if err := json.Unmarshal([]byte(out), &rs); err != nil {
			t.Fatal(err, out)
		}
		m := map[string]row{}
		for _, r := range rs {
			m[strings.TrimSuffix(r.User, "@example.com")] = r
			if len(r.Windows) != 1 || r.Windows[0].Used != 12 || r.Error != "" {
				t.Errorf("%s's Codex windows are %+v %q", r.User, r.Windows, r.Error)
			}
		}
		return m
	}

	if out := run("quota", "codex"); strings.Contains(out, "Skydive") || asked.Load() != 0 {
		t.Errorf("with Skydive off, asked %d times:\n%s", asked.Load(), out)
	}
	if out := run("quota", "codex", "--json"); strings.Contains(out, "skydive") || asked.Load() != 0 {
		t.Errorf("with Skydive off, asked %d times:\n%s", asked.Load(), out)
	}
	if err := settings.SetSkydive(true); err != nil {
		t.Fatal(err)
	}
	out := run("quota", "codex")
	if l := line(out, "told@"); !regexp.MustCompile(`12%.*Skydive 7d 38% ↻[^(]* trial +14d unknown$`).MatchString(l) {
		t.Errorf("told's line is %q in\n%s", l, out)
	}
	if l := line(out, "quiet@"); !regexp.MustCompile(`12%.*Skydive unknown`).MatchString(l) {
		t.Errorf("quiet's line is %q in\n%s", l, out)
	}
	if n := asked.Load(); n != 2 {
		t.Errorf("asked %d times for two accounts", n)
	}
	for _, args := range [][]string{{"quota", "codex", "--json"}, {"quota", "refresh", "codex", "--json"}} {
		out := run(args...)
		rs := rows(out)
		if s := rs["told"].Skydive; s == nil || len(s.Windows) != 2 || s.Windows[0].Used == nil || *s.Windows[0].Used != 38 ||
			!s.Windows[0].Trial || s.Windows[1].Used != nil || !strings.Contains(out, `"used": null`) {
			t.Errorf("%v: told's is %+v in\n%s", args, s, out)
		}
		if s := rs["quiet"].Skydive; s == nil || !s.Unknown || len(s.Windows) != 0 {
			t.Errorf("%v: quiet's is %+v", args, s)
		}
	}
}
