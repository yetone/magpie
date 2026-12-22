package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// Claude Code's plan-mode notices as #10332 reports them: a session that
// starts in plan mode carries "Plan mode is active..." in a system turn
// before the first reply, and after ExitPlanMode's approval "## Exited
// Plan Mode..." comes in a system turn of its own, after the replies.
const (
	planEntryNotice = "# Environment\nSample environment.\n\nPlan mode is active. Do not edit. Call ExitPlanMode."
	planExitNotice  = "## Exited Plan Mode\n\nYou have exited plan mode. You can now make edits, run tools, and take actions."
)

// planFixture is #10332's synthetic conversation: a session in plan mode
// from the start (the entry notice in a system turn before the first
// reply), a Read call answered, ExitPlanMode called and its plan approved.
// withExit appends the exit notice's system turn, as the approved session
// carries it; later extends the conversation after it. The request goes
// to /v1/messages as the reporter sent it.
func planFixture(withExit bool, later ...string) string {
	msgs := []string{
		`{"role":"user","content":[{"type":"text","text":"Test task."}]}`,
		`{"role":"system","content":[{"type":"text","text":` + strconv.Quote(planEntryNotice) + `}]}`,
		`{"role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"Read","input":{}}]}`,
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1","content":"Read successful."}]}`,
		`{"role":"assistant","content":[{"type":"tool_use","id":"call_2","name":"ExitPlanMode","input":{}}]}`,
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_2","content":"User has approved your plan. You can now start coding."}]}`,
	}
	if withExit {
		msgs = append(msgs, `{"role":"system","content":[{"type":"text","text":`+strconv.Quote(planExitNotice)+`}]}`)
	}
	msgs = append(msgs, later...)
	return `{"model":"fixture/test-model","max_tokens":200,"stream":false,"system":"You are a local test.",` +
		`"tools":[{"name":"Read","description":"Mock read","input_schema":{"type":"object","properties":{}}},` +
		`{"name":"ExitPlanMode","description":"Request approval","input_schema":{"type":"object","properties":{}}}],` +
		`"messages":[` + strings.Join(msgs, ",") + `]}`
}

// planWords is a chat message's content, a string or text blocks, as its
// words.
func planWords(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return string(raw)
	}
	var words strings.Builder
	for _, b := range blocks {
		if b.Type == "text" {
			if words.Len() > 0 {
				words.WriteString("\n")
			}
			words.WriteString(b.Text)
		}
	}
	return words.String()
}

