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

	"github.com/yetone/magpie/internal/settings"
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

// codexImportSetup keeps a@example.com's Plus seat (off) and Team seat
// (on) in magpie, each with its own proxy, and the refresh answered only
// through those (the network unreachable). It gives the seats' names and
// what each proxy was asked.
func codexImportSetup(t *testing.T) (plus, team string, plusSaw, teamSaw, dialed func() []string) {
	t.Helper()
	home := claudeHome(t)
	dialed = dialsOut(t)
	plusProxy, plusSaw := codexRefreshProxy(t)
	teamProxy, teamSaw := codexRefreshProxy(t)
	old := codexTokenURL
	t.Cleanup(func() { codexTokenURL = old })
	codexTokenURL = "http://auth.openai.invalid/oauth/token"
	codexSignIn(t, home, "live@example.com", "r-live")
	savedCodexLogins(t,
		savedCodex(t, "a@example.com", "ws-plus", "r-a@ws-plus", false),
		savedCodex(t, "a@example.com", "ws-team", "r-a@ws-team", true))
	plus, team = savedByWorkspace(t, "ws-plus")[0].User, savedByWorkspace(t, "ws-team")[0].User
	setProxies(t, "codex", "", map[string]string{accountKey(plus): plusProxy.URL, accountKey(team): teamProxy.URL})
	return plus, team, plusSaw, teamSaw, dialed
}

func codexRefreshOf(t *testing.T, ws string) string {
	t.Helper()
	ls := savedByWorkspace(t, ws)
	if len(ls) != 1 {
		t.Fatalf("%d records for %s", len(ls), ws)
	}
	var a codexAuth
	_ = json.Unmarshal(ls[0].Auth, &a)
	return a.Tokens.RefreshToken
}

// xjdata on X: an import told which account it updates (email and
// workspace) updates that one only. A sign-in to another, the same
// email's other seat included, or to an account magpie doesn't have, is
// rejected before ChatGPT is asked anything, so the tool's sign-in is
// left working; nothing is added.
func TestImportTargetUpdatesThatAccountOnly(t *testing.T) {
	plus, _, plusSaw, teamSaw, dialed := codexImportSetup(t)
	target := &ImportTarget{Email: "A@example.com", Workspace: "ws-plus"}
	files := []string{
		codexAuthFile("a@example.com", "ws-team", "r-a@ws-team#2"),
		codexAuthFile("b@example.com", "ws-b", "r-b@ws-b#1"),
		`{"tokens":{"refresh_token":"r-a@ws-plus#3","access_token":"x"}}`,
		codexAuthFile("a@example.com", "ws-plus", "r-a@ws-plus#2"),
	}
	rs, err := ImportLoginsWith(context.Background(), "codex", files, ImportOptions{Target: target})
	if err != nil {
		t.Fatal(err)
	}
	if got := importStatuses(rs); got != "a@example.com:rejected,b@example.com:rejected,#3:rejected,"+plus+":updated" {
		t.Fatalf("results %s %+v", got, rs)
	}
	if !strings.Contains(rs[0].Error, "ws-team") || !strings.Contains(rs[2].Error, "doesn't say") {
		t.Fatalf("reasons %q %q", rs[0].Error, rs[2].Error)
	}
	if got, other, d := plusSaw(), teamSaw(), dialed(); len(got) != 1 || len(other) != 0 || len(d) != 0 {
		t.Fatalf("asked through the Plus proxy %q, the Team one %q, direct %q", got, other, d)
	}
	if codexRefreshOf(t, "ws-plus") != "n-a@ws-plus" || codexRefreshOf(t, "ws-team") != "r-a@ws-team" || len(savedByWorkspace(t, "ws-b")) != 0 {
		t.Fatal("not only the target was updated")
	}

	// a target magpie has no account for: nothing is added
	rs, err = ImportLoginsWith(context.Background(), "codex", []string{codexAuthFile("b@example.com", "ws-b", "r-b@ws-b#1")},
		ImportOptions{Target: &ImportTarget{Email: "b@example.com", Workspace: "ws-b"}})
	if err != nil || importStatuses(rs) != "b@example.com:rejected" || !strings.Contains(rs[0].Error, "no ChatGPT account") {
		t.Fatalf("%+v %v", rs, err)
	}
	if len(savedByWorkspace(t, "ws-b")) != 0 || len(plusSaw()) != 1 {
		t.Fatal("an account magpie didn't have was added, or ChatGPT asked")
	}

	for _, bad := range []ImportTarget{{Email: "a@example.com"}, {Workspace: "ws-plus"}} {
		if _, err := ImportLoginsWith(context.Background(), "codex", files[3:], ImportOptions{Target: &bad}); err == nil {
			t.Fatalf("target %+v taken", bad)
		}
	}
}

