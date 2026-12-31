package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// googleInput400 is Google refusing a picture through the Antigravity (agy
// TUI) plugin, as #12080's log has it.
const googleInput400 = `{"error":{"message":"agy-tui: A response attempt was blocked by content safety filters: The model could not generate output because the input image violates Google's [Generative AI Prohibited Use policy](https://policies.google.com/terms/generative-ai/use-policy).","type":"content_filter","code":400}}`

// googleOutput400 is the same plugin's when the filter stopped the reply:
// nothing of what the request holds.
const googleOutput400 = `{"error":{"message":"agy-tui: A response attempt was blocked by content safety filters: no.","type":"content_filter","code":400}}`

func geminiOn(t *testing.T, id string, s *scripted, models ...string) {
	t.Helper()
	up := httptest.NewServer(s)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k", Models: models, Anthropic: up.URL}); err != nil {
		t.Fatal(err)
	}
}

func inputRefuser(body string) *scripted {
	return &scripted{replies: []reply{{400, "application/json", body}}}
}

func answering() *scripted {
	return &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
}

const groupAsk = `{"model":"group/g","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`

// A picture Google's policy refuses is refused by every account and every
// Gemini model: a group of them stops at the first one, where it asked all
// twelve one after the other, for 158 to 226 seconds (#12080).
func TestGoogleInputRefusalStopsAGeminiGroup(t *testing.T) {
	for _, c := range []struct{ name, path, ask string }{
		{"anthropic", "/v1/messages", groupAsk},
		{"chat", "/v1/chat/completions", groupAsk},
		{"responses", "/v1/responses", codexAsk},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			a, b, d := inputRefuser(googleInput400), answering(), answering()
			geminiOn(t, "a", a, "gemini-3.5-pro")
			geminiOn(t, "b", b, "gemini-3.5-pro")
			geminiOn(t, "d", d, "google/gemini-3.5-flash")
			refusalGroup(t, "a/gemini-3.5-pro", "b/gemini-3.5-pro", "d/google/gemini-3.5-flash")
			s := New()
			code, body := sendTo(s, c.path, c.ask)
			if code != 400 || !strings.Contains(body, "input image violates Google's") {
				t.Fatalf("status %d: %s", code, body)
			}
			if a.n != 1 || b.n != 0 || d.n != 0 {
				t.Fatalf("asked a %d, b %d, d %d times, want 1, 0, 0", a.n, b.n, d.n)
			}
			if r := lastRoute(s); len(r.Tries) != 1 || r.Tries[0].Fail != failRefused || r.Tries[0].Rest != nil {
				t.Fatalf("tries: %+v", r.Tries)
			}
		})
	}
}

// Another vendor's model may well take the picture: it is asked, past the
// Gemini members between, the Claude and GPT models of the very provider
// that refused included.
func TestGoogleInputRefusalAsksOtherVendors(t *testing.T) {
	for _, other := range []string{"claude-opus-5-5", "gpt-5.5"} {
		t.Run(other, func(t *testing.T) {
			fresh(t)
			a, b := &scripted{replies: []reply{{400, "application/json", googleInput400}, {200, "text/event-stream", anthropicAnswer}}}, answering()
			geminiOn(t, "a", a, "gemini-3.5-pro", other)
			geminiOn(t, "b", b, "gemini-3.5-pro")
			refusalGroup(t, "a/gemini-3.5-pro", "b/gemini-3.5-pro", "a/"+other)
			s := New()
			if code, body := sendTo(s, "/v1/messages", groupAsk); code != 200 || !strings.Contains(body, "from b") {
				t.Fatalf("status %d: %s", code, body)
			}
			if a.n != 2 || b.n != 0 {
				t.Fatalf("asked a %d and b %d times, want 2 and 0", a.n, b.n)
			}
		})
	}
}

