package agent

import (
	"path/filepath"
	"testing"
)

// An agent that spells a model provider/model, magpie's as magpie/<ref>:
// one of its own providers named as one of magpie's (its own relay, and
// magpie's relay) is its own model, not magpie's. The row isn't connected
// on it, and Disconnect from magpie puts it back and is done, rather than
// leaving the row connected on the model it went back to (#835, OpenHanako's
// own deepseek/deepseek-v4-pro).
func TestOwnProviderNamedAsMagpies(t *testing.T) {
	ids := []string{"agy", "opencode", "openchamber", "mimocode", "deveco", "pi", "aside", "omo", "prime-agent", "mu", "feynman", "goose", "zed", "vscode",
		"crush", "dsh", "ds-bot", "commandcode", "fx", "omp", "hermes", "morph", "kimi", "empryo", "oi", "nanobot", "miniq", "paimon", "craft-agents", "minimax-code", "droid",
		"qoder", "qoder-cn", "grok", "kigi", "atomcode", "cline", "snow", "qwenpaw", "open-code-review"}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			if id == "aside" {
				asideHome(t)
			} else if home := syncHome(t); id == "qwenpaw" {
				qwenpawFixture(t, home)
			}
			a, err := Find(id)
			if err != nil {
				t.Fatal(err)
			}
			f := &a.Fields[0]
			if id == "miniq" {
				// a provider of the user's own, for its own model to be on
				hanakoWrite(t, a.Path, `{"provider":{"baseUrl":"https://relay.example/v1","apiKey":"sk-own","model":"glm-4.5","apiProtocol":"auto"}}`, 0o600)
			}
			if id == "craft-agents" {
				// Craft's own config, with a connection of the user's
				hanakoWrite(t, a.Path, craftUser, 0o644)
			}
			if id == "open-code-review" {
				// a custom provider of the user's own, for its own model
				// to be on
				hanakoWrite(t, a.Path, `{"custom_providers":{"relay":{"protocol":"openai","url":"https://relay.example/v1","api_key":"sk-own"}}}`, 0o600)
			}
			if id == "cline" {
				// a model of OpenRouter's, the provider Cline is on
				hanakoWrite(t, a.Path, `{"version":1,"modes":{},"providers":{},"lastUsedProvider":"openrouter"}`, 0o600)
			}
			if err := f.Set("relay/glm-4.6"); err != nil {
				t.Fatal(err)
			}
			if v := f.Get(); v != "relay/glm-4.6" {
				t.Fatalf("own model reads %q", v)
			}
			if a.Wired() {
				t.Fatal("its own relay/glm-4.6 reads as magpie's")
			}
			if err := a.Connect(); err != nil {
				t.Fatal(err)
			}
			if !a.Wired() {
				t.Fatalf("not connected after Connect: %v", a.Values())
			}
			if err := a.Disconnect(); err != nil {
				t.Fatal(err)
			}
			if a.Wired() {
				t.Fatalf("still connected after Disconnect: %v", a.Values())
			}
			if v := f.Get(); v != "relay/glm-4.6" {
				t.Errorf("Disconnect left %q, not its own relay/glm-4.6", v)
			}
		})
	}
}

// OpenCode's own provider that sends to magpie's gateway is magpie's all
// the same (openCodeRef names a model there by it), once magpie set
// OpenCode up: before that, it is a provider the user wrote by hand and
// theirs (handWired, JFunfunfun on X).
func TestOpenCodeGatewayProviderIsMagpies(t *testing.T) {
	syncHome(t)
	a, err := Find("opencode")
	if err != nil {
		t.Fatal(err)
	}
	hanakoWrite(t, a.Path, `{"provider":{"relay":{"options":{"baseURL":"`+gatewayV1()+`"},"models":{"relay/glm-4.6":{}}}},"model":"relay/relay/glm-4.6"}`, 0o644)
	if a.Wired() {
		t.Fatalf("its own provider at the gateway, written by hand, reads as connected: %v", a.Values())
	}
	// as magpie opencode relay/glm-4.6 sets it (9b1641a49)
	if err := a.Apply("model", "relay/relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	if !a.Wired() {
		t.Fatalf("a model through its own provider at the gateway isn't magpie's: %v (%s)", a.Values(), filepath.Base(a.Path))
	}
	hanakoWrite(t, a.Path, `{"provider":{"relay":{"options":{"baseURL":"https://x/v1"},"models":{"glm-4.6":{}}}},"model":"relay/glm-4.6"}`, 0o644)
	if a.Wired() {
		t.Fatalf("its own relay elsewhere reads as magpie's: %v", a.Values())
	}
}
