package cli

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// socket= sends a Responses provider's turns over the Responses WebSocket
// (#5781, matrix0487 on Discord): auto, on, or off for HTTP alone. One
// without a Responses URL, or a subscription other than ChatGPT, takes none
func TestProviderSetSocket(t *testing.T) {
	p := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Responses: "https://relay.example/v1"}
	for _, c := range []struct{ v, want string }{{"auto", "auto"}, {"on", "on"}, {"off", "off"}, {"AUTO", "auto"}, {"default", ""}} {
		if err := applyPairs(&p, []string{"socket=" + c.v}); err != nil || p.Socket != c.want {
			t.Fatalf("socket=%s: %v, got %q", c.v, err, p.Socket)
		}
	}
	p.Socket = "auto"
	if err := applyPairs(&p, []string{"socket=sometimes"}); err == nil || p.Socket != "auto" {
		t.Fatalf("socket=sometimes taken: %v, %q", err, p.Socket)
	}
	chat := provider.Provider{ID: "chat", Name: "Chat", Key: "k", Chat: "https://relay.example/v1"}
	if err := applyPairs(&chat, []string{"socket=auto"}); err == nil {
		t.Fatal("a provider without a Responses URL took socket=auto")
	}
	if err := applyPairs(&chat, []string{"socket=off"}); err != nil {
		t.Fatalf("socket=off refused: %v", err)
	}
	a := provider.Provider{ID: "claude", Name: "Claude", Account: &provider.Account{Agent: "claude"}, Responses: "https://x/v1"}
	if err := applyPairs(&a, []string{"socket=on"}); err == nil {
		t.Fatal("an account took socket=on")
	}
}

// #9074: the CLI keeps ChatGPT's socket= in providers.json, the gateway
// takes it for a turn to the Codex backend, and a provider with no socket
// is refused a mode that would turn one on before anything is saved (off
// stays allowed for every provider, as it turns nothing on)
func TestProviderSetCodexSocketEntry(t *testing.T) {
	groupsHome(t)
	dir := filepath.Join(os.Getenv("HOME"), ".codex")
	t.Setenv("CODEX_HOME", dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"auth_mode":"chatgpt","tokens":{"access_token":"socket-test","account_id":"acct-socket"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		value, want  string
		socket, shun bool
	}{{"off", "off", false, false}, {"auto", "auto", true, true}, {"on", "on", true, false}, {"default", "", true, true}} {
		out, err := runOut(t, "provider", "set", "codex", "socket="+c.value)
		if err != nil {
			t.Errorf("socket=%s: %v (%s)", c.value, err, out)
			continue
		}
		p, err := provider.Find("codex")
		if err != nil || p.Socket != c.want {
			t.Errorf("socket=%s was not kept after reload: %+v %v", c.value, p, err)
		}
		req, err := http.NewRequestWithContext(p.Via(context.Background()), "POST", provider.CodexBase+"/responses", nil)
		if err != nil {
			t.Fatal(err)
		}
		if socket, shun := provider.SocketTurn(req); socket != c.socket || shun != c.shun {
			t.Errorf("socket=%s: transport %v, shun %v, want %v and %v", c.value, socket, shun, c.socket, c.shun)
		}
		if provider.SocketRelay(req) {
			t.Errorf("socket=%s: ChatGPT was treated as a relay", c.value)
		}
		b, err := os.ReadFile(provider.Path())
		if err != nil || c.want != "" && !strings.Contains(string(b), `"socket": "`+c.want+`"`) || c.want == "" && strings.Contains(string(b), `"socket"`) {
			t.Errorf("socket=%s not saved to providers.json: %s %v", c.value, b, err)
		}
	}
	before, err := os.ReadFile(provider.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"auto", "on", "sometimes"} {
		out, err := runOut(t, "provider", "set", "a", "socket="+value)
		if err == nil || strings.Contains(out, "saved") {
			t.Errorf("unsupported socket=%s reported success: %s %v", value, out, err)
		}
	}
	after, err := os.ReadFile(provider.Path())
	if err != nil || string(before) != string(after) {
		t.Fatalf("a rejected socket choice changed providers.json: %v", err)
	}
}
