package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// codexRefreshProxy is a proxy that answers ChatGPT's token refresh
// itself, as OpenAI would: the refresh token "r-<who>@<workspace>#<n>"
// is a sign-in to that account, renewed to "n-<who>@<workspace>". It
// tells what it was asked.
func codexRefreshProxy(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		seen = append(seen, r.URL.String())
		mu.Unlock()
		rt, _, _ := strings.Cut(body["refresh_token"], "#")
		who, ws, ok := strings.Cut(strings.TrimPrefix(rt, "r-"), "@")
		if !ok {
			w.WriteHeader(400)
			json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"id_token":      codexIDToken(who+"@example.com", ws),
			"access_token":  fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Hour).Unix())}),
			"refresh_token": "n-" + who + "@" + ws,
		})
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(seen)
	}
}

func codexIDToken(email, ws string) string {
	return fakeJWT(map[string]any{"email": email,
		"https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "plus", "chatgpt_account_id": ws}})
}

// codexAuthFile is auth.json as Codex writes it after `codex login`.
func codexAuthFile(email, ws, refresh string) string {
	b, _ := json.Marshal(map[string]any{"OPENAI_API_KEY": nil, "auth_mode": "chatgpt",
		"tokens": map[string]any{"id_token": codexIDToken(email, ws),
			"access_token":  fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Hour).Unix())}),
			"refresh_token": refresh, "account_id": ws}})
	return string(b)
}

// savedCodexLogins keeps ChatGPT accounts in magpie beside the agent's
// own, as signing in from magpie does, each on or off.
func savedCodexLogins(t *testing.T, accts ...savedLogin) {
	t.Helper()
	loginsMu.Lock()
	defer loginsMu.Unlock()
	if err := writeLogins(nameAlike(accts)); err != nil {
		t.Fatal(err)
	}
}

func savedCodex(t *testing.T, email, ws, refresh string, on bool) savedLogin {
	t.Helper()
	l, err := codexLogin(codexIDToken(email, ws), fakeJWT(map[string]any{"exp": float64(time.Now().Add(time.Hour).Unix())}), refresh, ws)
	if err != nil {
		t.Fatal(err)
	}
	l.On = on
	return l
}

func savedByWorkspace(t *testing.T, ws string) []savedLogin {
	t.Helper()
	loginsMu.Lock()
	defer loginsMu.Unlock()
	var out []savedLogin
	for _, l := range readLogins() {
		if _, w := codexWho(l.Auth); l.Agent == "codex" && w == ws {
			out = append(out, l)
		}
	}
	return out
}

// xjdata on X: an outside tool signs a ChatGPT account magpie has in
// again and imports the new auth.json. It updates that account, not
// another seat of the same email: its refresh goes through the account's
// own proxy, not the global one (none here, and the network unreachable),
// and the account stays off as the user left it, its proxy as it was.
func TestImportUpdatesTheAccountThroughItsProxy(t *testing.T) {
	for _, signedIn := range []bool{true, false} {
		name := "codex signed in"
		if !signedIn {
			name = "codex signed out" // a Docker magpie with no Codex of its own
		}
		t.Run(name, func(t *testing.T) {
			home := claudeHome(t)
			dialed := dialsOut(t)
			plusProxy, plusSaw := codexRefreshProxy(t)
			teamProxy, teamSaw := codexRefreshProxy(t)
			old := codexTokenURL
			t.Cleanup(func() { codexTokenURL = old })
			codexTokenURL = "http://auth.openai.invalid/oauth/token"
			if signedIn {
				codexSignIn(t, home, "live@example.com", "r-live")
			}
			savedCodexLogins(t,
				savedCodex(t, "a@example.com", "ws-plus", "r-a@ws-plus", false),
				savedCodex(t, "a@example.com", "ws-team", "r-a@ws-team", true))
			plus, team := savedByWorkspace(t, "ws-plus")[0].User, savedByWorkspace(t, "ws-team")[0].User
			setProxies(t, "codex", "", map[string]string{accountKey(plus): plusProxy.URL, accountKey(team): teamProxy.URL})

			// the outside tool's new sign-in to the Plus workspace
			rs, err := ImportLogins(context.Background(), "codex", []string{codexAuthFile("a@example.com", "ws-plus", "r-a@ws-plus#2")})
			if err != nil {
				t.Fatal(err)
			}
			if len(rs) != 1 || rs[0].Status != "updated" || rs[0].User != plus {
				t.Fatalf("results %+v, want %s updated", rs, plus)
			}
			if got := plusSaw(); len(got) != 1 || !strings.Contains(got[0], "auth.openai.invalid") {
				t.Fatalf("the account's proxy saw %q", got)
			}
			if got, d := teamSaw(), dialed(); len(got) != 0 || len(d) != 0 {
				t.Fatalf("the other seat's proxy saw %q, dialed direct %q", got, d)
			}
			ps := savedByWorkspace(t, "ws-plus")
			if len(ps) != 1 {
				t.Fatalf("%d records for the Plus seat", len(ps))
			}
			var a codexAuth
			if json.Unmarshal(ps[0].Auth, &a) != nil || a.Tokens.RefreshToken != "n-a@ws-plus" || ps[0].User != plus {
				t.Fatalf("kept %+v %+v", ps[0], a.Tokens)
			}
			if ps[0].On {
				t.Fatal("the account the user turned off was turned on by the import")
			}
			ts := savedByWorkspace(t, "ws-team")
			if len(ts) != 1 || !ts[0].On || !strings.Contains(string(ts[0].Auth), "r-a@ws-team") {
				t.Fatalf("the Team seat changed: %+v", ts)
			}
			if p, _ := storedPicks("codex"); p.AccountProxies[accountKey(plus)] != plusProxy.URL || p.AccountProxies[accountKey(team)] != teamProxy.URL || p.Proxy != "" {
				t.Fatalf("proxies now %q %v", p.Proxy, p.AccountProxies)
			}
			// the agent stays signed in to what it was
			b, err := os.ReadFile(filepath.Join(home, ".codex", "auth.json"))
			if signedIn && (err != nil || !strings.Contains(string(b), "r-live")) {
				t.Fatalf("Codex's own sign-in changed: %s %v", b, err)
			}
			if !signedIn && err == nil {
				t.Fatalf("Codex signed in to the imported account: %s", b)
			}
		})
	}
}

// An account magpie doesn't have yet is refreshed through the proxy its
// requests will go through, the subscription's, as signing in is
// (#1663), not the global one.
func TestImportNewAccountThroughTheSubscriptionsProxy(t *testing.T) {
	home := claudeHome(t)
	dialed := dialsOut(t)
	sub, subSaw := codexRefreshProxy(t)
	old := codexTokenURL
	t.Cleanup(func() { codexTokenURL = old })
	codexTokenURL = "http://auth.openai.invalid/oauth/token"
	codexSignIn(t, home, "live@example.com", "r-live")
	setProxies(t, "codex", sub.URL, nil)
	rs, err := ImportLogins(context.Background(), "codex", []string{codexAuthFile("b@example.com", "ws-b", "r-b@ws-b#1")})
	if err != nil {
		t.Fatal(err)
	}
	if importStatuses(rs) != "b@example.com:added" {
		t.Fatalf("results %+v", rs)
	}
	if got, d := subSaw(), dialed(); len(got) != 1 || len(d) != 0 {
		t.Fatalf("the subscription's proxy saw %q, dialed direct %q", got, d)
	}
	if ls := savedByWorkspace(t, "ws-b"); len(ls) != 1 || !ls[0].On {
		t.Fatalf("kept %+v", ls)
	}
}
