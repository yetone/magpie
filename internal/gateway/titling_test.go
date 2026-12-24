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

// almaTitleSystem and the rest are Alma's: a chat's title (titleInstructions
// in server-go/internal/threadshttp/title.go), what is put behind it when
// the title is looked at again and when the user has instructions of their
// own, a board card's (g162_boardgo.go) and a saved excerpt's
// (g396_fromturns.go).
const (
	almaTitleSystem = "You are a helpful assistant that generates concise, descriptive titles for chat conversations.\n" +
		"Generate a short title (3-8 words) that captures the main topic or purpose of the conversation.\n" +
		"The title should be clear and informative, not generic.\n" +
		"IMPORTANT: The title MUST be in the same language as the user's message. If the user writes in Chinese, respond with a Chinese title. If the user writes in Japanese, respond with a Japanese title. If the user writes in English, respond with an English title. And so on for any other language.\n" +
		"Do NOT use quotes around the title.\n" +
		"Do NOT include any explanation, just output the title directly."
	almaTitleAgain = "\n\nThe conversation already has a title. If it still fits what the conversation is now mainly about, output the current title exactly as it is. Only when the main task or topic has clearly changed, output a new title."
	almaTitleOwn   = "\n\nThe user's own instructions for titles, which take precedence over the above:\nStart with an emoji."
	almaCardSystem = "You name tasks on a kanban board. Given what the task is, answer with a short title for its card (3-8 words) that says what is to be done.\n" +
		"The title MUST be in the same language as the task.\n" +
		"Do NOT use quotes around the title. Do NOT include any explanation, just output the title."
	almaExcerptSystem = "You name saved conversation excerpts. Reply with ONLY a short title (max 12 Chinese characters or 6 English words), no quotes, in the same language as the content."
	almaTitleUser     = "Generate a concise title for this conversation:\n\nuser: 今天几号\n\nassistant: 25 号\n\nThe user writes in Chinese: write the title in Chinese."
	almaTitleLater    = "Current title: 今天几号\n\nKeep it or give a new title for this conversation:\n\nuser: 今天几号"
	// its commit messages open alike and are no title
	almaCommitSystem = "You are a helpful assistant that generates concise git commit messages following the Conventional Commits specification."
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

	{"alma chat", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"system","content":` + quote(almaTitleSystem) + `},{"role":"user","content":` + quote(almaTitleUser) + `}]}`, true},
	{"alma responses", "/v1/responses", `{"model":"fake/m1","stream":true,"input":[{"role":"developer","content":` + quote(almaTitleSystem) + `},{"role":"user","content":[{"type":"input_text","text":` + quote(almaTitleUser) + `}]}]}`, true},
	{"alma messages", "/v1/messages", `{"model":"fake/m1","stream":true,"max_tokens":4096,"system":[{"type":"text","text":` + quote(almaTitleSystem) + `}],"messages":[{"role":"user","content":[{"type":"text","text":` + quote(almaTitleUser) + `}]}]}`, true},
	{"alma again", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"system","content":` + quote(almaTitleSystem+almaTitleAgain+almaTitleOwn) + `},{"role":"user","content":` + quote(almaTitleLater) + `}]}`, true},
	{"alma card", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"system","content":` + quote(almaCardSystem) + `},{"role":"user","content":"买牛奶"}]}`, true},
	{"alma excerpt", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"system","content":` + quote(almaExcerptSystem) + `},{"role":"user","content":"> 买牛奶"}]}`, true},
	{"alma commit", "/v1/chat/completions", `{"model":"fake/m1","stream":true,"messages":[{"role":"system","content":` + quote(almaCommitSystem) + `},{"role":"user","content":"diff"}]}`, false},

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
