package usageapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// With "Only switch agy's sign-in" on, agy's and the Antigravity app's
// calls go straight to Google and are read from their session files,
// which name no account: the Requests page said only "Local session"
// (Q_in_Atl on X). magpie's own record of the switches it made names
// each such call by the account agy was on when it was made, and the
// provider whose sign-in that is. A call before the record, one on
// another sign-in (the Insiders app's, T3 Code's agy profile), another
// agent's, and every call when the record can't be read, stay unnamed.
// The conversations are the sessions package's real ones (agy 1.2.16's,
// Antigravity 2.30's, T3 Code's agy profile).
func TestLedgerNamesAgyCallsBySwitch(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("T3CODE_HOME", "")
	for _, c := range [][2]string{
		{"agy", sessions.AgyDir()},
		{"antigravity-2.30-tools", sessions.AntigravityAppDir()},
		{"antigravity-2.30-tools", sessions.AntigravityInsidersDir()},
		{"agy-t3", filepath.Join(h, ".t3", "userdata", "providers", "antigravity", "p1", "antigravity-acp")},
	} {
		if err := os.CopyFS(c[1], os.DirFS(filepath.Join("..", "sessions", "testdata", c[0]))); err != nil {
			t.Fatal(err)
		}
	}
	const (
		agy   = "2b0e6c1a-1d3e-4f6a-9a51-0f1c2d3e4f5a"
		app   = "a9b3e500-3594-49ed-b821-3418225e1990"
		t3agy = "f8dd5efd-4ce8-499e-8359-ac13b3b2dd03"
	)
	now := time.Now().UTC().Truncate(time.Second)
	record := filepath.Join(settings.Dir(), "agy-switches.jsonl")
	if err := os.MkdirAll(filepath.Dir(record), 0o700); err != nil {
		t.Fatal(err)
	}
	// the record as switchAgyLogin writes it: to a three hours ago, then
	// from a to b an hour ago
	line := func(at time.Time, from, to string) string {
		b, _ := json.Marshal(map[string]string{"at": at.Format(time.RFC3339Nano), "from": from, "to": to})
		return string(b) + "\n"
	}
	if err := os.WriteFile(record, []byte(line(now.Add(-3*time.Hour), "", "a@x.com")+line(now.Add(-time.Hour), "a@x.com", "b@x.com")), 0o600); err != nil {
		t.Fatal(err)
	}
	type call struct {
		agent, session string
		ago            time.Duration
		want           string
	}
	calls := []call{
		{"agy", agy, 2 * time.Hour, "a@x.com"},
		{"agy", agy, 30 * time.Minute, "b@x.com"},
		{"antigravity", app, 20 * time.Minute, "b@x.com"},
		{"agy", agy, 4 * time.Hour, ""},                                       // before the record
		{"antigravity", "insiders-" + app, 10 * time.Minute, ""},              // the Insiders app's own sign-in
		{"agy", t3agy, 15 * time.Minute, ""},                                  // T3 Code's agy profile's
		{"agy", "0000aaaa-0000-0000-0000-000000000000", 25 * time.Minute, ""}, // no such conversation here
		{"claude", agy, 5 * time.Minute, ""},
	}
	old := usage.LogCalls
	usage.LogCalls = func(time.Time) []sessions.Call {
		var out []sessions.Call
		for i, c := range calls {
			out = append(out, sessions.Call{Agent: c.agent, Session: c.session, Time: now.Add(-c.ago), Model: "gemini-4-argon", Msg: string(rune('a' + i)), Tokens: sessions.Tokens{Input: 100 + i, Output: 10}})
		}
		return out
	}
	t.Cleanup(func() { usage.LogCalls = old })

	check := func(t *testing.T, named bool) {
		t.Helper()
		l := LedgerPage(usage.All, usage.Filter{}, 0, 100)
		if len(l.Rows) != len(calls) {
			t.Fatalf("%d rows, want %d: %+v", len(l.Rows), len(calls), l.Rows)
		}
		for _, c := range calls {
			var r *Row
			for i := range l.Rows {
				if x := &l.Rows[i]; x.Agent == c.agent && x.Session == c.session && x.Time.Equal(now.Add(-c.ago)) {
					r = x
				}
			}
			if r == nil {
				t.Fatalf("no row for %+v", c)
			}
			want := c.want
			if !named {
				want = ""
			}
			if r.SessionAccount != want || (want != "") != (r.SignedIn != nil) {
				t.Errorf("%s %s %v ago: account %q, signed in %+v; want %q", c.agent, c.session, c.ago, r.SessionAccount, r.SignedIn, want)
			}
			if r.SignedIn != nil && (r.SignedIn.ID != "agy-cli" || r.SignedIn.Name == "") {
				t.Errorf("signed in on %+v, want agy-cli's", r.SignedIn)
			}
			if r.Provider != usage.UnknownProvider || r.Source != "log" {
				t.Errorf("the row's own provider %q, source %q, changed", r.Provider, r.Source)
			}
			if want != "" {
				b, _ := json.Marshal(r)
				if !strings.Contains(string(b), `"signed_in":{"id":"agy-cli"`) || !strings.Contains(string(b), `"session_account":"`+want+`"`) {
					t.Errorf("the page reads %s", b)
				}
			}
		}
	}
	t.Run("named", func(t *testing.T) { check(t, true) })
	t.Run("record unreadable", func(t *testing.T) {
		if err := os.Remove(record); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(record, 0o700); err != nil {
			t.Fatal(err)
		}
		check(t, false)
	})
}
