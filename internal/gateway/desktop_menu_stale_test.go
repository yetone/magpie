package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// fishstar on Discord: Claude Desktop's menu (the inferenceModels magpie
// wrote into its profile) still listed models the gateway no longer
// served, and picking one, "GPT-6 (Astra)", was answered with a 200 by
// MiniMax-M3.1-Flash: the alias named no model now, so desktopMoveTo took
// it for one magpie doesn't serve and put it on the model the last
// Desktop turn had run on (movedGone), seen only on the Routing page. A
// model the user picked from magpie's list is refused, with why and what
// to do, and the list magpie wrote is brought up to date; only a Claude
// id Desktop or Claude Code names on its own still goes to the session's
// model.
func TestDesktopMenuStaleRefused(t *testing.T) {
	f := &fake{reply: sse(
		`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":1,"output_tokens":0}}}`,
		`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)}
	up := setup(t, provider.Anthropic, f)
	outOfCatalog(t, up.URL)
	checked := make(chan struct{}, 16)
	DesktopListCheck = func() { checked <- struct{}{} }
	desktopListEvery = 0
	t.Cleanup(func() { DesktopListCheck, desktopListEvery = nil, 10*time.Second })

	h := New().Handler()
	send := func(model string) (int, string) {
		t.Helper()
		f.got = nil
		body := `{"model":"` + model + `","max_tokens":32000,"stream":true,"tools":[{"name":"Bash","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"hi"}]}`
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
		req.Header.Set("x-api-key", Token+"-claude-desktop")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}

	// the model the last Desktop turn ran on
	if code, body := send("other/some-model"); code != 200 {
		t.Fatalf("the session's turn: %d %s", code, body)
	}
	for _, asked := range []string{
		desktopEffortAlias + aliasNumber("astra/gpt-6"),               // a reasoning model's
		desktopAlias + aliasNumber("astra/gpt-6"),                     // any other model's
		desktopClaudeAlias("gone/claude-opus-4-8", "claude-opus-4-8"), // a Claude model's, picked for no tier
	} {
		for len(checked) > 0 {
			<-checked
		}
		code, body := send(asked)
		if code != 404 || f.got != nil {
			t.Errorf("%s: %d, sent upstream as %q; want a 404 sent nowhere", asked, code, modelOf(f.got))
			continue
		}
		if !strings.Contains(body, asked) || !strings.Contains(body, "Quit and reopen Claude Desktop") {
			t.Errorf("%s: the refusal says %s", asked, body)
		}
		select {
		case <-checked:
		case <-time.After(10 * time.Second):
			t.Errorf("%s: Desktop's list wasn't brought up to date", asked)
		}
	}

	// a provider/model id the gateway no longer serves: refused as for any
	// agent, not put on the session's model either
	if code, body := send("removed/some-model"); code != 404 || f.got != nil || !strings.Contains(body, "removed/some-model") {
		t.Errorf("removed/some-model: %d %s", code, body)
	}

	// Claude Code's own id of a Claude model, which the user never picked:
	// still the session's model, as before
	if code, body := send("claude-haiku-4-5-20251001"); code != 200 || modelOf(f.got) != "some-model" {
		t.Errorf("claude-haiku-4-5-20251001: %d, sent as %q: %s", code, modelOf(f.got), body)
	}
}

// Claude Science's picker lists magpie's models by claude-magpie-<number>:
// one that names no model now is refused too, while a Claude id of its
// own (its default before a pick, its small tasks') still goes to the
// model its last turn was on.
func TestScienceMenuStaleNotMoved(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	outOfCatalog(t, "http://127.0.0.1:1")
	turn := []byte(`{"max_tokens":32000,"tools":[{"name":"Bash"}],"messages":[{"role":"user","content":"hi"}]}`)
	if got := scienceTurn("other/some-model", turn); got != "other/some-model" {
		t.Fatalf("a turn: %q", got)
	}
	stale := scienceAlias + aliasNumber("astra/gpt-6")
	if got := scienceTurn(unprefixed(stale), turn); got != stale {
		t.Errorf("%s went to %q, want it as asked", stale, got)
	}
	if got := scienceTurn("claude-haiku-4-5", turn); got != "other/some-model" {
		t.Errorf("claude-haiku-4-5 went to %q, want the last turn's model", got)
	}
}
