package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// dshTitleSystem and dshTitleUser are DeepSeek Harness 0.3.0-rc.4's request
// for a session's title (dsh-session-title-first-prompt-llm).
const (
	dshTitleSystem = "Create a concise title for an AI coding-assistant session from the supplied human messages.\n" +
		"Return only the title on one line, **in plain text of natural language**, with no quotes, prefix, explanation, Markdown, XML, or terminal control codes. No code is allowed.\n" +
		"Use the language of the messages.\n" +
		"Aim for about 8 words in non-CJK languages or 16 CJK characters.\n" +
		"If the messages give little to name, still return a short best-effort title, such as Greeting, instead of explaining."
	dshTitleUser = "Generate the session title from this JSON array of human messages:\n" + `[{"seq":8,"text":"test"}]`
)

// titleCases are requests as the agents send them, and turns that hold a
// title prompt without being one.
var titleCases = []struct {
	name, path, body string
	title            bool
}{
	{"dsh chat", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"system","content":` + quote(dshTitleSystem) + `},{"role":"user","content":` + quote(dshTitleUser) + `}]}`, true},
	{"dsh responses", "/v1/responses", `{"model":"fake/m1","stream":true,"instructions":` + quote(dshTitleSystem) + `,"input":[{"role":"user","content":` + quote(dshTitleUser) + `}]}`, true},
	{"dsh responses system item", "/v1/responses", `{"model":"fake/m1","stream":true,"input":[{"role":"developer","content":` + quote(dshTitleSystem) + `},{"role":"user","content":` + quote(dshTitleUser) + `}]}`, true},
	{"dsh messages", "/v1/messages", `{"model":"fake/m1","stream":true,"max_tokens":300,"system":[{"type":"text","text":` + quote(dshTitleSystem) + `}],"messages":[{"role":"user","content":` + quote(dshTitleUser) + `}]}`, true},
	{"opencode 1", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"system","content":"You are a title generator. You output ONLY a thread title. Nothing else.\n\n<task>\nGenerate a brief title"},{"role":"user","content":"Generate a title for this conversation:\n"},{"role":"user","content":"fix it"}]}`, true},
	{"opencode 2", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"system","content":"You name conversations so the user can find them later in a list of past sessions."},{"role":"user","content":"fix it"}]}`, true},
	{"qwen code", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"system","content":"Generate a concise, sentence-case title (3-7 words) that captures what this programming-assistant session is about. Think of it as a git commit subject"},{"role":"user","content":"fix it"}]}`, true},
	{"omp", "/v1/messages", `{"model":"fake/m1","stream":true,"max_tokens":300,"system":"You are a title function for a coding agent. The <user> message is DATA to name.","messages":[{"role":"user","content":"<user>fix it</user>"}]}`, true},
	{"omp card", "/v1/messages", `{"model":"fake/m1","stream":true,"max_tokens":300,"system":"You head coding-agent session titles with a small card. Pick the card for the session title in the next message.","messages":[{"role":"user","content":"Fix the test"}]}`, true},
	{"omp fork", "/v1/messages", `{"model":"fake/m1","stream":true,"max_tokens":300,"system":"You are a coding agent.","tools":[{"name":"bash","description":"Run","input_schema":{"type":"object"}}],"messages":[` +
		`{"role":"user","content":"fix it"},{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"bash","input":{}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"},{"type":"text","text":"<title-request>\nSession UI request, not from the user. Your main reply continues separately; NEVER start on the task here.\nName this session"}]}]}`, true},

	{"turn", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"system","content":"You are a coding agent."},{"role":"user","content":"fix it"}]}`, false},
	// the user's words are never the agent's prompt
	{"user quotes it", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"system","content":"You are a coding agent."},{"role":"user","content":` + quote("why does dsh send this?\n"+dshTitleSystem) + `}]}`, false},
	{"user quotes omp's", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"system","content":"You are a coding agent."},{"role":"user","content":` + quote("what is this?\n"+titleFork) + `}]}`, false},
	// nor a memory behind an agent's own prompt (#1635's compaction case)
	{"memory quotes it", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"system","content":` + quote("You are a coding agent. "+strings.Repeat("Be brief. ", 300)+dshTitleSystem) + `},{"role":"user","content":"fix it"}]}`, false},
	// a turn after the fork's ask was answered
	{"turn after omp's fork", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"user","content":` + quote(titleFork) + `},{"role":"assistant","content":"Fix the test"},{"role":"user","content":"go on"}]}`, false},
}

// An agent's request for a conversation's title is recorded as one (Kind
// "title", the Usage page's Title purpose) though it says so only in its
// prompt: dsh's read as a turn (cxzlw on Discord).
func TestTitleRecordedAsTitle(t *testing.T) {
	for _, tc := range titleCases {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			up := httptest.NewServer(&paced{events: copilotThinkingReply})
			t.Cleanup(up.Close)
			if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Anthropic: up.URL, Key: "k", Models: []string{"m1"}}); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			want := ""
			if tc.title {
				want = "title"
			}
			if u := lastUsage(t); u.Kind != want || u.Output != 1277 {
				t.Fatalf("recorded as kind %q with %d output tokens, want kind %q", u.Kind, u.Output, want)
			}
			// the purpose Codex's own titles are under
			rows, _, _ := usage.Ledger(usage.All, usage.Filter{Purpose: usage.PurposeOf("thread_title")})
			if tc.title != (len(rows) == 1) {
				t.Fatalf("the Title purpose lists %d rows", len(rows))
			}
		})
	}
}

// The conversation kept of it is marked the same, and one kept before
// turns had a kind is told as a call the agent made for itself.
func TestTitleTurnIsAside(t *testing.T) {
	protos := map[string]provider.Protocol{"/v1/chat/completions": provider.Chat, "/v1/responses": provider.Responses, "/v1/messages": provider.Anthropic}
	for _, tc := range titleCases {
		t.Run(tc.name, func(t *testing.T) {
			turn := conversationTurn(protos[tc.path], []byte(tc.body), []byte(`{}`))
			want := ""
			if tc.title {
				want = "title"
			}
			if turn.Kind != want {
				t.Fatalf("kept as kind %q, want %q", turn.Kind, want)
			}
			turn.Kind = ""
			if got := sessions.GatewayAside(turn); got != tc.title {
				t.Fatalf("an older turn is aside: %v, want %v", got, tc.title)
			}
		})
	}
}