// planChatTurns reads a /v1/messages body the way the gateway does and
// takes the chat request it builds for a Chat upstream back: each
// message's role and its words.
func planChatTurns(t *testing.T, body string) []struct {
	Role    string
	Content string
} {
	t.Helper()
	r, err := parse(provider.Anthropic, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	out, err := build(provider.Chat, r, "m", "", false)
	if err != nil {
		t.Fatal(err)
	}
	var q struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(out, &q); err != nil {
		t.Fatal(err)
	}
	turns := make([]struct {
		Role    string
		Content string
	}, 0, len(q.Messages))
	for _, m := range q.Messages {
		turns = append(turns, struct {
			Role    string
			Content string
		}{m.Role, planWords(m.Content)})
	}
	return turns
}

// planSystem is the chat request's leading system message, the prompt the
// stale plan notice sat in.
func planSystem(t *testing.T, body string) string {
	t.Helper()
	turns := planChatTurns(t, body)
	if len(turns) == 0 || turns[0].Role != "system" {
		t.Fatalf("no leading system message: %+v", turns)
	}
	return turns[0].Content
}

// A session that starts in plan mode keeps its entry notice in the system
// prompt (responseInstructions folds a system turn before the first reply
// there), and the exit notice after the approval reached the model only as
// a reminder in its turn: the prompt went on saying "Plan mode is active.
// Do not edit.", and the model called ExitPlanMode again and again without
// starting (#10332). The exit notice's own words take the entry notice's
// place in the prompt, as latestModeInSystem keeps Codex's latest
// collaboration mode there; the notice stays in its turn as a reminder too,
// and the calls stay paired with their results.
func TestExitedPlanModeSupersedesTheStaleNotice(t *testing.T) {
	body := planFixture(true)
	sys := planSystem(t, body)
	if strings.Contains(sys, "Plan mode is active") {
		t.Fatalf("the system prompt still carries the stale plan notice after the exit: %q", sys)
	}
	if !strings.Contains(sys, "## Exited Plan Mode") || !strings.Contains(sys, "You have exited plan mode") {
		t.Fatalf("the system prompt does not carry the exit notice: %q", sys)
	}
	if !strings.Contains(sys, "You are a local test.") || !strings.Contains(sys, "Sample environment.") {
		t.Fatalf("the system prompt lost its other instructions: %q", sys)
	}
	// the exit notice stays where it was made, as a reminder in its turn
	turns := planChatTurns(t, body)
	reminded := false
	for _, m := range turns {
		if m.Role == "user" && strings.Contains(m.Content, "<system-reminder>") && strings.Contains(m.Content, planExitNotice) {
			reminded = true
		}
	}
	if !reminded {
		t.Fatalf("the exit notice left its turn: %+v", turns)
	}
	// the calls stay paired with their results
	out, err := parse(provider.Anthropic, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := build(provider.Chat, out, "m", "", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"call_1", "call_2"} {
		if !strings.Contains(string(chat), `"tool_call_id":"`+id+`"`) {
			t.Fatalf("the result of %s lost its call: %s", id, chat)
		}
	}
	// a tool round after the exit does not bring the stale notice back
	sys = planSystem(t, planFixture(true,
		`{"role":"assistant","content":[{"type":"tool_use","id":"call_3","name":"Read","input":{}}]}`,
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_3","content":"File read."}]}`))
	if strings.Contains(sys, "Plan mode is active") || !strings.Contains(sys, "Exited Plan Mode") {
		t.Fatalf("a tool round after the exit changed the system prompt: %q", sys)
	}
}

// A session still planning, its exit notice nowhere in sight, keeps the
// entry notice in its system prompt (#10332's regression: the supersede
// is the exit's to make).
func TestPlanModeNoticeStaysWithoutTheExit(t *testing.T) {
	sys := planSystem(t, planFixture(false))
	if !strings.Contains(sys, "Plan mode is active. Do not edit.") {
		t.Fatalf("the planning session lost its plan notice: %q", sys)
	}
	if strings.Contains(sys, "Exited Plan Mode") {
		t.Fatalf("the planning session was told of an exit: %q", sys)
	}
}

// After the exit, a turn back in plan mode restores the notice the prompt
// carried: the prompt is as it was, and the entry notice reaches the model
// in its turn as a reminder, as a session that entered plan mode after its
// first reply has it (#10332's regression).
func TestPlanModeNoticeRestoredOnReEntry(t *testing.T) {
	body := planFixture(true,
		`{"role":"assistant","content":[{"type":"text","text":"Plan approved. Starting."}]}`,
		`{"role":"system","content":[{"type":"text","text":`+strconv.Quote(planEntryNotice)+`}]}`,
		`{"role":"user","content":[{"type":"text","text":"Plan the next step."}]}`,
	)
	sys := planSystem(t, body)
	if !strings.Contains(sys, "Plan mode is active. Do not edit.") {
		t.Fatalf("the re-entered session lost its plan notice: %q", sys)
	}
	if strings.Contains(sys, "Exited Plan Mode") {
		t.Fatalf("the re-entered session is still told the exit stands: %q", sys)
	}
	turns := planChatTurns(t, body)
	reminded := false
	for _, m := range turns {
		if m.Role == "user" && strings.Contains(m.Content, "<system-reminder>") && strings.Contains(m.Content, planEntryNotice) {
			reminded = true
		}
	}
	if !reminded {
		t.Fatalf("the re-entry notice left its turn: %+v", turns)
	}
}

// The same words a user's message or a tool's output quotes say nothing of
// the mode: only a system turn's own words switch it (#10332). The
// planning session keeps its notice.
func TestQuotedExitNoticeSwitchesNothing(t *testing.T) {
	for _, later := range [][]string{
		{`{"role":"user","content":[{"type":"text","text":"The log said ` + "`## Exited Plan Mode`" + `. What now?"}]}`},
		{`{"role":"assistant","content":[{"type":"tool_use","id":"call_3","name":"Read","input":{}}]}`,
			`{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_3","content":"plan.md: ## Exited Plan Mode"}]}`},
	} {
		sys := planSystem(t, planFixture(false, later...))
		if !strings.Contains(sys, "Plan mode is active. Do not edit.") {
			t.Fatalf("a quoted exit notice switched the mode: %q", sys)
		}
	}
}

// planRecorder is a Chat upstream that records what it was sent.
type planRecorder struct {
	sent []string
}

func (u *planRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	u.sent = append(u.sent, string(b))
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, chatOK)
}

// The reporter's mock path: POST /v1/messages to the gateway, a Chat
// upstream records what it was sent. The approved session's upstream
// request carries the exit notice in its system message, no longer the
// stale plan notice.
func TestExitedPlanModeReachesTheChatUpstreamSuperseded(t *testing.T) {
	fresh(t)
	up := &planRecorder{}
	h := httptest.NewServer(up)
	t.Cleanup(h.Close)
	p := provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}}
	p.Chat = h.URL + "/v1"
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	s := New()
	body := strings.Replace(planFixture(true), `"model":"fixture/test-model"`, `"model":"a/m"`, 1)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if len(up.sent) < 1 {
		t.Fatalf("the chat upstream saw no request")
	}
	var q struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(up.sent[0]), &q); err != nil {
		t.Fatal(err)
	}
	if len(q.Messages) == 0 || q.Messages[0].Role != "system" {
		t.Fatalf("no leading system message reached the upstream: %s", up.sent[0])
	}
	sys := planWords(q.Messages[0].Content)
	if strings.Contains(sys, "Plan mode is active") {
		t.Fatalf("the upstream's system message still carries the stale plan notice: %q", sys)
	}
	if !strings.Contains(sys, "## Exited Plan Mode") || !strings.Contains(sys, "You have exited plan mode") {
		t.Fatalf("the upstream's system message does not carry the exit notice: %q", sys)
	}
}

