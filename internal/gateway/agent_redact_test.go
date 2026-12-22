package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// rgb_cn on X: each agent says whether Settings › Privacy & Security's
// masking applies to its requests, as a gateway key does: always, never,
// or as the settings say. An agent on this computer sends no key, so it
// is told apart as usage counts it (its token, magpie-<agent>).
func TestAgentRedactSetting(t *testing.T) {
	_, seen, _ := maskOnceSetup(t) // masking on, the word "acmecorp"
	for agent, mode := range map[string]string{"pi": "off", "codex": "on"} {
		if err := access.SetAgentRedact(agent, mode); err != nil {
			t.Fatal(err)
		}
	}
	s := New()
	send := func(agent, model, text string) string {
		t.Helper()
		body := `{"model":"` + model + `","messages":[{"role":"user","content":"` + text + `"}]}`
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:1234"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+TokenFor(agent))
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", agent, rec.Code, rec.Body.String())
		}
		got, _ := seen()
		return got
	}
	// the settings mask the word: never sends it as written, always and
	// an agent that sets nothing (or one magpie doesn't know) mask it
	for _, c := range []struct {
		agent  string
		masked bool
	}{{"pi", false}, {"codex", true}, {"opencode", true}, {"no-such-agent", true}} {
		if got := send(c.agent, "fake/m1", "a note about acmecorp"); strings.Contains(got, "acmecorp") == c.masked {
			t.Errorf("settings on, agent %s: the vendor was sent %s", c.agent, got)
		}
	}

	// the settings mask nothing: always masks personal data by the
	// defaults, the others send as written
	if err := settings.Edit(func(s *settings.Settings) error { s.Redact, s.RedactWords = false, nil; return nil }); err != nil {
		t.Fatal(err)
	}
	const mail = "jo@quill.dev"
	for _, c := range []struct {
		agent  string
		masked bool
	}{{"pi", false}, {"codex", true}, {"opencode", false}} {
		if got := send(c.agent, "fake/m1", "write to "+mail); strings.Contains(got, mail) == c.masked {
			t.Errorf("settings off, agent %s: the vendor was sent %s", c.agent, got)
		}
	}

	// a provider set to send requests unmasked still does, for an agent
	// set to always mask too
	p, err := provider.Find("fake")
	if err != nil {
		t.Fatal(err)
	}
	p.Unredacted = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if got := send("codex", "fake/m1", "write to "+mail); !strings.Contains(got, mail) {
		t.Errorf("an unmasked provider was sent the masked request of an agent set to always: %s", got)
	}
}

// The order a request's masking is settled in (access.RedactFor) at the
// one place every route passes (agentHeld): a key's or an agent's on
// masks, a key's off sends as written, and an agent's off holds only for
// this computer's own requests, so a request from another device that
// says it is that agent masks as its key or the settings say.
func TestAgentRedactOrder(t *testing.T) {
	fresh(t)
	for agent, mode := range map[string]string{"pi": "off", "codex": "on"} {
		if err := access.SetAgentRedact(agent, mode); err != nil {
			t.Fatal(err)
		}
	}
	redactOf := func(agent, addr string, who access.Identity, header ...string) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
		r.RemoteAddr = addr
		r.Header.Set("Authorization", "Bearer "+TokenFor(agent))
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		r = r.WithContext(access.WithIdentity(r.Context(), who))
		var got string
		agentHeld(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = access.Caller(r.Context()).Redact
		})).ServeHTTP(httptest.NewRecorder(), r)
		return got
	}
	const here, lan = "127.0.0.1:1234", "192.168.7.20:1234"
	none, shared := access.Identity{}, access.Identity{KeyID: "d", Default: true}
	for _, c := range []struct {
		name, agent, addr string
		who               access.Identity
		header            []string
		want              string
	}{
		{"never, no key", "pi", here, none, nil, "off"},
		{"never, magpie's own sharing key", "pi", here, shared, nil, "off"},
		{"never, from another device", "pi", lan, shared, nil, ""},
		{"never, forwarded", "pi", here, none, []string{"X-Forwarded-For", "203.0.113.9"}, ""},
		{"never, a key the user made", "pi", here, access.Identity{KeyID: "k"}, nil, ""},
		{"never, a key set on", "pi", here, access.Identity{KeyID: "k", Redact: "on"}, nil, "on"},
		{"always, no key", "codex", here, none, nil, "on"},
		{"always, from another device", "codex", lan, access.Identity{KeyID: "k"}, nil, "on"},
		{"always, a key set off", "codex", here, access.Identity{KeyID: "k", Redact: "off"}, nil, "on"},
		{"as the settings, a key set off", "opencode", here, access.Identity{KeyID: "k", Redact: "off"}, nil, "off"},
		{"as the settings, no key", "opencode", here, none, nil, ""},
		{"an unknown agent", "no-such-agent", here, none, nil, ""},
	} {
		if got := redactOf(c.agent, c.addr, c.who, c.header...); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// passed on by another magpie: its agent's never is that magpie's to
	// say, not this one's
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	r.RemoteAddr = here
	r = r.WithContext(context.WithValue(r.Context(), callerCtx{}, caller{agent: "pi", via: "office"}))
	var got string
	agentHeld(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = access.Caller(r.Context()).Redact
	})).ServeHTTP(httptest.NewRecorder(), r)
	if got != "" {
		t.Errorf("another magpie's request for pi: %q", got)
	}
}

