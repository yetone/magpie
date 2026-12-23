package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// kimiOut is a Kimi Code usage refusal, in the shape 0xBCD18E's
// screenshot shows (its words were blurred there).
const kimiOut = `{"error":{"code":null,"message":"You've reached your usage limit for this billing cycle.","param":null,"type":"rate_limit_error"}}`

// dshKimiOut saves kimi, serving kimi-for-coding and refusing every
// request as out of its usage (with a Retry-After when timed), and other,
// serving glm-5.2 with a window of window tokens. It returns the models
// each was asked for, by provider.
func dshKimiOut(t *testing.T, timed bool, window int) (asked func(string) []string) {
	t.Helper()
	fresh(t)
	noRests()
	t.Cleanup(noRests)
	var mu sync.Mutex
	seen := map[string][]string{}
	up := func(id string, out bool) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			model := modelOf(body)
			mu.Lock()
			seen[id] = append(seen[id], model)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if out {
				if timed {
					w.Header().Set("Retry-After", "3600")
				}
				w.WriteHeader(429)
				io.WriteString(w, kimiOut)
				return
			}
			io.WriteString(w, `{"id":"reply","type":"message","role":"assistant","model":"`+model+`","content":[{"type":"text","text":"checkpoint"}],"stop_reason":"end_turn","usage":{"input_tokens":7,"output_tokens":1}}`)
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	if err := provider.Save(provider.Provider{ID: "kimi", Name: "Kimi Code", Key: "k", Anthropic: up("kimi", true), Models: []string{"kimi-for-coding"}, Contexts: map[string]int{"kimi-for-coding": 262144}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "other", Name: "Other", Key: "k", Anthropic: up("other", false), Models: []string{"glm-5.2"}, Contexts: map[string]int{"glm-5.2": window}}); err != nil {
		t.Fatal(err)
	}
	return func(id string) []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen[id]...)
	}
}

// 0xBCD18E on X: DSH on Kimi Code until its usage ran out, then a switch
// to another provider's model failed with "Cannot switch to magpie/...:
// context compaction failed: 429 ... Kimi Code". DSH compacts on the model
// it switches away from, and no other provider serves Kimi's model, so the
// compaction stayed on Kimi. Now it goes on the first model of DSH's list
// whose window holds the conversation; the session's own turns on Kimi
// are refused as they were. Kimi's refusal names no time, so magpie
// guesses the rest's length and asks it again early (Rest.asksAt); a
// compaction is not asked to find out (compactOut).
func TestDshCompactFitsAnotherModel(t *testing.T) {
	for _, timed := range []bool{true, false} {
		name := "guessed rest"
		if timed {
			name = "timed rest"
		}
		t.Run(name, func(t *testing.T) {
			asked := dshKimiOut(t, timed, 200000)
			s := New()
			if code, body := dshSend(s, "kimi/kimi-for-coding", "go on"); code != 429 || !strings.Contains(body, "usage limit") {
				t.Fatalf("Kimi's turn: %d %s", code, body)
			}
			before := len(asked("kimi"))
			code, body := dshSend(s, "kimi/kimi-for-coding", dshCompactAsk)
			if code != 200 {
				t.Fatalf("the compaction for the switch: %d %s", code, body)
			}
			if got := asked("other"); len(got) != 1 || got[0] != "glm-5.2" {
				t.Fatalf("other asked for %v, want its glm-5.2", got)
			}
			if len(asked("kimi")) != before {
				t.Fatal("Kimi was asked again while out of its usage")
			}
			r := lastRoute(s)
			if r.Kind != KindCompact || r.Moved == nil || *r.Moved != (ModelMove{To: "other/glm-5.2", Why: movedDshCompactFits}) {
				t.Fatalf("trace: kind %q moved %+v", r.Kind, r.Moved)
			}
			if code, _ := dshSend(s, "kimi/kimi-for-coding", "go on"); code != 429 {
				t.Fatalf("Kimi's next turn: %d", code)
			}
			if got := asked("other"); len(got) != 1 {
				t.Fatalf("a turn went to other: %v", got)
			}
		})
	}
}

