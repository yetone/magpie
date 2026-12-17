package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// #10476: a failed or truncated translated Responses stream must not emit
// custom_tool_call_input.done or output_item.done (completed) for a custom
// tool whose JSON argument wrapper is still incomplete.
func TestResponsesEncoderDropsIncompleteCustomToolOnFailure(t *testing.T) {
	named := map[string]nsTool{"apply_patch": {Name: "apply_patch", Custom: true}}
	run := func(events []Event, finish bool) string {
		rec := httptest.NewRecorder()
		enc := &responsesEncoder{w: newSSEWriter(rec), model: "m", named: named}
		for _, ev := range events {
			enc.event(ev)
		}
		if finish {
			enc.finish()
		}
		return rec.Body.String()
	}

	for _, tc := range []struct {
		name     string
		tail     []Event
		finish   bool
		wantTerm string
	}{
		{"kerror", []Event{{Kind: KError, Text: "stream reset", Code: "server_error"}}, false, "response.failed"},
		{"length", []Event{{Kind: KStop, Stop: "length"}}, true, "response.incomplete"},
		{"filter", []Event{{Kind: KStop, Stop: "filter"}}, true, "response.incomplete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := run(append([]Event{
				{Kind: KToolStart, ID: "c1", Name: "apply_patch"},
				{Kind: KToolArgs, Text: `{"input":"example"`},
			}, tc.tail...), tc.finish)
			if strings.Contains(out, "response.custom_tool_call_input.done") || strings.Contains(out, "response.output_item.done") {
				t.Fatalf("incomplete custom tool was emitted as done:\n%s", out)
			}
			if !strings.Contains(out, tc.wantTerm) {
				t.Fatalf("missing %s:\n%s", tc.wantTerm, out)
			}
		})
	}

	t.Run("complete wrapper before error is kept", func(t *testing.T) {
		out := run([]Event{
			{Kind: KToolStart, ID: "c1", Name: "apply_patch"},
			{Kind: KToolArgs, Text: `{"input":"example"}`},
			{Kind: KError, Text: "late failure", Code: "server_error"},
		}, false)
		if !strings.Contains(out, "response.custom_tool_call_input.done") || !strings.Contains(out, `"input":"example"`) || !strings.Contains(out, "response.failed") {
			t.Fatalf("complete custom tool before error was lost:\n%s", out)
		}
	})

	t.Run("earlier complete call preserved when second truncates", func(t *testing.T) {
		out := run([]Event{
			{Kind: KToolStart, ID: "c1", Name: "apply_patch"},
			{Kind: KToolArgs, Text: `{"input":"first"}`},
			{Kind: KToolStart, ID: "c2", Name: "apply_patch"},
			{Kind: KToolArgs, Text: `{"input":"second`},
			{Kind: KError, Text: "cut", Code: "server_error"},
		}, false)
		failedIdx := strings.Index(out, "event: response.failed")
		if failedIdx < 0 || strings.Count(out, "event: response.output_item.done") != 1 || strings.Count(out, "event: response.custom_tool_call_input.done") != 1 || !strings.Contains(out, `"input":"first"`) || strings.Contains(out[failedIdx:], `"c2"`) || strings.Contains(out, `"input":"second`) {
			t.Fatalf("unexpected output:\n%s", out)
		}
	})

	t.Run("normal finish keeps free-form input", func(t *testing.T) {
		out := run([]Event{
			{Kind: KToolStart, ID: "c1", Name: "apply_patch"},
			{Kind: KToolArgs, Text: `plain patch`},
			{Kind: KStop, Stop: "tool_calls"},
		}, true)
		if !strings.Contains(out, `"input":"plain patch"`) || !strings.Contains(out, "response.completed") {
			t.Fatalf("normal free-form custom tool altered:\n%s", out)
		}
	})
}
