package gateway

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func clearFailedLog() {
	failedLog.Lock()
	failedLog.last = nil
	failedLog.Unlock()
}

// A refusal magpie makes itself, no provider asked, is logged once an
// hour, with how many times it came in between; a provider's failure
// keeps its minute. AlanOpsLab (magpie-community/plugins#2491): a client
// retrying a model left unticked every ~13 minutes wrote 79 lines in 14
// hours.
func TestRefusedCallLineOncePerHour(t *testing.T) {
	clearFailedLog()
	t.Cleanup(clearFailedLog)
	now := time.Date(2026, 12, 13, 19, 6, 32, 0, time.UTC)
	refused := Call{Agent: "openclaw", Model: "ai-studio/gemini-3.8-flash", Status: 403, Millis: 22, Error: "model unticked", refused: true}
	line, ok := failedCallLine(refused, now)
	if !ok || !strings.Contains(line, "openclaw's call to ai-studio/gemini-3.8-flash on (none) failed: 403 after 22ms: model unticked") {
		t.Fatalf("first refusal: %v %q", ok, line)
	}
	for _, m := range []int{13, 26, 39, 52} {
		if line, ok := failedCallLine(refused, now.Add(time.Duration(m)*time.Minute)); ok {
			t.Fatalf("the refusal was logged again %dm later: %q", m, line)
		}
	}
	line, ok = failedCallLine(refused, now.Add(61*time.Minute))
	if !ok || !strings.Contains(line, "(and 4 times more like it since the last line)") {
		t.Fatalf("61m later: %v %q", ok, line)
	}

	// a provider's failure: logged again 2 minutes later, as before
	failed := Call{Agent: "openclaw", Model: "ai-studio/gemini-3.8-flash", Provider: "ai-studio", Status: 503, Millis: 900, Error: "Google: overloaded"}
	if _, ok := failedCallLine(failed, now); !ok {
		t.Fatal("first provider failure not logged")
	}
	if _, ok := failedCallLine(failed, now.Add(2*time.Minute)); !ok {
		t.Fatal("a provider failure 2 minutes later was held with the refusals' hour")
	}

	// a full map is trimmed of what is past its own wait, then of the
	// failures that wait a minute: the refusals' hour outlives 300 of them
	clearFailedLog()
	unticked := func(i int) Call {
		c := refused
		c.Model = fmt.Sprintf("ai-studio/m%d", i)
		return c
	}
	for i := range 20 {
		if _, ok := failedCallLine(unticked(i), now); !ok {
			t.Fatal("refusal after the reset")
		}
	}
	for i := range 300 {
		c := failed
		c.Error = fmt.Sprintf("failure %d", i)
		failedCallLine(c, now.Add(2*time.Minute))
	}
	for i := range 20 {
		if line, ok := failedCallLine(unticked(i), now.Add(13*time.Minute)); ok {
			t.Fatalf("the trim let the refusal be logged again within its hour: %q", line)
		}
	}
}

// The calls magpie turns away itself are marked so, on every route a
// model disabled or left unticked is refused at; one a provider answered
// with a failure is not.
func TestRefusedCallsMarked(t *testing.T) {
	last := func(t *testing.T, s *Server) Call {
		t.Helper()
		rs := s.Recent()
		if len(rs) == 0 {
			t.Fatal("no call recorded")
		}
		return rs[len(rs)-1]
	}
	chat := func(model string) string {
		return `{"model":"` + model + `","messages":[{"role":"user","content":"hi"}]}`
	}
	t.Run("chat unticked", func(t *testing.T) {
		tickedOf(t)
		s := New()
		if code, body := postAs(t, s, "", chat("a/m5")); code != 403 {
			t.Fatal(code, body)
		}
		if c := last(t, s); !c.refused || c.Error != "model unticked" {
			t.Fatalf("%+v", c)
		}
	})
	t.Run("chat disabled", func(t *testing.T) {
		tickedOf(t)
		if err := provider.DisableModels("a/m2"); err != nil {
			t.Fatal(err)
		}
		s := New()
		if code, body := postAs(t, s, "", chat("a/m2")); code != 403 {
			t.Fatal(code, body)
		}
		if c := last(t, s); !c.refused || c.Error != "model disabled" {
			t.Fatalf("%+v", c)
		}
	})
	t.Run("provider failure", func(t *testing.T) {
		a, _ := tickedOf(t)
		a.fail = map[string]int{"ka": 400}
		s := New()
		if code, body := postAs(t, s, "", chat("a/m1")); code != 400 || len(a.tried) == 0 {
			t.Fatal(code, body, a.tried)
		}
		if c := last(t, s); c.refused || c.Provider != "a" {
			t.Fatalf("a provider's failure marked as magpie's own refusal: %+v", c)
		}
	})
	t.Run("embeddings disabled", func(t *testing.T) {
		s, _ := shelved(t)
		if err := provider.DisableModels("lib/embed-1"); err != nil {
			t.Fatal(err)
		}
		if code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"lib/embed-1","input":"hi"}`); code != 403 {
			t.Fatal(code, raw)
		}
		if c := last(t, s); !c.refused {
			t.Fatalf("%+v", c)
		}
	})
}
