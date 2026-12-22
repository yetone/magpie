package gateway

import (
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// decisionsRow saves the OpenAI key's Decisions row as its editor does:
// ids added by hand, and those unticked.
func decisionsRow(t *testing.T, added, unticked []string) {
	t.Helper()
	p, err := provider.Find("openai")
	if err != nil {
		t.Fatal(err)
	}
	p.DecisionIDs, p.HiddenAPIModels = added, unticked
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
}

// new_niu_ma on X (这里应该多一个 decisions 模型选项): a model added by
// hand to an OpenAI key's Decisions row is served by it: asked by its id
// alone on /v1/decisions and on /v1/systemone, at the key's Decisions
// API, gpt-6-luna still beside it. Before it is added, and once it is
// unticked there, neither finds it, and OpenAI isn't asked. (A full id,
// openai/<model>, goes to the key as the agent sent it, as it always
// did: OpenAI's own API answers for its models.)
func TestDecisionsRowHandAdded(t *testing.T) {
	openai, _ := decidingProviders(t)
	so := `{"model":"gpt-6-luna-pro","state":"x","questions":{"visible_damage":{"type":"noul","instructions":"Is there visible damage?"}}}`
	refused := func(when string) {
		t.Helper()
		n := len(openai.all())
		if code, raw := postJSON(t, New(), "/v1/decisions", decisionAsked("gpt-6-luna-pro")); code == 200 {
			t.Fatalf("%s: its bare id was served: %s", when, raw)
		}
		if code, raw := sendTo(New(), "/v1/systemone", so); code == 200 {
			t.Fatalf("%s: System One served it: %s", when, raw)
		}
		if len(openai.all()) != n {
			t.Fatalf("%s: OpenAI was asked %+v", when, openai.all()[n:])
		}
	}
	refused("not added")
	decisionsRow(t, []string{"gpt-6-luna-pro"}, nil)
	if code, raw := postJSON(t, New(), "/v1/decisions", decisionAsked("gpt-6-luna-pro")); code != 200 || !strings.Contains(raw, "visible_damage") {
		t.Fatalf("hand-added: %d %s", code, raw)
	}
	if code, raw := sendTo(New(), "/v1/systemone", so); code != 200 {
		t.Fatalf("systemone: %d %s", code, raw)
	}
	if code, raw := postJSON(t, New(), "/v1/decisions", decisionAsked("gpt-6-luna")); code != 200 {
		t.Fatalf("gpt-6-luna beside it: %d %s", code, raw)
	}
	hits := openai.all()
	if len(hits) != 3 {
		t.Fatalf("OpenAI asked %+v", hits)
	}
	for i, want := range []string{"gpt-6-luna-pro", "gpt-6-luna-pro", "gpt-6-luna"} {
		if h := hits[i]; h.host != "api.openai.com" || h.path != "/v1/decisions" || h.auth != "Bearer sk-openai" || h.body["model"] != want {
			t.Fatalf("ask %d: %+v", i, h)
		}
	}
	decisionsRow(t, []string{"gpt-6-luna-pro"}, []string{"gpt-6-luna-pro"})
	refused("unticked")
}

// A routing group's classifier set to a model added by hand to the
// Decisions row is asked at api.openai.com/v1/decisions, as gpt-6-luna
// is, not through chat.
func TestDecisionsRowClassifier(t *testing.T) {
	s, up, _ := openaiClassified(t, "openai/gpt-6-luna-pro",
		provider.Rule{Use: "b/big", Intent: "debugging"}, provider.Rule{Use: "a/small", Intent: "renames"})
	up.models = []string{"gpt-6-luna-pro"}
	p, _ := provider.Find("openai")
	p.DecisionIDs = []string{"gpt-6-luna-pro"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	up.choice, up.score = "debugging", 2.2
	out, r := postOK(t, s, "s1", chat("why does this crash?", nil, 0, ""))
	if c := r.Rule.Classified; !strings.Contains(out, "from kb") || c.Intent != "debugging" || c.Error != "" {
		t.Fatalf("%s %+v %+v", out, r.Rule, c)
	}
	hits, bodies := up.got()
	if len(hits) == 0 || slices.ContainsFunc(hits, func(h string) bool { return !strings.HasPrefix(h, "api.openai.com/v1/decisions ") }) {
		t.Fatalf("OpenAI asked %q", hits)
	}
	for _, b := range bodies {
		if b["model"] != "gpt-6-luna-pro" {
			t.Fatalf("asked %v", b["model"])
		}
	}
}