// Every face that folds a system turn before the first reply into the
// system prompt (responseInstructions) carries the exit notice there once
// the plan is approved, not the stale entry notice: Responses'
// instructions, Gemini's and Code Assist's systemInstruction, and an
// Anthropic body built from the conversation (#10332).
func TestExitedPlanModeOnEveryTranslatedFace(t *testing.T) {
	for _, tc := range []struct {
		face provider.Protocol
		sys  func(b []byte) string
	}{
		{provider.Responses, func(b []byte) string { return gjsonGet(b, "instructions") }},
		{provider.Gemini, func(b []byte) string { return gjsonGet(b, "systemInstruction.parts.#.text") }},
		{provider.Anthropic, func(b []byte) string {
			if gjson.GetBytes(b, "system").IsArray() {
				return gjsonGet(b, "system.#.text")
			}
			return gjsonGet(b, "system")
		}},
	} {
		t.Run(string(tc.face), func(t *testing.T) {
			for _, exit := range []bool{true, false} {
				r, err := parse(provider.Anthropic, []byte(planFixture(exit)))
				if err != nil {
					t.Fatal(err)
				}
				out, err := build(tc.face, r, "m", "", false)
				if err != nil {
					t.Fatal(err)
				}
				sys := tc.sys(out)
				if !strings.Contains(sys, "You are a local test.") || !strings.Contains(sys, "Sample environment.") {
					t.Errorf("the system prompt lost its other instructions: %q", sys)
				}
				if exit && (strings.Contains(sys, "Plan mode is active") || !strings.Contains(sys, "You have exited plan mode")) {
					t.Errorf("the approved session's system prompt is %q", sys)
				}
				if !exit && (!strings.Contains(sys, "Plan mode is active. Do not edit.") || strings.Contains(sys, "Exited Plan Mode")) {
					t.Errorf("the planning session's system prompt is %q", sys)
				}
			}
		})
	}
}

// A Messages upstream that refuses a system turn inside messages has the
// turns before the first reply moved into its top-level system
// (withSystemOnTop): once the plan is approved, the exit notice's words
// stand there in the entry notice's place, the block keeping its
// cache_control (#10332). A planning session's body is as before.
func TestExitedPlanModeOnTopSystemOfAMessagesUpstream(t *testing.T) {
	body := strings.Replace(planFixture(true),
		`"text":`+strconv.Quote(planEntryNotice)+`}`,
		`"text":`+strconv.Quote(planEntryNotice)+`,"cache_control":{"type":"ephemeral"}}`, 1)
	out := withSystemOnTop([]byte(body))
	sys := gjsonGet(out, "system.#.text")
	if strings.Contains(sys, "Plan mode is active") || !strings.Contains(sys, "You have exited plan mode") ||
		!strings.Contains(sys, "Sample environment.") || !strings.Contains(sys, "You are a local test.") {
		t.Fatalf("the top-level system after the exit is %q", sys)
	}
	if gjsonGet(out, "system.1.cache_control.type") != "ephemeral" {
		t.Fatalf("the moved block lost its cache mark: %s", out)
	}
	if !strings.Contains(string(out), "<system-reminder>\\n"+strings.ReplaceAll(planExitNotice, "\n", "\\n")) {
		t.Fatalf("the exit notice left its turn: %s", out)
	}
	planning := withSystemOnTop([]byte(planFixture(false)))
	if sys := gjsonGet(planning, "system.#.text"); !strings.Contains(sys, "Plan mode is active. Do not edit.") {
		t.Fatalf("the planning session lost its plan notice: %q", sys)
	}
}

