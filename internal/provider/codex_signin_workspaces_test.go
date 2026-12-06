package provider

import (
	"strings"
	"testing"
	"time"
)

// magpie's own ChatGPT (Codex) sign-in to two Business workspaces of one
// email keeps two accounts, told apart by the ID token's
// chatgpt_account_id; the same workspace signed in to again is one, its
// tokens the newer (the Sign in with ChatGPT sibling is
// TestChatGPTAPIWorkspacesOfOneEmail).
func TestCodexSignInWorkspacesOfOneEmail(t *testing.T) {
	signIn(t) // Codex itself is on me@example.com's Pro
	login := func(workspace, refresh string) savedLogin {
		t.Helper()
		exp := float64(time.Now().Add(time.Hour).Unix())
		l, err := codexLogin(fakeJWT(map[string]any{"email": "biz@example.com", "https://api.openai.com/auth": map[string]any{
			"chatgpt_plan_type": "business", "chatgpt_account_id": workspace}}),
			fakeJWT(map[string]any{"exp": exp, "r": refresh}), refresh, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := addLoginNamed(&l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	one := login("ws-one", "r-one")
	two := login("ws-two", "r-two")
	if strings.EqualFold(one.User, two.User) || !strings.HasPrefix(two.User, "biz@example.com · Business") {
		t.Fatalf("the two workspaces read alike: %q, %q", one.User, two.User)
	}
	seats := func() map[string]string {
		out := map[string]string{}
		for _, l := range readLogins() {
			if l.Agent == "codex" && strings.HasPrefix(l.User, "biz@example.com") {
				ws, refresh := workspaceOf(t, l.User)
				out[ws] = l.User + " " + refresh
			}
		}
		return out
	}
	if got := seats(); len(got) != 2 || got["ws-one"] != one.User+" r-one" || got["ws-two"] != two.User+" r-two" {
		t.Fatalf("kept %v", got)
	}
	if again := login("ws-one", "r-one-again"); again.User != one.User {
		t.Fatalf("signed in again as %q, was %q", again.User, one.User)
	}
	if got := seats(); len(got) != 2 || got["ws-one"] != one.User+" r-one-again" || got["ws-two"] != two.User+" r-two" {
		t.Fatalf("after signing in again %v", got)
	}
}
