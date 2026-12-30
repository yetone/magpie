package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The context card shows a prompt in the window the agent was told for what
// it asked, while the request runs and once it is done. A Hermes on
// group/gpt-6.3-astra-long, whose size the user typed as 872K, had 441K
// shown as 162% of the 272K its one member's ChatGPT list says (crstpl on
// #7893), with nothing about the 872K it compacts by.
func TestRoutePromptWindowOfWhatWasAsked(t *testing.T) {
	const model = "gpt-6.3-astra"
	const own, full, typed, agents = 272_000, 872_000, 700_000, 500_000
	group := func(size int) func(*testing.T) {
		return func(t *testing.T) {
			g := provider.Group{ID: "long", Name: "Long", Members: []string{"relay/" + model}, Context: size}
			if err := provider.SaveGroup(g); err != nil {
				t.Fatal(err)
			}
		}
	}
	setFor := func(agent string, cs map[string]int) func(*testing.T) {
		return func(t *testing.T) {
			if err := provider.SetAgentContexts(agent, cs); err != nil {
				t.Fatal(err)
			}
		}
	}
	fullFor := func(agent string) func(*testing.T) {
		return func(t *testing.T) {
			if err := provider.SetAgentCompact(agent, &settings.AgentCompact{Full: true}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct {
		name, agent, asked string
		set                []func(*testing.T)
		want               int
	}{
		{"a group with a size", "hermes", "group/long", []func(*testing.T){group(typed)}, typed},
		{"a group with a size, by its bare name", "hermes", "long", []func(*testing.T){group(typed)}, typed},
		{"a group without a size", "hermes", "group/long", []func(*testing.T){group(0)}, own},
		{"a group at its smallest member's", "hermes", "group/long", []func(*testing.T){group(provider.ContextSmallest)}, own},
		{"the agent's own for the group", "hermes", "group/long", []func(*testing.T){group(typed), setFor("hermes", map[string]int{"group/long": agents})}, agents},
		{"the agent's own for every model, below the group's", "hermes", "group/long", []func(*testing.T){group(typed), setFor("hermes", map[string]int{"*": agents})}, agents},
		{"the agent's own for every model, above the group's", "hermes", "group/long", []func(*testing.T){group(typed), setFor("hermes", map[string]int{"*": 1_000_000})}, typed},
		{"another agent's own for the group", "hermes", "group/long", []func(*testing.T){group(typed), setFor("pi", map[string]int{"group/long": agents})}, typed},
		{"the member asked by its own name", "hermes", "relay/" + model, []func(*testing.T){group(typed)}, own},
		{"the agent's own for the model", "hermes", "relay/" + model, []func(*testing.T){setFor("hermes", map[string]int{"relay/" + model: agents})}, agents},
		{"Full window", "codex", "relay/" + model, []func(*testing.T){fullFor("codex")}, full},
		{"another agent's Full window", "hermes", "relay/" + model, []func(*testing.T){fullFor("codex")}, own},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			s := New()
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/responses" {
					http.NotFound(w, r)
					return
				}
				io.Copy(io.Discard, r.Body)
				if live := runningPrompt(r.Context(), s); live == nil {
					t.Error("no prompt on the route before the vendor replied")
				} else if live.Window != tc.want {
					t.Errorf("while it runs the window is %d, want %d", live.Window, tc.want)
				}
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"id":"resp_1","object":"response","status":"completed","model":"gpt-6.3-astra",
					"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],
					"usage":{"input_tokens":441000,"output_tokens":9,"total_tokens":441009}}`)
			}))
			defer up.Close()
			p := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{model}, Responses: up.URL + "/v1"}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			if err := catalog.SaveLive(p.ID, p.Responses, []catalog.Model{{ID: model, Context: own, MaxContext: full}}); err != nil {
				t.Fatal(err)
			}
			for _, set := range tc.set {
				set(t)
			}
			req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"`+tc.asked+`","input":[{"role":"user","content":[{"type":"input_text","text":"Go on"}]}]}`))
			req.RemoteAddr = "127.0.0.1:1234"
			req.Header.Set("Authorization", "Bearer "+TokenFor(tc.agent))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			s.Front().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			routes := s.Trace(t.Context(), 0, 0).Routes
			if len(routes) != 1 || !routes[0].Done {
				t.Fatalf("want one finished route, got %+v", routes)
			}
			if p := routes[0].Prompt; p == nil || p.Tokens != 441_000 || p.Window != tc.want {
				t.Fatalf("once done: %+v, want 441000 tokens in %d", p, tc.want)
			}
		})
	}
}

// runningPrompt waits for the prompt on the one route that is still running.
func runningPrompt(ctx context.Context, s *Server) *Prompt {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for seq := int64(0); ctx.Err() == nil; {
		trace := s.Trace(ctx, seq, time.Second)
		seq = trace.Seq
		for _, r := range trace.Routes {
			if !r.Done && len(r.Tries) > 0 && r.Prompt != nil {
				return r.Prompt
			}
		}
	}
	return nil
}
