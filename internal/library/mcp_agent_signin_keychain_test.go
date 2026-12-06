package library

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// fakeKeychain stands in for this computer's keychain: Claude Code's item
// holds claude (its data as security -w prints it), Codex's keyring has
// the accounts in codex; reads counts every look, a read of the secret
// marked as such.
type fakeKeychain struct {
	claude []byte
	codex  []string
	denied bool
	reads  []string
}

func (k *fakeKeychain) use(t *testing.T) {
	t.Helper()
	here, secret, has := keychainHere, keychainSecret, keychainHas
	keychainHere = true
	keychainSecret = func(_ context.Context, service string) ([]byte, error) {
		k.reads = append(k.reads, "secret "+service)
		if k.denied {
			return nil, errors.New("exit status 128")
		}
		if service != provider.ClaudeKeychainService() {
			return nil, nil
		}
		return keychainData(k.claude), nil
	}
	keychainHas = func(_ context.Context, service, account string) (bool, error) {
		k.reads = append(k.reads, "has "+service+" "+account)
		return service == codexKeyringService && slices.Contains(k.codex, account), nil
	}
	looked.Lock()
	looked.m = map[string][]string{}
	looked.Unlock()
	t.Cleanup(func() {
		keychainHere, keychainSecret, keychainHas = here, secret, has
		looked.Lock()
		looked.m = map[string][]string{}
		looked.Unlock()
	})
}

// codex-rs's compute_store_key for figma at Figma's address, worked out
// apart from magpie's code (Python's json.dumps with no spaces, sha256):
// {"type":"http","url":"https://mcp.figma.com/mcp","headers":{}} in the
// order the codex binary keeps (serde_json's preserve_order), and the
// sorted order of a build without it.
func TestCodexStoreKeysAreCodexs(t *testing.T) {
	got := codexStoreKeys("figma", "https://mcp.figma.com/mcp")
	want := []string{"figma|d39d3b6252bc1ac5", "figma|7759797c4322444e"}
	if !slices.Equal(got, want) {
		t.Fatalf("codex's keyring accounts for figma: got %v, want %v", got, want)
	}
}

