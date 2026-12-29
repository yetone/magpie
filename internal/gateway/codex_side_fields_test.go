package gateway

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A title, a summary or a commit message is handed back as the JSON its
// request's schema asks for, and a field the model left out is given the
// title. The caller writes the schema: a request of 169 KB that requires
// 20,000 fields was answered with a title of 2 KB as 115 MB.
func TestSideAnswerFillsInAFewFields(t *testing.T) {
	const names, words = 20_000, 2_000
	var required strings.Builder
	for i := range names {
		fmt.Fprintf(&required, `,"f%d"`, i)
	}
	for _, c := range []struct{ source, field string }{
		{"thread_title", "title"}, {"thread_summary", "summary"}, {"commit_message", "message"},
	} {
		t.Run(c.source, func(t *testing.T) {
			setup(t, provider.Chat, &fake{t: t, reply: sse(
				`data: {"id":"c1","choices":[{"index":0,"delta":{"content":"`+strings.Repeat("t", words)+`"}}]}`,
				`data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":30,"completion_tokens":4}}`,
				`data: [DONE]`)})
			body := `{"model":"fake/m1","stream":true,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"fixed the login bug"}]}],` +
				`"text":{"format":{"type":"json_schema","name":"codex_output_schema","strict":true,"schema":{"type":"object","required":["` + c.field + `"` + required.String() + `]}}}}`
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
			req.Header.Set("session_id", "side-thread")
			req.Header.Set("x-codex-turn-metadata", `{"thread_source":"`+c.source+`"}`)
			New().Handler().ServeHTTP(rec, req)
			t.Logf("%d bytes asked, %d answered", len(body), rec.Body.Len())
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), `\"`+c.field+`\":\"ttt`) || !strings.Contains(rec.Body.String(), `\"f1\":\"ttt`) {
				t.Fatalf("answered %d %.300s", rec.Code, rec.Body)
			}
			if rec.Body.Len() > 1<<20 {
				t.Errorf("a request of %d bytes was answered with %d MB", len(body), rec.Body.Len()>>20)
			}
		})
	}
}