// An agent's setting reaches magpie's own asks made while serving its
// request: a web search's query (maskedQuery, the search MCP tool's too)
// and what a routing group's decision model is told (askWaited).
func TestAgentRedactReachesOwnAsks(t *testing.T) {
	s, a, _, _ := jevved(t, "", provider.Rule{Use: "b/big", Intent: "debugging"})
	if err := access.SetAgentRedact("codex", "on"); err != nil {
		t.Fatal(err)
	}
	if err := access.SetAgentRedact("pi", "off"); err != nil {
		t.Fatal(err)
	}
	const mail = "jo@quill.dev"
	// the settings mask nothing: codex's always masks
	if err := settings.Edit(func(s *settings.Settings) error {
		s.Redact, s.RedactPersonal, s.RedactWords = false, false, nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if q, err := maskedQuery(heldCtx(t, "codex"), "mail "+mail, nil); err != nil || strings.Contains(q, mail) {
		t.Errorf("codex's search: %q %v", q, err)
	}
	s.askWaited(heldCtx(t, "codex"))(access.Identity{}, "a/small", []string{"debugging", "chat"}, before{}, false, "write to "+mail)
	a.mu.Lock()
	told := a.last
	a.mu.Unlock()
	if !strings.Contains(told, "write to") || strings.Contains(told, mail) {
		t.Errorf("codex's decision model was told %q", told)
	}
	// the settings mask the word: pi's never sends it as written
	if err := settings.Edit(func(s *settings.Settings) error { s.Redact, s.RedactWords = true, []string{"acmecorp"}; return nil }); err != nil {
		t.Fatal(err)
	}
	if q, err := maskedQuery(heldCtx(t, "pi"), "news about acmecorp", nil); err != nil || !strings.Contains(q, "acmecorp") {
		t.Errorf("pi's search: %q %v", q, err)
	}
	if q, err := maskedQuery(heldCtx(t, "opencode"), "news about acmecorp", nil); err != nil || strings.Contains(q, "acmecorp") {
		t.Errorf("opencode's search: %q %v", q, err)
	}
	// masking turned off as a whole (hgk0x on X): an agent that follows
	// Settings sends the word as written; one held to masking still masks
	// it, as the choices under the switch say
	if err := settings.Edit(func(s *settings.Settings) error { s.MaskingOff = true; return nil }); err != nil {
		t.Fatal(err)
	}
	if q, err := maskedQuery(heldCtx(t, "opencode"), "news about acmecorp", nil); err != nil || !strings.Contains(q, "acmecorp") {
		t.Errorf("opencode's search with masking off: %q %v", q, err)
	}
	if q, err := maskedQuery(heldCtx(t, "codex"), "news about acmecorp", nil); err != nil || strings.Contains(q, "acmecorp") {
		t.Errorf("codex's search with masking off: %q %v", q, err)
	}
}

// A settings file that can't be read says nothing of an agent's masking:
// the agent masks as Settings says, never as its off.
func TestAgentRedactUnreadSettings(t *testing.T) {
	fresh(t)
	if err := access.SetAgentRedact("pi", "off"); err != nil {
		t.Fatal(err)
	}
	if got := access.AgentRedact("pi"); got != access.RedactOff {
		t.Fatalf("set: %q", got)
	}
	if err := os.WriteFile(settings.Path(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := access.AgentRedact("pi"); got != "" {
		t.Errorf("unread settings: %q, want as Settings says", got)
	}
	if got := heldCtx(t, "pi"); access.Caller(got).Redact != "" {
		t.Errorf("unread settings: the request is sent %q", access.Caller(got).Redact)
	}
	if err := access.SetAgentRedact("pi", "on"); err == nil {
		t.Error("a setting was written over a settings file that can't be read")
	}
}
