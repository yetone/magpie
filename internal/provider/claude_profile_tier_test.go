package provider

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

// Max 5x has no planDisplayName: Claude Code keeps the upgraded plan's
// organizationRateLimitTier in its stamped profile while credentials
// still name the Pro plan it signed in on (#8150)
func TestClaudeMax5xProfileWithoutPlanName(t *testing.T) {
	auth, err := json.Marshal(map[string]any{"claudeAiOauth": map[string]any{
		"accessToken": "profile-tier-access", "refreshToken": "profile-tier-refresh",
		"expiresAt": time.Now().Add(time.Hour).UnixMilli(), "subscriptionType": "pro",
		"subscriptionTypeSource": "sign_in", "rateLimitTier": "default_claude_ai",
		"scopes": []string{"user:inference", "user:profile"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	profile := func(email, tier string, stamp any) map[string]any {
		return map[string]any{
			"emailAddress": email, "organizationUuid": "profile-tier-org",
			"organizationType": "claude_max", "organizationRateLimitTier": tier,
			"billingType": "apple_subscription", "profileFetchedAt": stamp,
		}
	}
	current := func() map[string]any {
		return profile("max5x@example.com", "default_claude_max_5x", float64(1795853971000))
	}

	t.Run("live provider", func(t *testing.T) {
		home := claudeHome(t)
		writeFile(t, filepath.Join(home, ".claude", ".credentials.json"), json.RawMessage(auth))
		writeFile(t, filepath.Join(home, ".claude.json"), map[string]any{"oauthAccount": current()})
		forgetAccountCaches()
		if p, ok := claudeAccount(); !ok || p.Account == nil || p.Account.Plan != "max" {
			t.Fatalf("live provider account %+v, found %v; want Max", p.Account, ok)
		}
	})

	for _, renewed := range []bool{false, true} {
		name := "same tokens"
		if renewed {
			name = "renewed tokens"
		}
		t.Run(name, func(t *testing.T) {
			claudeHome(t)
			old := profile("max5x@example.com", "default_claude_ai", float64(1795136138000))
			kept, _ := json.Marshal(old)
			l := savedLogin{Agent: "claude", User: "max5x@example.com", Plan: "pro", On: true, Auth: auth, Profile: kept}
			c, ok := parseClaudeCredentials(auth)
			if !ok {
				t.Fatal("credentials do not parse")
			}
			if renewed {
				c.OAuth.AccessToken = "profile-tier-renewed-access"
				c.OAuth.RefreshToken = "profile-tier-renewed-refresh"
			}
			b, err := c.marshal()
			if err != nil {
				t.Fatal(err)
			}
			dir := claudeAccountDir(l.User)
			writeFile(t, filepath.Join(dir, ".credentials.json"), json.RawMessage(b))
			writeFile(t, filepath.Join(dir, ".claude.json"), map[string]any{"oauthAccount": current()})
			has, changed, err := syncClaudeDir(&l)
			if err != nil || !has || !changed || l.Plan != "max" {
				t.Fatalf("sync has=%v changed=%v plan=%q err=%v; want changed Max login", has, changed, l.Plan, err)
			}
			if l.Renewed.IsZero() == renewed {
				t.Errorf("renewal timestamp %v, tokens renewed %v", l.Renewed, renewed)
			}
			var saved map[string]any
			if err := json.Unmarshal(l.Profile, &saved); err != nil {
				t.Fatal(err)
			}
			if got := saved["organizationRateLimitTier"]; got != "default_claude_max_5x" {
				t.Errorf("saved profile tier %v, want default_claude_max_5x", got)
			}
			if _, changed, err := syncClaudeDir(&l); err != nil || changed {
				t.Errorf("unchanged directory changed=%v err=%v", changed, err)
			}
			if err := writeLogins([]savedLogin{l}); err != nil {
				t.Fatal(err)
			}
			forgetAccountCaches()
			if rows := Logins("claude"); len(rows) != 1 || rows[0].Plan != "max" {
				t.Errorf("saved account rows %+v, want one Max account", rows)
			}
		})
	}

	for _, tc := range []struct {
		name  string
		stamp any
		user  string
		tier  string
		want  string
	}{
		{"stamped", float64(1795853971000), "max5x@example.com", "default_claude_max_5x", "max"},
		{"numeric stamp", json.Number("1795853971000"), "max5x@example.com", "default_claude_max_5x", "max"},
		{"unstamped", nil, "max5x@example.com", "default_claude_max_5x", "pro"},
		{"zero stamp", float64(0), "max5x@example.com", "default_claude_max_5x", "pro"},
		{"invalid stamp", "1795853971000", "max5x@example.com", "default_claude_max_5x", "pro"},
		{"another account", float64(1795853971000), "other@example.com", "default_claude_max_5x", "pro"},
		{"unknown tier", float64(1795853971000), "max5x@example.com", "default_claude_max_50x", "pro"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claudeHome(t)
			p, _ := json.Marshal(profile(tc.user, tc.tier, tc.stamp))
			l := savedLogin{Agent: "claude", User: "max5x@example.com", Plan: "pro", Auth: auth, Profile: p}
			b, _ := json.Marshal([]savedLogin{l})
			ls, err := parseLogins(b)
			if err != nil || len(ls) != 1 || ls[0].Plan != tc.want {
				t.Fatalf("reload accounts %+v err=%v, want one %s", ls, err, tc.want)
			}
			c, _ := parseClaudeCredentials(auth)
			l.Profile = json.RawMessage(`{"emailAddress":"max5x@example.com"}`)
			before := bytes.Clone(l.Profile)
			writeFile(t, filepath.Join(claudeAccountDir(l.User), ".claude.json"), map[string]any{"oauthAccount": json.RawMessage(p)})
			_, err = takeClaudeDir(&l, c)
			if err != nil || l.Plan != tc.want {
				t.Errorf("directory plan %q err=%v, want %s", l.Plan, err, tc.want)
			}
			if tc.want == "pro" && !bytes.Equal(before, l.Profile) {
				t.Errorf("untrusted profile replaced the saved profile: %s", l.Profile)
			}
		})
	}
}