// A group in the group stops with it: its other Gemini members are passed
// over too, and the group above goes on to its own next vendor.
func TestGoogleInputRefusalInAGroupOfTheGroup(t *testing.T) {
	fresh(t)
	a, b, c, d := inputRefuser(googleInput400), answering(), answering(), answering()
	geminiOn(t, "a", a, "gemini-3.5-pro")
	geminiOn(t, "b", b, "gemini-3.5-pro")
	geminiOn(t, "c", c, "gemini-3.5-flash")
	geminiOn(t, "d", d, "claude-opus-5-5")
	if err := provider.SaveGroup(provider.Group{Name: "Google", Members: []string{"a/gemini-3.5-pro", "b/gemini-3.5-pro"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	refusalGroup(t, "group/google", "c/gemini-3.5-flash", "d/claude-opus-5-5")
	s := New()
	if code, body := sendTo(s, "/v1/messages", groupAsk); code != 200 || !strings.Contains(body, "from b") {
		t.Fatalf("status %d: %s", code, body)
	}
	if a.n != 1 || b.n != 0 || c.n != 0 || d.n != 1 {
		t.Fatalf("asked a %d, b %d, c %d and d %d times, want 1, 0, 0 and 1", a.n, b.n, c.n, d.n)
	}
}

// A model whose name upstream isn't Gemini's isn't Google's, and one named
// otherwise in magpie that asks Gemini upstream is.
func TestGoogleInputRefusalReadsTheUpstreamName(t *testing.T) {
	wires := map[string]string{"a/fast": "gemini-3.5-flash", "a/gemini-like": "qwen4-max"}
	for model, want := range map[string]bool{"fast": true, "gemini-like": false, "gemini-3.5-pro": true, "glm-5": false} {
		if got := isGeminiCandidate(&candidate{p: provider.Provider{ID: "a"}, model: model}, wires); got != want {
			t.Errorf("%s: %v, want %v", model, got, want)
		}
	}
}

// A reply Google's filter stopped may be let through asked again, and
// another vendor's refusal says nothing of Google: the next Gemini member
// is asked, as before.
func TestOtherRefusalsStillAskTheNextGemini(t *testing.T) {
	for name, refusal := range map[string]string{
		"google's output":  googleOutput400,
		"another's filter": `{"error":{"message":"The input image violates our policy","type":"content_filter","code":400}}`,
	} {
		t.Run(name, func(t *testing.T) {
			fresh(t)
			a, b := inputRefuser(refusal), answering()
			geminiOn(t, "a", a, "gemini-3.5-pro")
			geminiOn(t, "b", b, "gemini-3.5-pro")
			refusalGroup(t, "a/gemini-3.5-pro", "b/gemini-3.5-pro")
			if code, body := sendTo(New(), "/v1/messages", groupAsk); code != 200 || !strings.Contains(body, "from b") {
				t.Fatalf("status %d: %s", code, body)
			}
			if a.n != 1 || b.n != 1 {
				t.Fatalf("asked a %d and b %d times, want 1 and 1", a.n, b.n)
			}
		})
	}
}

// The picture stays in the conversation, so its next turns go to another
// vendor first, past every Gemini member, and another conversation goes to
// the first member as before.
func TestGoogleInputRefusalKeptForTheConversation(t *testing.T) {
	fresh(t)
	a, b, c := inputRefuser(googleInput400), answering(), &scripted{replies: []reply{{200, "text/event-stream", strings.ReplaceAll(anthropicAnswer, "from b", "from c")}}}
	geminiOn(t, "a", a, "gemini-3.5-pro")
	geminiOn(t, "b", b, "gemini-3.5-pro")
	geminiOn(t, "c", c, "claude-opus-5-5")
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/gemini-3.5-pro", "b/gemini-3.5-pro", "c/claude-opus-5-5"}, Routing: provider.Ordered, Affinity: provider.AffinityOff}); err != nil {
		t.Fatal(err)
	}
	s := New()
	for i, said := range [][]string{{"first"}, {"first", "second"}} {
		if code, body := askConv(s, "conv-1", said...); code != 200 || !strings.Contains(body, "from c") || a.n != 1 || b.n != 0 || c.n != i+1 {
			t.Fatalf("turn %d: %d %s (a %d, b %d, c %d)", i+1, code, body, a.n, b.n, c.n)
		}
	}
	if code, body := askConv(s, "conv-2", "other"); code != 200 || a.n != 2 {
		t.Fatalf("another conversation passed over a: %d %s (a %d)", code, body, a.n)
	}
}

// Strict asks the members it left out once the kept one refused: of those,
// too, the Gemini ones are passed over. And with no retries of a refusal,
// nobody else is asked.
func TestGoogleInputRefusalStrictAndNoRetries(t *testing.T) {
	for _, none := range []bool{false, true} {
		fresh(t)
		if none {
			refusalRetries(t, 0)
		}
		a := &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}, {400, "application/json", googleInput400}}}
		b, c := answering(), answering()
		geminiOn(t, "a", a, "gemini-3.5-pro")
		geminiOn(t, "b", b, "gemini-3.5-pro")
		geminiOn(t, "c", c, "claude-opus-5-5")
		if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/gemini-3.5-pro", "b/gemini-3.5-pro", "c/claude-opus-5-5"}, Routing: provider.Ordered, Affinity: provider.AffinityStrict}); err != nil {
			t.Fatal(err)
		}
		s := New()
		if code, body := askConv(s, "conv-1", "first"); code != 200 || a.n != 1 {
			t.Fatalf("first turn: %d %s (a %d)", code, body, a.n)
		}
		code, body := askConv(s, "conv-1", "first", "a picture")
		if none && (code != 400 || a.n != 2 || b.n != 0 || c.n != 0) {
			t.Errorf("no retries: %d %s (a %d, b %d, c %d)", code, body, a.n, b.n, c.n)
		}
		if !none && (code != 200 || a.n != 2 || b.n != 0 || c.n != 1) {
			t.Errorf("%d %s (a %d, b %d, c %d)", code, body, a.n, b.n, c.n)
		}
	}
}

