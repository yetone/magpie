package otlp

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

func TestOTelGenerationAgentName(t *testing.T) {
	previous := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{
			{ID: "claude", Name: "Claude Code", Names: []string{"claude-code"}},
			{ID: "codex", Name: "Codex"}, {ID: "pi", Name: "Pi"},
			{ID: "review-workflow", Name: "Review workflow"},
			{ID: "magpie"}, {ID: "curl"}, {ID: "openai"},
		}
	}
	t.Cleanup(func() { usage.PluginAgents = previous })
	at := time.Now()
	for _, agent := range []struct {
		id    string
		known bool
	}{
		{"claude", true}, {"claude-code", true}, {"codex", true}, {"pi", true},
		{"review-workflow", true}, {"", false}, {"other", false}, {"unknown", false},
		{"magpie", false}, {"curl", false}, {"openai", false}, {"Python-urllib", false},
		{"python-httpx", false}, {"Go-http-client", false}, {"unregistered-client", false},
		{"codex/session-private", false},
	} {
		for _, kind := range []struct {
			name       string
			span       *OTelSpan
			generation bool
		}{
			{"ledger", nil, true},
			{"attempt", &OTelSpan{ParentID: "1111111111111111"}, true},
			{"gateway root", &OTelSpan{Root: true}, false},
			{"session generation", &OTelSpan{Session: true, Type: "generation", Name: "model m", SessionID: "PRIVATE-SESSION", TraceName: "PRIVATE-TITLE"}, true},
			{"session root", &OTelSpan{Root: true, Session: true, Type: "span", Name: "interaction", SessionID: "PRIVATE-SESSION"}, false},
			{"session tool", &OTelSpan{Session: true, Type: "tool", Name: "PRIVATE-TOOL", SessionID: "PRIVATE-SESSION"}, false},
		} {
			t.Run(agent.id+"/"+kind.name, func(t *testing.T) {
				r := Record{Agent: agent.id, Time: at, Model: "m", Provider: "relay", Status: 200, Input: 10, Output: 5, CallerKeyName: "team-ci", NativeSession: "SESSION-OF-ROW", Session: "s"}
				body, err := json.Marshal((&otelExporter{}).traces([]otelItem{{record: r, span: kind.span, config: settings.OTel{Sessions: true}}}))
				if err != nil {
					t.Fatal(err)
				}
				var wire struct {
					Resources []struct {
						Scopes []struct {
							Spans []struct {
								Attributes []otelAttribute
							} `json:"spans"`
						} `json:"scopeSpans"`
					} `json:"resourceSpans"`
				}
				if err := json.Unmarshal(body, &wire); err != nil {
					t.Fatal(err)
				}
				attrs := map[string]any{}
				for _, a := range wire.Resources[0].Scopes[0].Spans[0].Attributes {
					if _, duplicate := attrs[a.Key]; duplicate {
						t.Fatalf("duplicate attribute %s", a.Key)
					}
					attrs[a.Key] = a.Value["stringValue"]
				}
				value, present := attrs["gen_ai.agent.name"]
				if want := agent.known && kind.generation; present != want || want && value != agent.id {
					t.Errorf("gen_ai.agent.name = %v (present %v), want %q (present %v)", value, present, agent.id, want)
				}
				if attrs["magpie.agent"] != agent.id {
					t.Errorf("magpie.agent = %v, want %q", attrs["magpie.agent"], agent.id)
				}
				_, tokens := attrs["gen_ai.usage.input_tokens"]
				if tokens != kind.generation {
					t.Errorf("token ownership changed: present %v, want %v", tokens, kind.generation)
				}
				if kind.generation && attrs["gen_ai.operation.name"] != "chat" {
					t.Errorf("model operation = %v, want chat", attrs["gen_ai.operation.name"])
				}
				if kind.span != nil && kind.span.Session {
					if attrs["langfuse.session.id"] != "PRIVATE-SESSION" || attrs["session.id"] != "PRIVATE-SESSION" || attrs["langfuse.observation.type"] != kind.span.Type || attrs["magpie.timing.source"] != "recorded" {
						t.Errorf("session attributes changed: %v", attrs)
					}
				} else if kind.span == nil && attrs["session.id"] != "SESSION-OF-ROW" || kind.span != nil && attrs["session.id"] != nil {
					t.Errorf("session.id = %v", attrs["session.id"])
				} else if attrs["magpie.gateway_key.name"] != "team-ci" {
					t.Errorf("gateway key name = %v, want team-ci", attrs["magpie.gateway_key.name"])
				}
			})
		}
	}
}

func TestOTelSessionGenerationAgentName(t *testing.T) {
	previous := usage.PluginAgents
	agents := []usage.Known{{ID: "review-workflow", Name: "Review workflow"}}
	usage.PluginAgents = func() []usage.Known { return agents }
	t.Cleanup(func() { usage.PluginAgents = previous })
	at := time.Now()
	s := sessions.TraceSpan{Agent: "review-workflow", Session: "session", Turn: "turn", ID: "1111111111111111", Parent: "2222222222222222", Name: "model m", Kind: "generation", Model: "m", Start: at, End: at.Add(time.Second)}
	for _, known := range []bool{true, false} {
		if !known {
			agents = nil
		}
		payload := (&otelExporter{}).traces(sessionItems(settings.OTel{}, s)).(map[string]any)
		resource := payload["resourceSpans"].([]any)[0].(map[string]any)
		scope := resource["scopeSpans"].([]any)[0].(map[string]any)
		span := scope["spans"].([]any)[0].(map[string]any)
		found := false
		for _, a := range span["attributes"].([]otelAttribute) {
			if a.Key == "gen_ai.agent.name" {
				found = true
				if a.Value["stringValue"] != "review-workflow" {
					t.Errorf("agent name = %v, want review-workflow", a.Value)
				}
			}
		}
		if found != known {
			t.Errorf("session generation agent name present = %v, want %v", found, known)
		}
	}
}

func TestOTelAgentNameDoesNotAddMetricDimensions(t *testing.T) {
	previous := usage.PluginAgents
	usage.PluginAgents = func() []usage.Known { return []usage.Known{{ID: "codex"}} }
	t.Cleanup(func() { usage.PluginAgents = previous })
	at := time.Now()
	records := []Record{
		{Agent: "codex", Session: "private-one", Subagent: "child-one", Input: 10},
		{Agent: "codex", Session: "private-two", Subagent: "child-two", Input: 20},
	}
	payload := otelMetrics(records, at, at.Add(time.Second)).(map[string]any)
	resource := payload["resourceMetrics"].([]any)[0].(map[string]any)
	scope := resource["scopeMetrics"].([]any)[0].(map[string]any)
	for _, metric := range scope["metrics"].([]any) {
		points := metric.(map[string]any)["histogram"].(map[string]any)["dataPoints"].([]*otelHistogram)
		for _, point := range points {
			if point.Count != 2 {
				t.Errorf("metric split by session: count = %d, want 2", point.Count)
			}
			for _, a := range point.Attributes {
				if a.Key == "gen_ai.agent.name" || a.Key == "langfuse.session.id" || a.Key == "session.id" {
					t.Errorf("unexpected metric dimension %s", a.Key)
				}
			}
		}
	}
}