// A model whose window can't hold the conversation is not used: the
// compaction stays on Kimi and is refused as it was, and the other
// provider is never asked.
func TestDshCompactFitsNeedsTheWindow(t *testing.T) {
	asked := dshKimiOut(t, true, 4000)
	s := New()
	dshSend(s, "kimi/kimi-for-coding", "go on")
	if code, body := dshSend(s, "kimi/kimi-for-coding", dshCompactAsk); code != 429 || !strings.Contains(body, "usage limit") {
		t.Fatalf("%d %s", code, body)
	}
	if len(asked("other")) != 0 {
		t.Fatalf("other asked for %v", asked("other"))
	}
	if r := lastRoute(s); r.Moved != nil {
		t.Fatalf("moved %+v", r.Moved)
	}
}

// Kimi not out of its limit: its compaction stays on it.
func TestDshCompactFitsOnlyWhenOut(t *testing.T) {
	asked := dshKimiOut(t, true, 200000)
	s := New()
	code, _ := dshSend(s, "other/glm-5.2", dshCompactAsk)
	if code != 200 || len(asked("other")) != 1 || len(asked("kimi")) != 0 {
		t.Fatalf("%d, other %v, kimi %v", code, asked("other"), asked("kimi"))
	}
	if r := lastRoute(s); r.Moved != nil {
		t.Fatalf("moved %+v", r.Moved)
	}
}

// Amazon Bedrock refuses Opus 5.6 until the account's data retention mode
// is changed (#11158), so a compaction moved off Kimi goes on the model it
// answers, and on Opus 5.6 only when no other fits.
func TestDshCompactFitsAModelBedrockAnswers(t *testing.T) {
	const opus56, opus55 = "global.anthropic.claude-opus-5-6", "global.anthropic.claude-opus-5-5"
	for _, c := range []struct {
		name   string
		models []string
		want   string
	}{{"both", []string{opus56, opus55}, opus55}, {"alone", []string{opus56}, opus56}} {
		t.Run(c.name, func(t *testing.T) {
			asked := dshKimiOut(t, true, 200000)
			p, err := provider.Find("other")
			if err != nil {
				t.Fatal(err)
			}
			p.Preset, p.Models, p.Contexts = "bedrock", c.models, map[string]int{opus56: 200000, opus55: 200000}
			if err := provider.Save(*p); err != nil {
				t.Fatal(err)
			}
			s := New()
			dshSend(s, "kimi/kimi-for-coding", "go on")
			if code, body := dshSend(s, "kimi/kimi-for-coding", dshCompactAsk); code != 200 {
				t.Fatalf("the compaction for the switch: %d %s", code, body)
			}
			if got := asked("other"); len(got) != 1 || got[0] != c.want {
				t.Fatalf("Bedrock asked for %v, want %s", got, c.want)
			}
		})
	}
}

// So may it refuse one found since its preset was written (#11158): served
// under Best in family after the Opus the preset has, it is asked only when
// nothing else fits.
func TestDshCompactFitsBeforeAModelFoundOnBedrock(t *testing.T) {
	const found, own = "global.anthropic.claude-opus-5-9", "global.anthropic.claude-sonnet-5-6"
	for _, c := range []struct {
		name   string
		window int
		want   string
	}{{"both", 200000, own}, {"alone", 1000, found}} {
		t.Run(c.name, func(t *testing.T) {
			asked := dshKimiOut(t, true, 200000)
			if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(catalog.CachePath(), []byte(`{"amazon-bedrock":{"id":"amazon-bedrock","models":{"`+found+`":{"id":"`+found+`","name":"Claude Opus 5.9 (Global)","release_date":"2027-01-05"}}}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			catalog.Reset()
			t.Cleanup(catalog.Reset)
			p, err := provider.Find("other")
			if err != nil {
				t.Fatal(err)
			}
			p.Preset, p.Models, p.BestInFamily = "bedrock", nil, true
			p.Contexts = map[string]int{found: 200000}
			for _, id := range provider.Preset("bedrock").Models {
				p.Contexts[id] = 1000
			}
			p.Contexts[own] = c.window
			if err := provider.Save(*p); err != nil {
				t.Fatal(err)
			}
			s := New()
			dshSend(s, "kimi/kimi-for-coding", "go on")
			if code, body := dshSend(s, "kimi/kimi-for-coding", dshCompactAsk); code != 200 {
				t.Fatalf("the compaction for the switch: %d %s", code, body)
			}
			if got := asked("other"); len(got) != 1 || got[0] != c.want {
				t.Fatalf("Bedrock asked for %v, want %s", got, c.want)
			}
		})
	}
}