// Codex ends a turn on the codes it knows and asks it all again on any
// other, content_filter among them: a reply a filter stopped after it began
// goes to it as invalid_prompt, the filter's own name kept as the type. A
// Chat client reads content_filter as before.
func TestCodexEndsTheTurnOnARefusal(t *testing.T) {
	for _, code := range []string{"content_filter", "data_inspection_failed", "content_policy_violation"} {
		t.Run(code, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{200, "text/event-stream", sse(
				`data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","content":"Hel"}}]}`,
				`data: {"error":{"code":"`+code+`","message":"The response was filtered"}}`)}}}
			scriptedOn(t, "a", provider.Chat, a)
			refusalGroup(t, "a/m")
			s := New()
			_, body := sendTo(s, "/v1/responses", codexAsk)
			failed := ""
			for _, line := range strings.Split(body, "\n") {
				if strings.HasPrefix(line, "data:") && strings.Contains(line, `"type":"response.failed"`) {
					failed = line
				}
			}
			if failed == "" {
				t.Fatalf("no response.failed: %s", body)
			}
			want, typ := `"code":"invalid_prompt"`, `"type":"`+code+`"`
			if code == "content_policy_violation" {
				want, typ = `"code":"content_policy_violation"`, ""
			}
			if !strings.Contains(failed, want) || !strings.Contains(failed, typ) || !strings.Contains(failed, "The response was filtered") {
				t.Fatalf("want %s and %s: %s", want, typ, failed)
			}
			if _, chat := sendTo(s, "/v1/chat/completions", groupAsk); !strings.Contains(chat, code) || strings.Contains(chat, "invalid_prompt") {
				t.Fatalf("chat: %s", chat)
			}
		})
	}
}

// A magpie asking this one reads the refusal in what codexKnows wrote, for
// every filter there is a name for.
func TestCodexKnowsIsStillReadAsARefusal(t *testing.T) {
	for code := range filterReasons {
		failed := map[string]any{"code": code, "message": "no"}
		codexKnows(failed)
		if code != "content_policy_violation" && (failed["code"] != "invalid_prompt" || failed["type"] != code) {
			t.Errorf("%s went out as %v", code, failed)
		}
		b, _ := json.Marshal(map[string]any{"error": failed})
		was, _ := json.Marshal(map[string]any{"error": map[string]any{"code": code, "message": "no"}})
		got, ok := policyRefusal(b)
		if before, had := policyRefusal(was); ok != had || got != before {
			t.Errorf("%s reads as %q %v, was %q %v", code, got, ok, before, had)
		}
	}
	for _, code := range []string{"server_error", "rate_limit_exceeded", ""} {
		failed := map[string]any{"code": code}
		if codexKnows(failed); failed["code"] != code || failed["type"] != nil {
			t.Errorf("%q went out as %v", code, failed)
		}
	}
}
