package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Every notification goes to the channels set too (Bark, Telegram …), so one
// about an account the user gave no name, which its vendor names by its phone
// number, shows the number cut (join_xin on X). A name of the user's own and
// an e-mail address are titled as they were.
func TestAlertsCutAPhoneNumber(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	if err := os.MkdirAll(filepath.Dir(provider.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(provider.Path(), []byte(`{"providers":[{"id":"workbuddy","accountNames":{"13700137000":"13900139000 (work)"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	provider.Changed()
	t.Cleanup(provider.Changed)
	now := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	at := now.Add(30 * time.Hour)
	quota := func(a provider.QuotaAlert) func(string) string {
		return func(user string) string {
			a.Provider, a.Name, a.User = "workbuddy", "WorkBuddy", user
			title, body := alertText("zh", a, 5, false, now)
			return title + "\n" + body
		}
	}
	signIn := func(a provider.SignInAlert) func(string) string {
		return func(user string) string {
			a.Provider, a.Name, a.User = "workbuddy", "WorkBuddy", user
			title, body := signInText("zh", a, now)
			return title + "\n" + body
		}
	}
	for _, c := range []struct {
		name string
		text func(user string) string
	}{
		{"allowance", quota(provider.QuotaAlert{Window: "5 hours", Used: 82, ResetsAt: &at})},
		{"balance", quota(provider.QuotaAlert{Balance: "¥4.20"})},
		{"allowance to use up", quota(provider.QuotaAlert{Window: "7 days", Used: 45, ResetsAt: &at, Kind: "renews"})},
		{"resets to use up", quota(provider.QuotaAlert{ResetsAt: &at, Kind: "expires", Credits: 2})},
		{"credits to use up", quota(provider.QuotaAlert{Window: "Bonus", ResetsAt: &at, Kind: "lapses", Amount: 9, Unit: "credits"})},
		{"signed out", signIn(provider.SignInAlert{Kind: "lapsed"})},
		{"sign-in ending", signIn(provider.SignInAlert{Kind: "ending", EndsAt: &at})},
		{"daily summary", func(user string) string {
			_, body := barkDailyText("zh", usage.Totals{}, "USD", 1, []provider.QuotaAlert{{Provider: "workbuddy", Name: "WorkBuddy", User: user, Window: "5 hours", Used: 82}}, 5, false, now)
			return body
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			for user, want := range map[string]string{
				"13812345678":     "138…78",
				"13700137000":     "13900139000 (work)",
				"ann@example.com": "ann@example.com",
			} {
				if got := c.text(user); !strings.Contains(got, "WorkBuddy · "+want) {
					t.Errorf("%s: %q, want %q named", user, got, want)
				}
			}
			if got := c.text("13812345678"); strings.Contains(got, "1234567") {
				t.Errorf("the number whole: %q", got)
			}
		})
	}
}
