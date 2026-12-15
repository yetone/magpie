package provider

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Five ChatGPT Team seats of one workspace, two of them telling its
// 16,723.7 credits: the two cards say they tell one balance, and no card
// says the workspace's id. A seat of another workspace, the same email's
// personal account, one whose sign-in doesn't say its workspace, another
// provider's account of the same name and a remote magpie's card are in no
// pool of it.
func TestCodexSeatsShareTheWorkspacesCredits(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/.config")
	t.Setenv("XDG_CACHE_HOME", home+"/.cache")
	seat := func(name, workspace string, claimOnly bool) savedLogin {
		jwt := fakeJWT(map[string]any{"email": name, "https://api.openai.com/auth": map[string]any{"chatgpt_account_id": workspace}})
		tokens := map[string]string{"id_token": jwt, "access_token": jwt, "refresh_token": "r"}
		if !claimOnly {
			tokens["account_id"] = workspace
		}
		b, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": tokens})
		return savedLogin{Agent: "codex", User: name, Auth: b}
	}
	saveLogins(t,
		seat("A@example.com · Team", "ws-secret", false), seat("b@example.com · Team", "ws-secret", true),
		seat("c@example.com · Team", "ws-secret", false),
		seat("a@example.com", "own-a", false), seat("d@example.com · Team", "ws-other", false),
		seat("e@example.com", "", false), seat("f@example.com", "", false))
	card := func(provider, user, balance string) SubscriptionQuota {
		return SubscriptionQuota{Provider: provider, User: user, Balance: balance}
	}
	remote := card("codex", "b@example.com · Team", "9 credits")
	remote.From, remote.CreditsPool = "mini", "as told"
	in := []SubscriptionQuota{
		card("codex", "a@example.com · Team", "16723.7 credits"), card("codex", "b@example.com · Team", "16723.7 credits"),
		card("codex", "c@example.com · Team", ""), card("codex", "a@example.com", "5 credits"),
		card("codex", "d@example.com · Team", "16723.7 credits"), card("codex", "e@example.com", "5 credits"),
		card("codex", "f@example.com", "5 credits"), card("claude", "b@example.com · Team", "5 credits"), remote,
	}
	first := "A@example.com · Team"
	want := []string{first, first, "", "", "", "", "", "", "as told"}
	out := withAccountNames(in)
	for i, q := range out {
		if q.CreditsPool != want[i] {
			t.Errorf("%s %q: pool %q, want %q", q.Provider, q.User, q.CreditsPool, want[i])
		}
	}
	if in[0].CreditsPool != "" {
		t.Error("the cached card was written to")
	}
	// GET /v1/magpie/quotas says it too, and never the workspace's id
	told := cardsReport(out, nil, nil, time.Now(), false)
	if told[1].CreditsPool != first {
		t.Errorf("the report's pool %q, want %q", told[1].CreditsPool, first)
	}
	if b, _ := json.Marshal([]any{out, told}); strings.Contains(string(b), "ws-secret") {
		t.Error("a card tells the workspace's id")
	}
}
