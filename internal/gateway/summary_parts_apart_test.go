package gateway

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// summaryHeads are the reasoning summary's headings in 我只会玩单机's
// screenshot on Discord (Pi in Lody, on a ChatGPT sign-in's GPT): each
// part of a summary is a bold heading and its paragraph.
var summaryHeads = []string{"Ran bash", "Preparing 15-minute SQL buckets", "Defining batched trace queries"}

// summaryStream is a ChatGPT backend's reply that reasons in those parts,
// as the backend streams them, then calls a tool.
func summaryStream() []string {
	ev := []string{
		`data: {"type":"response.created","response":{"id":"r1","model":"gpt-6.2-astra"}}`,
		`data: {"type":"response.output_item.added","output_index":0,"item":{"id":"rs_1","type":"reasoning","summary":[]}}`,
	}
	for i, h := range summaryHeads {
		ev = append(ev, fmt.Sprintf(`data: {"type":"response.reasoning_summary_part.added","item_id":"rs_1","output_index":0,"summary_index":%d,"part":{"type":"summary_text","text":""}}`, i))
		for _, d := range []string{"**" + h + "**", "\n\n", "Step ", fmt.Sprint(i), "."} {
			ev = append(ev, fmt.Sprintf(`data: {"type":"response.reasoning_summary_text.delta","item_id":"rs_1","output_index":0,"summary_index":%d,"delta":%q}`, i, d))
		}
		ev = append(ev,
			fmt.Sprintf(`data: {"type":"response.reasoning_summary_text.done","item_id":"rs_1","output_index":0,"summary_index":%d,"text":"**%s**\n\nStep %d."}`, i, h, i),
			fmt.Sprintf(`data: {"type":"response.reasoning_summary_part.done","item_id":"rs_1","output_index":0,"summary_index":%d,"part":{"type":"summary_text","text":"**%s**\n\nStep %d."}}`, i, h, i))
	}
	return append(ev,
		`data: {"type":"response.output_item.done","output_index":0,"item":{"id":"rs_1","type":"reasoning","encrypted_content":"gAAA","summary":[]}}`,
		`data: {"type":"response.output_item.added","output_index":1,"item":{"id":"fc_1","type":"function_call","call_id":"call_1","name":"bash","arguments":""}}`,
		`data: {"type":"response.function_call_arguments.delta","item_id":"fc_1","output_index":1,"delta":"{\"command\":\"ls\"}"}`,
		`data: {"type":"response.output_item.done","output_index":1,"item":{"id":"fc_1","type":"function_call","call_id":"call_1","name":"bash","arguments":"{\"command\":\"ls\"}"}}`,
		`data: {"type":"response.completed","response":{"id":"r1","status":"completed","usage":{"input_tokens":7,"output_tokens":9}}}`)
}

// wantSummary is the reasoning a client reading one text is given: the
// parts apart, as pi-ai's own Responses reader sets them.
func wantSummary() string {
	var parts []string
	for i, h := range summaryHeads {
		parts = append(parts, fmt.Sprintf("**%s**\n\nStep %d.", h, i))
	}
	return strings.Join(parts, "\n\n")
}

// A summary's parts reach a client given reasoning as one text apart, a
// part's heading on its own line: run on, Pi showed "Step 0.**Preparing
// 15-minute SQL buckets**". Read in every protocol a translated reply
// goes out in.
func TestSummaryPartsComeApart(t *testing.T) {
	d := &responsesDecoder{}
	var got strings.Builder
	for _, line := range summaryStream() {
		if err := d.decode(strings.TrimPrefix(line, "data: "), func(e Event) {
			if e.Kind == KThink {
				got.WriteString(e.Text)
			}
		}); err != nil {
			t.Fatal(err)
		}
	}
	if got.String() != wantSummary() {
		t.Errorf("reasoning given %q, want %q", got.String(), wantSummary())
	}

	// a second reasoning item starts its own: nothing set before it
	d = &responsesDecoder{}
	got.Reset()
	for _, line := range []string{
		`{"type":"response.output_item.added","output_index":0,"item":{"id":"rs_1","type":"reasoning"}}`,
		`{"type":"response.reasoning_summary_part.added","output_index":0,"summary_index":0}`,
		`{"type":"response.reasoning_summary_text.delta","output_index":0,"summary_index":0,"delta":"one"}`,
		`{"type":"response.output_item.added","output_index":1,"item":{"id":"rs_2","type":"reasoning"}}`,
		`{"type":"response.reasoning_summary_part.added","output_index":1,"summary_index":0}`,
		`{"type":"response.reasoning_summary_text.delta","output_index":1,"summary_index":0,"delta":"two"}`,
	} {
		d.decode(line, func(e Event) {
			if e.Kind == KThinkStart {
				got.WriteString("|")
			}
			if e.Kind == KThink {
				got.WriteString(e.Text)
			}
		})
	}
	if got.String() != "|one|two" {
		t.Errorf("two items' reasoning %q, want each its own with nothing set before it", got.String())
	}
}

// The reporter's route: Pi in Lody asks /v1/chat/completions for a
// ChatGPT sign-in's model, and is given the summary's parts apart in
// reasoning_content, each once and in order, before the tool call.
func TestChatGivenSummaryPartsApart(t *testing.T) {
	fresh(t)
	home := os.Getenv("HOME")
	claims := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
	os.WriteFile(filepath.Join(home, ".codex", "auth.json"), mustJSON(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token": claims(map[string]any{"email": "a@example.com",
			"https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "pro"}}),
		"access_token":  claims(map[string]any{"exp": time.Now().Add(time.Hour).Unix(), "who": "acct-a"}),
		"refresh_token": "r-a", "account_id": "acct-a"}}), 0o600)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Write(mustJSON(map[string]any{"models": []map[string]any{{"slug": "gpt-6.2-astra", "display_name": "GPT-6.2-Astra",
				"visibility": "list", "priority": 1, "supported_reasoning_levels": []map[string]any{{"effort": "high"}},
				"default_reasoning_level": "high", "context_window": 272000, "supported_in_api": true}}}))
			return
		}
		io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(summaryStream()...))
	}))
	t.Cleanup(up.Close)
	old := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = old })

	// as Pi's openai-completions sends it
	body := `{"model":"codex/gpt-6.2-astra","messages":[{"role":"system","content":"sys"},{"role":"user","content":"bucket the traces"}],"stream":true,"stream_options":{"include_usage":true},"store":false,"max_completion_tokens":32000,"reasoning_effort":"high","tools":[{"type":"function","function":{"name":"bash","parameters":{"type":"object"}}}]}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+TokenFor("pi"))
	req.Header.Set("Content-Type", "application/json")
	New().Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status %d: %.300s", rec.Code, rec.Body.String())
	}
	var think strings.Builder
	called := false
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok || data == "[DONE]" {
			continue
		}
		var c struct {
			Choices []struct {
				Delta struct {
					Reasoning string            `json:"reasoning_content"`
					Calls     []json.RawMessage `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		json.Unmarshal([]byte(data), &c)
		for _, ch := range c.Choices {
			if ch.Delta.Reasoning != "" && called {
				t.Errorf("reasoning %q after the tool call", ch.Delta.Reasoning)
			}
			think.WriteString(ch.Delta.Reasoning)
			called = called || len(ch.Delta.Calls) > 0
		}
	}
	if think.String() != wantSummary() {
		t.Errorf("reasoning_content %q, want %q", think.String(), wantSummary())
	}
	if !called {
		t.Errorf("no tool call given: %s", rec.Body.String())
	}
}
