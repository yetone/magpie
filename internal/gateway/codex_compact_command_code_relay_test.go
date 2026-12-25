package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #5181: two magpie hops each append the status. If the model also
// refuses the text, the following compact requests must still go through.
func TestCommandCodeCompactRelayAndLocal(t *testing.T) {
	const request = `{"model":"fake/m1","stream":true,"store":false,"prompt_cache_key":"relay-retry","input":[{"type":"agent_message","author":"/root","recipient":"/root/research","content":[{"type":"input_text","text":"Keep only the count of two apples."}]},{"type":"compaction_trigger"}]}`
	refusal := strings.Replace(commandCodeInputOnly, " (HTTP 400)", " (HTTP 400) (HTTP 400)", 1)
	for _, tc := range []struct {
		name  string
		local bool
	}{
		{"text accepted", false},
		{"text refused too", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{t: t, reply: wholeSummary(provider.Responses)}
			f.refuse = func(b []byte) (int, string) {
				if tc.local || !strings.Contains(string(b), "This is the conversation so far") {
					return 400, refusal
				}
				return 0, ""
			}
			setup(t, provider.Responses, f)
			s := New()
			for i := range compactFailsMost + 1 {
				rec := codexPostTo(s, request)
				if rec.Code != 200 || f.calls != 2*(i+1) {
					t.Fatalf("iteration %d: HTTP %d after %d calls", i+1, rec.Code, f.calls)
				}
				got := compactedText(t, rec.Body.String())
				if tc.local {
					if !strings.Contains(got, "Keep only the count of two apples.") {
						t.Errorf("local summary lost the task: %q", got)
					}
				} else if got != "SUMMARY" {
					t.Errorf("model summary = %q", got)
				}
				if !commandCodeTakes(t, f.got) || !strings.Contains(string(f.got), "Keep only the count of two apples.") {
					t.Fatal("retry didn't send the subagent's task as plain text")
				}
			}
			t.Logf("%d compactions, %d model requests", compactFailsMost+1, f.calls)
		})
	}
}