// Only a system turn's words that start a line are its own notice: a
// system turn that names the notices inside a line (a file it quotes, a
// note about them) switches nothing, and neither does an exit notice when
// the entry notice reached the prompt nowhere (it came after the first
// reply, so it is told in its turn already).
func TestPlanModeNoticeMidLineOrUnseenSwitchesNothing(t *testing.T) {
	quoted := `{"role":"system","content":[{"type":"text","text":"plan.md changed: it now says ## Exited Plan Mode"}]}`
	if sys := planSystem(t, planFixture(false, quoted)); !strings.Contains(sys, "Plan mode is active. Do not edit.") {
		t.Fatalf("an exit notice inside a line switched the mode: %q", sys)
	}
	late := strings.Replace(planFixture(true), strconv.Quote(planEntryNotice), strconv.Quote("# Environment\nSample environment."), 1)
	late = strings.Replace(late, `{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1"`,
		`{"role":"system","content":[{"type":"text","text":`+strconv.Quote("Plan mode is active. Do not edit.")+`}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_1"`, 1)
	if sys := planSystem(t, late); sys != "You are a local test.\n\n# Environment\nSample environment." {
		t.Fatalf("a session that entered plan mode after its first reply had its system prompt changed: %q", sys)
	}
}

// The entry notice's place runs to the end of its own text block: a block
// after it in the same system turn stays in the system prompt as it was.
func TestExitedPlanModeKeepsTheTurnsOtherBlocks(t *testing.T) {
	body := strings.Replace(planFixture(true),
		`{"type":"text","text":`+strconv.Quote(planEntryNotice)+`}`,
		`{"type":"text","text":`+strconv.Quote(planEntryNotice)+`},{"type":"text","text":"\nKeep answers short."}`, 1)
	want := "You are a local test.\n\n# Environment\nSample environment.\n\n" + planExitNotice + "\nKeep answers short."
	if sys := planSystem(t, body); sys != want {
		t.Fatalf("system prompt %q, want %q", sys, want)
	}
}

// Claude Code's other words for plan mode being back, after an exit, leave
// the prompt as it was: the re-entry notice and the short notice it
// repeats while planning.
func TestPlanModeBackInOtherWords(t *testing.T) {
	for _, back := range []string{
		"## Re-entering Plan Mode\nYou are returning to plan mode after having previously exited it.",
		"Plan mode still active (see full instructions earlier in conversation). Read-only except plan file (plan.md).",
	} {
		body := planFixture(true,
			`{"role":"assistant","content":[{"type":"text","text":"Starting."}]}`,
			`{"role":"system","content":[{"type":"text","text":`+strconv.Quote(back)+`}]}`,
			`{"role":"user","content":[{"type":"text","text":"Plan again."}]}`)
		if sys := planSystem(t, body); sys != "You are a local test.\n\n"+planEntryNotice {
			t.Fatalf("%q: the re-entered session's system prompt is %q", back, sys)
		}
	}
}

// gjsonGet is the path's value in b, an array's members joined by lines.
func gjsonGet(b []byte, path string) string {
	v := gjson.GetBytes(b, path)
	if v.IsArray() {
		var s []string
		for _, m := range v.Array() {
			s = append(s, m.String())
		}
		return strings.Join(s, "\n")
	}
	return v.String()
}

// A user who pastes Claude Code's exit notice whole, at the start of their
// message, switches nothing either: only a system or developer turn's own
// words do.
func TestUsersPastedExitNoticeSwitchesNothing(t *testing.T) {
	pasted := `{"role":"user","content":[{"type":"text","text":` + strconv.Quote(planExitNotice) + `}]}`
	if sys := planSystem(t, planFixture(false, pasted)); sys != "You are a local test.\n\n"+planEntryNotice {
		t.Fatalf("a user's pasted exit notice switched the mode: %q", sys)
	}
	if sys := gjsonGet(withSystemOnTop([]byte(planFixture(false, pasted))), "system.#.text"); sys != "You are a local test.\n"+planEntryNotice {
		t.Fatalf("a user's pasted exit notice switched the mode on top: %q", sys)
	}
}