// qingnianxiaozhe on X: Figma's MCP server, kept out of the router
// ("不经过路由") and signed in to in Claude Code, Codex and agy
// themselves, said "needs sign-in" in the Library. Each agent given a
// direct server connects to it and signs in itself; magpie's check has no
// sign-in of its own, so the server's 401 to it says nothing of them. The
// check says so (Why own) rather than that the server needs a sign-in;
// on a click it looks for the agents' sign-ins in the keychain too, where
// a Mac's Claude Code and Codex keep them, and never before one. A server
// the agents reach through the router still needs magpie's sign-in.
func TestDirectServerSignedInByTheAgents(t *testing.T) {
	h := sandbox(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	checked.Lock()
	checked.m = map[string]checkedServer{}
	checked.Unlock()
	write(t, filepath.Join(h, ".claude", "settings.json"), "{}\n")
	write(t, filepath.Join(h, ".codex", "config.toml"), "model = \"gpt-5.5\"\n")
	k := &fakeKeychain{}
	k.use(t)

	// Figma: asks every client without a token to sign in
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="http://`+r.Host+`/.well-known/oauth-protected-resource"`)
		w.WriteHeader(401)
	}))
	t.Cleanup(srv.Close)
	url := srv.URL + "/mcp"
	ok(t)(SetMCPHub(true))
	ok(t)(SaveServer("", Server{Name: "figma", Transport: "http", URL: url, Hub: HubDirect, Agents: []string{"claude", "codex"}}))
	ok(t)(SaveServer("", Server{Name: "linear", Transport: "http", URL: url + "/linear", Agents: []string{"claude", "codex"}}))

	check := func(look bool, names ...string) map[string]ServerHealth {
		t.Helper()
		var got map[string]ServerHealth
		var err error
		if look {
			got, err = CheckServersLooking(context.Background(), names)
		} else {
			got, err = CheckServers(context.Background(), names, true)
		}
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	got := check(false)
	if f := got["figma"]; f.State != "auth" || !f.OAuth || f.Why != "own" || !f.CanLook || f.Looked || len(f.AgentSignIn) != 0 {
		t.Fatalf("a direct server the agents sign in to themselves: %+v", f)
	}
	// through the router, the agents use magpie's sign-in: it needs one
	if l := got["linear"]; l.State != "auth" || l.Why == "own" || l.CanLook {
		t.Fatalf("a server through the router: %+v", l)
	}
	if len(k.reads) != 0 {
		t.Fatalf("the keychain was read without a click: %v", k.reads)
	}

	// the router off: every server is the agents' own
	ok(t)(SetMCPHub(false))
	if l := check(false, "linear")["linear"]; l.Why != "own" {
		t.Fatalf("router off, the agents connect themselves: %+v", l)
	}
	ok(t)(SetMCPHub(true))

	// a click looks, and finds nothing: said so
	f := check(true, "figma")["figma"]
	if f.Why != "own" || !f.Looked || len(f.AgentSignIn) != 0 {
		t.Fatalf("looked and found nothing: %+v", f)
	}
	if len(k.reads) == 0 {
		t.Fatal("the click didn't look in the keychain")
	}

	// Claude Code's item, as hex the way security prints a long one, and
	// Codex's keyring entry for figma at this address
	k.claude = []byte(hex.EncodeToString([]byte(claudeOwnSignIn("figma", url))))
	k.codex = codexStoreKeys("figma", url)[:1]
	k.reads = nil
	f = check(true, "figma")["figma"]
	if f.Why != "own" || !f.Looked || !slices.Equal(f.AgentSignIn, []string{"claude", "codex"}) {
		t.Fatalf("signed in in Claude Code and Codex, the look says %+v", f)
	}
	if !slices.Contains(k.reads, "secret "+provider.ClaudeKeychainService()) {
		t.Fatalf("Claude Code's item wasn't read: %v", k.reads)
	}

	// what the look found stays for the session: the page opened again
	// doesn't lose it, nor look again
	k.reads = nil
	again, err := CheckServers(context.Background(), []string{"figma"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if f := again["figma"]; !f.Looked || !slices.Equal(f.AgentSignIn, []string{"claude", "codex"}) || len(k.reads) != 0 {
		t.Fatalf("the page opened again: %+v, reads %v", f, k.reads)
	}

	// a keychain that couldn't be read (its prompt turned down) is no look
	looked.Lock()
	looked.m = map[string][]string{}
	looked.Unlock()
	k.denied = true
	if f := check(true, "figma")["figma"]; f.Looked || len(f.AgentSignIn) != 0 {
		t.Fatalf("a turned-down keychain said nothing was there: %+v", f)
	}
}

// A server magpie is signed in to is relayed to the agents through
// magpie's address even when kept out of the router (through), so it isn't
// the agents' own; nor is a command.
func TestOwnSignInNotWhenMagpieRelays(t *testing.T) {
	sandbox(t)
	s := &Server{Name: "figma", Transport: "http", URL: "https://mcp.figma.com/mcp", Hub: HubDirect, Agents: []string{"claude"}}
	ok(t)(SaveServer("", *s))
	if !ownSignIn(s) {
		t.Fatal("direct, magpie not signed in: the agents' own")
	}
	write(t, filepath.Join(settings.Dir(), "mcp-signins.json"), `{"figma":{"url":"https://mcp.figma.com/mcp","access":"tok","at":1}}`)
	if !mcpauth.SignedIn(s.Name, s.URL) {
		t.Fatal("the fixture isn't magpie's sign-in")
	}
	if ownSignIn(s) {
		t.Fatal("magpie signed in relays it: not the agents' own")
	}
	if ownSignIn(&Server{Name: "cmd", Transport: "stdio", Command: "x"}) {
		t.Fatal("a command has no sign-in")
	}
}