// What ChatGPT says the renewed sign-in is decides, over what the file
// said: a file claiming the target whose refresh token is another
// account's is rejected and kept nowhere.
func TestImportTargetCheckedAfterTheRefresh(t *testing.T) {
	plus, _, plusSaw, _, _ := codexImportSetup(t)
	f := codexAuthFile("a@example.com", "ws-plus", "r-a@ws-other#1")
	rs, err := ImportLoginsWith(context.Background(), "codex", []string{f}, ImportOptions{Target: &ImportTarget{Email: "a@example.com", Workspace: "ws-plus"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 1 || rs[0].Status != "rejected" || !strings.Contains(rs[0].Error, "ws-other") || len(plusSaw()) != 1 {
		t.Fatalf("%+v", rs)
	}
	if codexRefreshOf(t, "ws-plus") != "r-a@ws-plus" || len(savedByWorkspace(t, "ws-other")) != 0 {
		t.Fatalf("kept the sign-in that isn't %s", plus)
	}
}

// An import's own proxy is the one its refresh goes through, over the
// account's, and is kept nowhere: not as the account's, the
// subscription's or the global proxy.
func TestImportProxyIsThisImportsOnly(t *testing.T) {
	plus, team, plusSaw, teamSaw, dialed := codexImportSetup(t)
	mine, mineSaw := codexRefreshProxy(t)
	before := settings.Load().Proxy
	p := " " + mine.URL + " "
	rs, err := ImportLoginsWith(context.Background(), "codex", []string{codexAuthFile("a@example.com", "ws-plus", "r-a@ws-plus#2")}, ImportOptions{Proxy: &p})
	if err != nil || importStatuses(rs) != plus+":updated" {
		t.Fatalf("%+v %v", rs, err)
	}
	if got, a, b, d := mineSaw(), plusSaw(), teamSaw(), dialed(); len(got) != 1 || len(a)+len(b)+len(d) != 0 {
		t.Fatalf("this import's proxy saw %q; the account's %q, the other's %q, direct %q", got, a, b, d)
	}
	if ps, _ := storedPicks("codex"); ps.Proxy != "" || len(ps.AccountProxies) != 2 || strings.Contains(ps.AccountProxies[accountKey(plus)]+ps.AccountProxies[accountKey(team)], mine.URL) {
		t.Fatalf("the import's proxy was kept: %+v", ps)
	}
	if settings.Load().Proxy != before {
		t.Fatal("the global proxy changed")
	}
	bad := "ftp://nowhere"
	if _, err := ImportLoginsWith(context.Background(), "codex", []string{codexAuthFile("a@example.com", "ws-plus", "r-a@ws-plus#3")}, ImportOptions{Proxy: &bad}); err == nil || len(mineSaw()) != 1 {
		t.Fatalf("a proxy magpie can't use was taken: %v", err)
	}
}

// A Claude target is the account's email and organization: of cswap's
// two accounts only the Team seat's is let through.
func TestImportTargetClaude(t *testing.T) {
	claudeHome(t)
	b, err := os.ReadFile("testdata/cswap_0.29.0_export.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ImportLogins(context.Background(), "claude", []string{string(b)}); err != nil {
		t.Fatal(err)
	}
	rs, err := ImportLoginsWith(context.Background(), "claude", []string{string(b)}, ImportOptions{Target: &ImportTarget{Email: "team@x.com", Workspace: "org-acme"}})
	if err != nil || importStatuses(rs) != "max@x.com:rejected,team@x.com:exists" {
		t.Fatalf("%+v %v", rs, err)
	}
}
