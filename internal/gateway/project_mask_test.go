package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// A request of a project the user sends unmasked goes as written, and any
// that can't be told to be of one is masked as every other is (#10565).

const projectWord = "acmecorp" // the user's own word to mask

const projectAsk = "a note about " + projectWord

// projectBench is a gateway with masking on, a vendor speaking all three
// protocols, "fake/m1", and folders: dir is listed, beside is not.
type projectBench struct {
	*testing.T
	s           *Server
	dir, beside string
	url         string // the vendor's

	mu    sync.Mutex
	got   string // what the vendor was sent last
	calls int
	reply string // what the vendor says, "done" when empty
	told  string // what the agent was told last
}

func newProjectBench(t *testing.T) *projectBench {
	t.Helper()
	fresh(t)
	noRests()
	t.Cleanup(noRests)
	b := &projectBench{T: t, s: New()}
	root := testenv.TempDir(t)
	b.dir, b.beside = filepath.Join(root, "app"), filepath.Join(root, "app2")
	for _, dir := range []string{b.dir, b.beside} {
		if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	up := httptest.NewServer(http.HandlerFunc(b.serve))
	t.Cleanup(up.Close)
	b.url = up.URL
	b.vendor("fake", "m1", false)
	b.list(b.dir)
	t.Cleanup(func() { settings.Save(settings.Settings{}) })
	return b
}

// vendor saves b's vendor as the provider id with the one model.
func (b *projectBench) vendor(id, model string, unredacted bool) {
	b.Helper()
	if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k", Models: []string{model},
		Chat: b.url + "/v1", Responses: b.url + "/v1", Anthropic: b.url, Unredacted: unredacted}); err != nil {
		b.Fatal(err)
	}
}

// list saves the projects sent unmasked, with masking on.
func (b *projectBench) list(dirs ...string) {
	b.Helper()
	if err := settings.Save(settings.Settings{Redact: true, RedactWords: []string{projectWord}, UnmaskedProjects: dirs}); err != nil {
		b.Fatal(err)
	}
}

func (b *projectBench) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	b.mu.Lock()
	b.got, b.calls = string(body), b.calls+1
	say := b.reply
	b.mu.Unlock()
	if say == "" {
		say = "done"
	}
	if strings.HasSuffix(r.URL.Path, "/count_tokens") {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"input_tokens":7}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	switch q := string(mustJSON(say)); {
	case strings.HasSuffix(r.URL.Path, "/chat/completions"):
		io.WriteString(w, sse(
			`data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":`+q+`}}]}`,
			`data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`,
			`data: [DONE]`))
	case strings.HasSuffix(r.URL.Path, "/messages"):
		io.WriteString(w, "event: message_start\n"+sse(`data: {"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","model":"m1","content":[],"usage":{"input_tokens":3,"output_tokens":0}}}`)+
			"event: content_block_start\n"+sse(`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)+
			"event: content_block_delta\n"+sse(`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":`+q+`}}`)+
			"event: content_block_stop\n"+sse(`data: {"type":"content_block_stop","index":0}`)+
			"event: message_delta\n"+sse(`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`)+
			"event: message_stop\n"+sse(`data: {"type":"message_stop"}`))
	default:
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"m1"}}`,
			`data: {"type":"response.output_item.added","output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","content":[]}}`,
			`data: {"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"content_index":0,"delta":`+q+`}`,
			`data: {"type":"response.output_item.done","output_index":0,"item":{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"output_text","text":`+q+`}]}}`,
			`data: {"type":"response.completed","response":{"id":"r1","output":[{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"output_text","text":`+q+`}]}],"usage":{"input_tokens":7,"output_tokens":1}}}`))
	}
}

// ask sends body to path as an agent on this computer does, each of with
// changing the request, and is whether the vendor was sent it as written.
// A request that didn't reach the vendor with the ask in it, written or
// masked, fails the test: it says nothing.
func (b *projectBench) ask(path, body string, with ...func(*http.Request)) (whole bool) {
	b.Helper()
	return b.askOf(b.s.Handler().ServeHTTP, path, body, with...)
}

func (b *projectBench) askOf(serve http.HandlerFunc, path, body string, with ...func(*http.Request)) (whole bool) {
	b.Helper()
	b.mu.Lock()
	b.got = ""
	before := b.calls
	b.mu.Unlock()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:51000"
	for _, f := range with {
		f(req)
	}
	rec := httptest.NewRecorder()
	serve(rec, req)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.told = rec.Body.String()
	if rec.Code != 200 || b.calls != before+1 || !strings.Contains(b.got, "a note about ") {
		b.Fatalf("%s: %d %s; the vendor was asked %d times, last %.400s", path, rec.Code, rec.Body, b.calls-before, b.got)
	}
	return strings.Contains(b.got, projectWord)
}

// route is the last request's.
func (b *projectBench) route() *Route {
	b.s.trace.mu.Lock()
	defer b.s.trace.mu.Unlock()
	r := *b.s.trace.routes[len(b.s.trace.routes)-1]
	return &r
}

func withHeader(kv ...string) func(*http.Request) {
	return func(r *http.Request) {
		for i := 0; i+1 < len(kv); i += 2 {
			r.Header.Set(kv[i], kv[i+1])
		}
	}
}

func fromAddr(addr string) func(*http.Request) {
	return func(r *http.Request) { r.RemoteAddr = addr }
}

func asCaller(who access.Identity) func(*http.Request) {
	return func(r *http.Request) { *r = *r.WithContext(access.WithIdentity(r.Context(), who)) }
}

func inSession(id string) func(*http.Request) { return withHeader("x-session-id", id) }

// piIn is a Chat request whose instructions say the folder as Pi's do, ""
// for none, with these turns before the ask.
func piIn(dir string, turns ...any) string {
	system := "You are an expert coding assistant."
	if dir != "" {
		system += "\nCurrent working directory: " + dir
	}
	ms := append([]any{map[string]any{"role": "system", "content": system}}, turns...)
	ms = append(ms, map[string]any{"role": "user", "content": projectAsk})
	return string(mustJSON(map[string]any{"model": "fake/m1", "stream": true, "messages": ms}))
}

// codexIn is Codex's turn of model in the folder dir, "" for one that says
// none, with these items after the ask.
func codexIn(model, dir string, more ...any) string {
	said := func(text string) any {
		return map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": text}}}
	}
	in := []any{}
	if dir != "" {
		in = append(in, said("<environment_context>\n  <cwd>"+dir+"</cwd>\n</environment_context>"))
	}
	in = append(append(in, said(projectAsk)), more...)
	return string(mustJSON(map[string]any{"model": model, "stream": true, "input": in}))
}

// codexAs is the headers of a turn of Codex's conversation id.
func codexAs(id, metadata string) func(*http.Request) {
	return withHeader("session_id", id, "x-codex-turn-metadata", metadata)
}

// signedIn is a request on Codex's own ChatGPT sign-in.
func signedIn(r *http.Request) {
	withHeader("Authorization", "Bearer chatgpt-token", "chatgpt-account-id", "acct-1")(r)
}

func projectUser(text string) any { return map[string]any{"role": "user", "content": text} }

// recordedIn is an agent's request kept in testdata, with dir for the folder
// it was made in (was) and the ask as its last turn.
func recordedIn(t *testing.T, file, was, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", filepath.FromSlash(file)))
	if err != nil {
		t.Fatal(err)
	}
	if was == "" { // as its <cwd> has it
		_, after, _ := strings.Cut(string(b), "<cwd>")
		was, _, _ = strings.Cut(after, "</cwd>")
	}
	quoted := strings.Trim(string(mustJSON(dir)), `"`)
	if n := strings.Count(string(b), was); n == 0 {
		t.Fatalf("%s doesn't name %s", file, was)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(strings.ReplaceAll(string(b), was, quoted)), &body); err != nil {
		t.Fatal(err)
	}
	body["model"] = "fake/m1"
	if in, ok := body["input"].([]any); ok {
		body["input"] = append(in, map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": projectAsk}}})
	} else {
		body["messages"] = append(body["messages"].([]any), projectUser(projectAsk))
	}
	return string(mustJSON(body))
}

// Each agent's own statement of its folder, as it sends it on each wire.
func TestProjectGoesAsWrittenForEachAgent(t *testing.T) {
	for _, c := range []struct{ name, path, file, was string }{
		{"Claude Code", "/v1/messages", "workdir/claude-code-2.1.296.json", `/Users/me/work/proj/a&b &lt;c&gt; 中文`},
		{"Codex", "/v1/responses", "workdir/codex-0.162.0.json", `/Users/me/work/proj/a&amp;b &lt;c&gt; 中文`},
		{"Codex, its lite form", "/v1/responses", "workdir/codex-0.169.0-v2-lite.json", ""},
		{"Pi", "/v1/chat/completions", "workdir/pi-1.1.0.json", `/Users/me/work/proj/My Proj`},
		{"OpenCode, Chat", "/v1/chat/completions", "opencode2_chat_tools.json", `/home/user/proj`},
		{"OpenCode, Responses", "/v1/responses", "opencode2_responses_tools.json", `/home/user/proj`},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newProjectBench(t)
			for _, d := range []struct {
				says, dir string
				whole     bool
			}{
				{"the project", b.dir, true},
				{"a folder in it", filepath.Join(b.dir, "src"), true},
				{"a folder whose name starts the same", b.beside, false},
				{"no folder here", filepath.Join(b.dir, "gone"), false},
			} {
				if got := b.ask(c.path, recordedIn(t, c.file, c.was, d.dir)); got != d.whole {
					t.Errorf("%s: sent as written %v, want %v", d.says, got, d.whole)
				}
			}
			b.list()
			if b.ask(c.path, recordedIn(t, c.file, c.was, b.dir)) {
				t.Error("with nothing listed the request went as written")
			}
		})
	}
}

// Whatever leaves a doubt of the folder masks.
func TestProjectInDoubtIsMasked(t *testing.T) {
	b := newProjectBench(t)
	other := testenv.TempDir(t)
	link, out := filepath.Join(other, "link"), filepath.Join(b.dir, "out")
	canLink := os.Symlink(b.dir, link) == nil && os.Symlink(b.beside, out) == nil
	b.list(b.dir, other)
	env := func(dir string) string {
		return "<env>\n  Working directory: " + dir + "\n  Is directory a git repo: yes\n</env>"
	}
	reminder := func(dir string) string {
		return "<system-reminder>\n# Environment\n - Primary working directory: " + dir + "\n</system-reminder>"
	}
	again := func(n int) string { // the same folder, written n ways
		says := b.dir
		for i := 1; i < n; i++ {
			says += "\nCurrent working directory: " + b.dir + strings.Repeat("/", i)
		}
		return says
	}
	tool := func(text string) []any {
		return []any{
			map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{"id": "t1", "type": "function", "function": map[string]any{"name": "read", "arguments": "{}"}}}},
			map[string]any{"role": "tool", "tool_call_id": "t1", "content": text},
		}
	}
	for _, c := range []struct {
		name  string
		body  string
		whole bool
	}{
		{"said by the agent", piIn(b.dir), true},
		{"no folder", piIn(""), false},
		{"not a whole path", piIn("app"), false},
		{"up and out of it", piIn(b.dir + string(filepath.Separator) + ".." + string(filepath.Separator) + "app2"), false},
		{"up and back into it", piIn(b.beside + string(filepath.Separator) + ".." + string(filepath.Separator) + "app"), true},
		{"a stranger's share", piIn(`\\host\share\app`), false},
		{"a line the user pasted", piIn("", projectUser("Working directory: "+b.dir)), false},
		{"Claude Code's line the user pasted", piIn("", projectUser(" - Primary working directory: "+b.dir)), false},
		{"a block the user pasted", piIn("", projectUser(env(b.dir))), false},
		{"a tag the user pasted", piIn("", projectUser("<cwd>"+b.dir+"</cwd>")), false},
		{"another agent's reminder", piIn("", projectUser(reminder(b.dir))), false},
		{"a tool's answer", piIn("", tool("<cwd>"+b.dir+"</cwd>")...), false},
		{"the model's words", piIn("", projectUser("where?"), map[string]any{"role": "assistant", "content": "<cwd>" + b.dir + "</cwd>"}), false},
		{"another folder beside the agent's", piIn(b.dir, projectUser(env(b.beside))), false},
		{"another project of the list beside the agent's", piIn(b.dir, projectUser(env(other))), false},
		{"a folder of the same project beside the agent's", piIn(b.dir, projectUser(env(filepath.Join(b.dir, "src")))), true},
		{"another folder in a tool's answer", piIn(b.dir, tool(env(b.beside))...), true},
		{"another folder in the model's words", piIn(b.dir, projectUser("where?"), map[string]any{"role": "assistant", "content": env(b.beside)}), true},
		{"as many folders as are kept", piIn(again(foldersMax)), true},
		{"more folders than are kept", piIn(again(foldersMax + 1)), false},
		{"a long way round to it", piIn(b.dir + strings.Repeat("/src/..", 100)), true},
		{"a longer way than is kept", piIn(b.dir + strings.Repeat("/src/..", 600)), false},
		{"moved out, as a later instruction says", piIn(b.dir, map[string]any{"role": "system", "content": "Current working directory: " + b.beside}), false},
	} {
		if got := b.ask("/v1/chat/completions", c.body); got != c.whole {
			t.Errorf("%s: sent as written %v, want %v", c.name, got, c.whole)
		}
	}
	if canLink {
		if !b.ask("/v1/chat/completions", piIn(link)) {
			t.Error("a link to the project was masked")
		}
		if b.ask("/v1/chat/completions", piIn(out)) {
			t.Error("a link out of the project went as written")
		}
	}

	// a listed folder that is gone matches nothing, and stays listed
	gone := filepath.Join(other, "gone")
	b.list(gone)
	if b.ask("/v1/chat/completions", piIn(gone)) {
		t.Error("a folder that is gone went as written")
	}
	if got := settings.Load().UnmaskedProjects; !slices.Equal(got, []string{gone}) {
		t.Errorf("the list after it: %q", got)
	}
}

// Only this computer's own agents, as its user: who asks decides before what
// the request says.
func TestProjectOnlyForThisComputersUser(t *testing.T) {
	b := newProjectBench(t)
	body := piIn(b.dir)
	own, _ := usage.Computer()
	if !usage.ValidComputer(own) {
		t.Fatalf("this computer's id is %q", own)
	}
	for _, c := range []struct {
		name  string
		with  func(*http.Request)
		whole bool
	}{
		{"no key", func(*http.Request) {}, true},
		{"an agent's own name", withHeader("Authorization", "Bearer "+TokenFor("pi")), true},
		{"magpie's own sharing key", asCaller(access.Identity{KeyID: "d", Default: true}), true},
		{"another computer", fromAddr("192.0.2.7:51000"), false},
		{"another computer with the sharing key", func(r *http.Request) {
			fromAddr("192.0.2.7:51000")(r)
			asCaller(access.Identity{KeyID: "d", Default: true})(r)
		}, false},
		{"through a proxy or tunnel", withHeader("X-Forwarded-For", "203.0.113.9"), false},
		{"a key the user made", asCaller(access.Identity{KeyID: "app", KeyName: "App"}), false},
		{"another magpie", withHeader("User-Agent", "magpie/1", AgentHeader, "pi", ViaHeader, "office"), false},
		{"another magpie on this computer", withHeader("User-Agent", "magpie/1", AgentHeader, "pi", ViaHeader, "office", ViaIDHeader, own), false},
		{"an agent a magpie says it masked for", withHeader("User-Agent", "magpie/1", MaskedAsHeader, "x"), false},
		{"one a magpie says it masked, as the agent's own", withHeader("Authorization", "Bearer "+TokenFor("pi"), "User-Agent", "magpie/1", MaskedAsHeader, "x"), false},
		{"magpie's own router", withHeader("User-Agent", RouterAgent), false},
		{"magpie's own search", withHeader("User-Agent", SearchAgent), false},
		{"magpie's own image reading", withHeader("User-Agent", VisionAgent), false},
		{"an agent set to be masked", asCaller(access.Identity{Redact: access.RedactOn}), false},
	} {
		if got := b.ask("/v1/chat/completions", body, c.with); got != c.whole {
			t.Errorf("%s: sent as written %v, want %v", c.name, got, c.whole)
		}
	}
	if err := access.SetAgentRedact("pi", access.RedactOn); err != nil {
		t.Fatal(err)
	}
	if b.ask("/v1/chat/completions", body, withHeader("Authorization", "Bearer "+TokenFor("pi"))) {
		t.Error("an agent set to always be masked went as written")
	}
}

// What magpie asks of its own while it serves the request is no agent's.
func TestProjectNotForMagpiesOwnAsks(t *testing.T) {
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	if isAgentSent(r) {
		t.Error("a request nothing is known of counts as an agent's")
	}
	if on := agentTurn(r); !isAgentSent(on) || isAgentSent(on.WithContext(ownAsk(on.Context()))) {
		t.Error("an agent's turn, or an ask made for it, is told wrong")
	}
	if on := r.WithContext(agentSent(r.Context())); !isAgentSent(on) || isAgentTurn(on) || isAgentSent(on.WithContext(ownAsk(on.Context()))) {
		t.Error("a side request of an agent's, or an ask made for it, is told wrong")
	}

	b := newProjectBench(t)
	for _, c := range []struct {
		name  string
		as    func(*http.Request) *http.Request
		whole bool
	}{
		{"the agent's turn", agentTurn, true},
		{"an ask made for it", func(r *http.Request) *http.Request {
			on := agentTurn(r)
			return on.WithContext(ownAsk(on.Context()))
		}, false},
		{"one nothing is known of", func(r *http.Request) *http.Request { return r }, false},
	} {
		body := piIn(b.dir)
		got := b.askOf(func(w http.ResponseWriter, r *http.Request) {
			b.s.serve(w, c.as(r), provider.Chat, []byte(body))
		}, "/v1/chat/completions", body, inSession("one"))
		if got != c.whole {
			t.Errorf("%s: sent as written %v, want %v", c.name, got, c.whole)
		}
	}
}

// settings.json that can't be read whole says nothing of what may go
// unmasked, though its last good generation, which magpie goes on with, has
// the project listed.
func TestProjectMaskedWithSettingsUnreadable(t *testing.T) {
	b := newProjectBench(t)
	b.list(b.dir) // saved over itself: the last good generation
	secret := "my key is " + unmaskedKey
	body := strings.ReplaceAll(piIn(b.dir), projectAsk, projectAsk+", "+secret)
	if !b.ask("/v1/chat/completions", body) {
		t.Fatal("the project was masked with its settings whole")
	}
	was, err := os.ReadFile(settings.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings.Path(), was[:len(was)-3], 0o600); err != nil {
		t.Fatal(err)
	}
	filememo.Forget()
	if st := settings.Ref(); !st.Redact || len(st.UnmaskedProjects) != 1 {
		t.Fatalf("not the last good generation: masking %v, projects %q", st.Redact, st.UnmaskedProjects)
	}
	b.ask("/v1/chat/completions", body)
	if b.mu.Lock(); strings.Contains(b.got, unmaskedKey) {
		t.Errorf("with settings.json cut short the key went as written: %.300s", b.got)
	}
	b.mu.Unlock()
}

// A group, or a model in one, set to always be masked is masked whatever the
// project, wherever the request may reach it; any other goes as the project
// says, a provider set to nothing among them.
func TestProjectYieldsToAGroupAlwaysMasked(t *testing.T) {
	b := newProjectBench(t)
	near, err := provider.Find("fake")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"spare", "other"} {
		p := *near
		p.ID, p.Name = id, id
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	group := func(id, redact string, members ...string) {
		t.Helper()
		if redact == "" {
			redact = provider.RedactFollow
		}
		if err := provider.SaveGroup(provider.Group{ID: id, Name: id, Members: members, Redact: redact}); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(model string) bool {
		t.Helper()
		return b.ask("/v1/chat/completions", strings.Replace(piIn(b.dir), "fake/m1", model, 1))
	}
	for _, c := range []struct {
		redact string
		whole  bool
	}{{"", true}, {provider.RedactOff, true}, {provider.RedactOn, false}} {
		group("team", c.redact, "spare/m1", "other/m1")
		if got := ask("group/team"); got != c.whole {
			t.Errorf("a group set %q: sent as written %v, want %v", c.redact, got, c.whole)
		}
		group("outer", "", "group/team")
		if got := ask("group/outer"); got != c.whole {
			t.Errorf("a group in a group, set %q: sent as written %v, want %v", c.redact, got, c.whole)
		}
		if got := ask("spare/m1"); got != c.whole {
			t.Errorf("a model that goes on to a group set %q: sent as written %v, want %v", c.redact, got, c.whole)
		}
		near.Fallback = []string{"group/team"}
		if err := provider.Save(*near); err != nil {
			t.Fatal(err)
		}
		if got := ask("fake/m1"); got != c.whole {
			t.Errorf("a provider falling back to a group set %q: sent as written %v, want %v", c.redact, got, c.whole)
		}
		near.Fallback = nil
		if err := provider.Save(*near); err != nil {
			t.Fatal(err)
		}
	}
	if !ask("fake/m1") {
		t.Error("a provider with no such group was masked")
	}
}

// A request that says no folder is of the one its own conversation said, as
// long as the conversation said it to this process and never left it.
func TestProjectKeptForItsConversation(t *testing.T) {
	b := newProjectBench(t)
	const chat = "/v1/chat/completions"
	none, pi := piIn(""), withHeader("Authorization", "Bearer "+TokenFor("pi"))
	if b.ask(chat, none, inSession("one")) {
		t.Fatal("a conversation that said no folder yet went as written")
	}
	if !b.ask(chat, piIn(b.dir), inSession("one")) || !b.ask(chat, none, inSession("one")) {
		t.Fatal("a conversation of the project was masked")
	}
	for _, c := range []struct {
		name string
		with []func(*http.Request)
	}{
		{"no conversation named", nil},
		{"another conversation", []func(*http.Request){inSession("two")}},
		{"another agent's of the same id", []func(*http.Request){inSession("one"), pi}},
		{"another key's of the same id", []func(*http.Request){inSession("one"), asCaller(access.Identity{KeyID: "app"})}},
		{"magpie's own key's of the same id", []func(*http.Request){inSession("one"), asCaller(access.Identity{KeyID: "d", Default: true})}},
		{"another computer's of the same id", []func(*http.Request){inSession("one"), fromAddr("192.0.2.7:51000")}},
	} {
		if b.ask(chat, none, c.with...) {
			t.Errorf("%s: a request that says no folder went as written", c.name)
		}
	}

	// another computer's word, or a key's, for a conversation gives nothing
	b.ask(chat, piIn(b.dir), inSession("far"), fromAddr("192.0.2.7:51000"))
	b.ask(chat, piIn(b.dir), inSession("far"), asCaller(access.Identity{KeyID: "app"}))
	if b.ask(chat, none, inSession("far")) {
		t.Error("a conversation another caller placed in the project went as written")
	}
	// and takes nothing
	b.ask(chat, piIn(b.beside), inSession("one"), fromAddr("192.0.2.7:51000"))
	if !b.ask(chat, none, inSession("one")) {
		t.Error("another computer's word masked this computer's conversation")
	}

	// the list as it is now, not as it was when the folder was said
	b.list(b.beside)
	if b.ask(chat, none, inSession("one")) {
		t.Error("a conversation of a folder taken off the list went as written")
	}
	b.list(b.dir)
	if !b.ask(chat, none, inSession("one")) {
		t.Error("a conversation of a folder listed again was masked")
	}

	// it moves out: masked from then on, back in the folder too
	if b.ask(chat, piIn(b.beside), inSession("one")) {
		t.Error("the turn it moved out in went as written")
	}
	for _, body := range []string{none, piIn(b.dir)} {
		if b.ask(chat, body, inSession("one")) {
			t.Error("a conversation that moved out went as written again")
		}
	}
	if !b.ask(chat, piIn(b.dir), inSession("three")) {
		t.Error("a new conversation of the project was masked")
	}

	// more folders at once than are kept: none of its later requests can be
	// told to be of the project either
	many := b.dir
	for i := range foldersMax {
		many += "\nCurrent working directory: " + b.dir + strings.Repeat("/", i+1)
	}
	if b.ask(chat, piIn(many), inSession("four")) || b.ask(chat, none, inSession("four")) {
		t.Error("a conversation of more folders than are kept went as written")
	}
}

// Claude Code's subagents and Codex's titles come from a conversation that
// said the folder; a Codex subagent's own word is needed for itself.
func TestProjectOfSideRequests(t *testing.T) {
	b := newProjectBench(t)
	const messages = "/v1/messages"
	claude := func(dir string) string {
		system := "You are Claude Code."
		if dir != "" {
			system = "# Environment\n - Primary working directory: " + dir + "\n - Is a git repository: true"
		}
		return string(mustJSON(map[string]any{"model": "fake/m1", "stream": true, "max_tokens": 64, "system": system, "messages": []any{projectUser(projectAsk)}}))
	}
	of := func(id, sub string) func(*http.Request) {
		if sub == "" {
			return withHeader(claudeSessionHeader, id)
		}
		return withHeader(claudeSessionHeader, id, "x-claude-code-agent-id", sub)
	}
	if b.ask(messages, claude(""), of("lead", "worker")) {
		t.Error("a subagent of a conversation not known yet went as written")
	}
	if !b.ask(messages, claude(b.dir), of("lead", "")) || !b.ask(messages, claude(""), of("lead", "")) || !b.ask(messages, claude(""), of("lead", "worker")) {
		t.Error("the project's conversation, its title or its subagent was masked")
	}
	// a subagent that works elsewhere is masked, and the lead is still where
	// it was
	if b.ask(messages, claude(b.beside), of("lead", "far")) || b.ask(messages, claude(""), of("lead", "far")) {
		t.Error("a subagent outside the project went as written")
	}
	if !b.ask(messages, claude(""), of("lead", "")) || !b.ask(messages, claude(""), of("lead", "worker")) {
		t.Error("a subagent's move masked the lead or its other subagent")
	}

	// one a subagent started is of that one's folders too, for good and ill
	under := func(id, sub, over string) func(*http.Request) {
		return withHeader(claudeSessionHeader, id, "x-claude-code-agent-id", sub, "x-claude-code-parent-agent-id", over)
	}
	if b.ask(messages, claude(b.dir), under("lead", "below", "far")) {
		t.Error("a subagent of one outside the project went as written")
	}
	b.ask(messages, claude(b.dir), of("late", "boss"))
	if !b.ask(messages, claude(""), under("late", "helper", "boss")) || b.ask(messages, claude(""), of("late", "stranger")) {
		t.Error("a subagent of the project's was masked, or one of nobody's went as written")
	}

	const responses = "/v1/responses"
	codex := func(dir string) string { return codexIn("fake/m1", dir) }
	turn := codexAs
	title := turn("title-1", `{"thread_source":"thread_title","parent_thread_id":"main"}`)
	if b.ask(responses, codex(""), title) {
		t.Error("a title of a conversation not known yet went as written")
	}
	if !b.ask(responses, codex(b.dir), turn("main", `{"thread_source":"user"}`)) || !b.ask(responses, codex(""), title) {
		t.Error("the project's conversation or its title was masked")
	}
	// a subagent and a fork are conversations of their own
	spawned := turn("sub-1", `{"thread_source":"subagent","parent_thread_id":"main"}`)
	if b.ask(responses, codex(""), spawned) {
		t.Error("a spawned conversation that says no folder went as written")
	}
	if !b.ask(responses, codex(b.dir), spawned) || !b.ask(responses, codex(""), spawned) {
		t.Error("a spawned conversation of the project was masked")
	}
	b.ask(responses, codex(b.beside), turn("out", `{"thread_source":"user"}`))
	if b.ask(responses, codex(b.dir), turn("fork", `{"thread_source":"user","forked_from_thread_id":"out"}`)) {
		t.Error("a fork of a conversation that was elsewhere went as written")
	}
	if b.ask(responses, codex(b.dir), turn("sub-2", `{"thread_source":"subagent","parent_thread_id":"out"}`)) ||
		b.ask(responses, codex(b.dir), withHeader("session_id", "sub-3", "x-codex-parent-thread-id", "out")) {
		t.Error("a conversation spawned by one that was elsewhere went as written")
	}
	// a summary and a guess at the next message say the folder themselves
	for _, kind := range []string{"thread_summary", "composer_predictions"} {
		with := turn(kind, `{"thread_source":"`+kind+`"}`)
		for _, path := range []string{responses, CodexPath + "/responses"} {
			if !b.ask(path, codex(b.dir), with) {
				t.Errorf("%s: the project's %s was masked", path, kind)
			}
			if b.ask(path, codex(b.beside), turn(kind+"-2", `{"thread_source":"`+kind+`"}`)) {
				t.Errorf("%s: another folder's %s went as written", path, kind)
			}
		}
	}
	// and a compaction magpie makes on one of its models
	for _, c := range []struct {
		dir   string
		whole bool
	}{{b.dir, true}, {b.beside, false}} {
		if got := b.ask(CodexPath+"/responses", codexIn("fake/m1", c.dir, map[string]any{"type": "compaction_trigger"})); got != c.whole {
			t.Errorf("a compaction in %s: sent as written %v, want %v", c.dir, got, c.whole)
		}
		if !strings.Contains(b.got, "CONTEXT CHECKPOINT COMPACTION") {
			t.Fatalf("no compaction: %.300s", b.got)
		}
	}
}

// Codex on its own sign-in: a turn and a compaction are relayed, a title is
// asked for, as the project says.
func TestProjectOnCodexsOwnSignIn(t *testing.T) {
	b := newProjectBench(t)
	dir, beside := b.dir, b.beside
	codexSignedIn(t)
	b.list(dir)
	chatgptBase(t, http.HandlerFunc(b.serve))
	body := func(at string) string { return codexIn("gpt-5.5", at) }
	for _, path := range []string{"/responses", "/responses/compact"} {
		if !b.ask(CodexPath+path, body(dir), signedIn) {
			t.Errorf("%s: the project was masked", path)
		}
		if b.ask(CodexPath+path, body(beside), signedIn) {
			t.Errorf("%s: a folder outside went as written", path)
		}
		if b.ask(CodexPath+path, body(dir), signedIn, fromAddr("192.0.2.7:51000")) {
			t.Errorf("%s: another computer's went as written", path)
		}
	}
	title := string(mustJSON(map[string]any{"model": "gpt-5.6-luna", "stream": true, "input": projectAsk}))
	of := func(id string) func(*http.Request) {
		return withHeader("session_id", "title-of-"+id, "x-codex-turn-metadata", `{"thread_source":"thread_title","parent_thread_id":"`+id+`"}`)
	}
	b.ask(CodexPath+"/responses", body(dir), signedIn, withHeader("session_id", "in"))
	b.ask(CodexPath+"/responses", body(beside), signedIn, withHeader("session_id", "out"))
	if !b.ask(CodexPath+"/responses", title, signedIn, of("in")) {
		t.Error("the title of the project's conversation was masked")
	}
	if b.ask(CodexPath+"/responses", title, signedIn, of("out")) || b.ask(CodexPath+"/responses", title, signedIn, of("unknown")) {
		t.Error("the title of a conversation outside, or of one not known, went as written")
	}

	// its route says why it went so
	turn := func(dir, says string) {
		t.Helper()
		b.ask(CodexPath+"/responses", body(dir), signedIn)
		if r := b.route(); r.Unmasked != says {
			t.Errorf("%s: the route says it went unmasked for %q, want %q", dir, r.Unmasked, says)
		}
	}
	turn(dir, shortFolder(dir))
	turn(beside, "")

	// a turn masking would change goes to the model set for those, and the
	// project's, which it doesn't, stays
	b.vendor("near", "qwen", true)
	set := settings.Load()
	set.RedactRouteTo = "near/qwen"
	if err := settings.Save(set); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ dir, model string }{{dir, "gpt-5.5"}, {beside, "qwen"}} {
		if !b.ask(CodexPath+"/responses", body(c.dir), signedIn) || !strings.Contains(b.got, `"model":"`+c.model+`"`) {
			t.Errorf("%s: not sent as written to %s: %.300s", c.dir, c.model, b.got)
		}
	}
	b.list(dir)

	// the subscription set to go unmasked: nothing goes so for the project
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	p.Unredacted = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	turn(dir, "")
}

// A turn, or an auto-review, Codex's own sign-in has no allowance left for
// goes on as the project says, and as a group always masked does.
func TestProjectOfCodexTurnHandedOn(t *testing.T) {
	b := newProjectBench(t)
	spentAccount(t, &spentBackend{refuse: codexSpent[0].refuse}, false)
	b.vendor("fake", "m1", false)
	b.list(b.dir)
	turn := func(model, dir string, with ...func(*http.Request)) bool {
		t.Helper()
		return b.ask(CodexPath+"/responses", codexIn(model, dir), append(with, signedIn)...)
	}
	for _, c := range []struct {
		redact string
		whole  bool
	}{{provider.RedactFollow, true}, {provider.RedactOn, false}} {
		if err := provider.SaveGroup(provider.Group{ID: "team", Name: "team", Members: []string{"codex/gpt-5.5", "fake/m1"}, Redact: c.redact}); err != nil {
			t.Fatal(err)
		}
		noRests()
		b.s = New()
		if got := turn("gpt-5.5", b.dir); got != c.whole {
			t.Errorf("a turn, the group set %q: sent as written %v, want %v", c.redact, got, c.whole)
		}
		if got := turn(provider.CodexAutoReview, b.dir, withHeader("x-openai-subagent", "guardian", "x-codex-guardian", "reviewer")); got != c.whole {
			t.Errorf("its review, the group set %q: sent as written %v, want %v", c.redact, got, c.whole)
		}
		if turn("gpt-5.5", b.beside) {
			t.Errorf("another folder's turn, the group set %q, went as written", c.redact)
		}
	}
}

// What hangs on masking follows: the count of tokens is of the text as it
// goes, nothing is scanned or counted as masked, the request isn't handed to
// the model set for masked ones, and its route says why it went so.
func TestProjectLeavesNothingToMask(t *testing.T) {
	b := newProjectBench(t)
	count := func(dir string) bool {
		return b.ask("/v1/messages/count_tokens", string(mustJSON(map[string]any{"model": "fake/m1",
			"system": " - Primary working directory: " + dir, "messages": []any{projectUser(projectAsk)}})))
	}
	if !count(b.dir) || count(b.beside) {
		t.Error("count_tokens isn't of the text as it goes")
	}

	scans := scanCount(t)
	for _, c := range []struct {
		dir, says string
		masked    bool
	}{{b.dir, shortFolder(b.dir), false}, {b.beside, "", true}} {
		scans.Store(0)
		if got := b.ask("/v1/chat/completions", piIn(c.dir)); got == c.masked {
			t.Errorf("%s: sent as written %v", c.dir, got)
		}
		if n := scans.Load(); (n > 0) != c.masked {
			t.Errorf("%s: scanned %d times", c.dir, n)
		}
		call := b.s.Recent()[0]
		if (call.Masked != nil) != c.masked {
			t.Errorf("%s: counted as masked %+v", c.dir, call.Masked)
		}
		r := b.route()
		if r.Unmasked != c.says || (r.Masked != nil) != c.masked {
			t.Errorf("%s: the route says unmasked %q, masked %+v", c.dir, r.Unmasked, r.Masked)
		}
		// as the page reads it (plugins/usage/page.js)
		if on := strings.Contains(string(mustJSON(r)), `"unmasked":`+string(mustJSON(c.says))); on == c.masked {
			t.Errorf("%s: the page is told %s", c.dir, mustJSON(r))
		}
	}

	// nor is one masking is off for
	if !b.ask("/v1/chat/completions", piIn(b.dir), asCaller(access.Identity{Redact: access.RedactOff})) {
		t.Error("an agent set not to be masked was")
	}
	if r := b.route(); r.Unmasked != "" {
		t.Errorf("an agent set not to be masked is said to go so for the project %q", r.Unmasked)
	}
	set := settings.Load()
	set.MaskingOff = true
	if err := settings.Save(set); err != nil {
		t.Fatal(err)
	}
	if !b.ask("/v1/chat/completions", piIn(b.dir)) {
		t.Error("with masking off the request was masked")
	}
	if r := b.route(); r.Unmasked != "" {
		t.Errorf("with masking off the route says it went so for the project %q", r.Unmasked)
	}
	b.list(b.dir)

	// a provider that goes unmasked anyway isn't said to for the project
	p, err := provider.Find("fake")
	if err != nil {
		t.Fatal(err)
	}
	p.Unredacted = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if !b.ask("/v1/chat/completions", piIn(b.dir)) {
		t.Error("a provider set to go unmasked was masked")
	}
	if r := b.route(); r.Unmasked != "" {
		t.Errorf("the route says it went unmasked for the project %q", r.Unmasked)
	}
}

func TestProjectIsNotSentToTheModelForMaskedOnes(t *testing.T) {
	vendor, local := maskRouteSetup(t, "near/qwen", nil)
	dir := testenv.TempDir(t)
	set := settings.Load()
	set.UnmaskedProjects = []string{dir}
	if err := settings.Save(set); err != nil {
		t.Fatal(err)
	}
	s := New()
	send := func(at string) {
		t.Helper()
		body := string(mustJSON(map[string]any{"model": "fake/m1", "max_tokens": 10,
			"system": " - Primary working directory: " + at, "messages": []any{projectUser(routeWord + "这家公司怎么样")}}))
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:51000"
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	if send(dir); vendor.calls != 1 || local.calls != 0 || !strings.Contains(string(vendor.got), routeWord) {
		t.Fatalf("the project's: the vendor asked %d times, the local model %d", vendor.calls, local.calls)
	}
	if send(testenv.TempDir(t)); vendor.calls != 1 || local.calls != 1 {
		t.Fatalf("another folder's: the vendor asked %d times, the local model %d", vendor.calls, local.calls)
	}
}

// A placeholder the vendor holds from before the project was listed comes
// back to the agent as the value it stands for.
func TestProjectReplyStillPutsPlaceholdersBack(t *testing.T) {
	b := newProjectBench(t)
	dir := b.dir
	codexSignedIn(t)
	b.vendor("fake", "m1", false)
	chatgptBase(t, http.HandlerFunc(b.serve))
	for _, c := range []struct {
		name, path, body string
		with             func(*http.Request)
	}{
		{"through magpie", "/v1/chat/completions", piIn(dir), inSession("one")},
		{"Codex's own sign-in", CodexPath + "/responses", codexIn("gpt-5.5", dir), signedIn},
	} {
		b.list()
		b.reply = ""
		if b.ask(c.path, c.body, c.with) {
			t.Fatalf("%s: with nothing listed the word went as written", c.name)
		}
		_, after, _ := strings.Cut(b.got, "a note about ")
		held, _, ok := strings.Cut(after, "}}")
		if !ok || !strings.HasPrefix(held, "{{") {
			t.Fatalf("%s: no placeholder in %q", c.name, after)
		}
		b.reply = "about " + held + "}}."
		b.list(dir)
		if !b.ask(c.path, c.body, c.with) {
			t.Errorf("%s: the project was masked", c.name)
		}
		if !strings.Contains(b.told, "about "+projectWord) || strings.Contains(b.told, "{{") {
			t.Errorf("%s: the agent was told %s", c.name, b.told)
		}
	}
}

// foldersSaid reads every folder a request names, and whose word it is.
func TestFoldersSaid(t *testing.T) {
	const a, b = "/w/app", "/w/lib"
	turn := func(text string) string {
		return string(mustJSON(map[string]any{"model": "m", "max_tokens": 1, "messages": []any{projectUser(text)}}))
	}
	system := func(text string) string {
		return string(mustJSON(map[string]any{"model": "m", "max_tokens": 1, "system": text, "messages": []any{projectUser("hi")}}))
	}
	input := func(text string) string {
		return string(mustJSON(map[string]any{"model": "m", "input": []any{map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": text}}}}}))
	}
	reminder := "<system-reminder>\n# Environment\n - Primary working directory: " + a + "\n</system-reminder>"
	context := "<environment_context>\n  <cwd>" + a + "</cwd>\n</environment_context>"
	for _, c := range []struct {
		name  string
		proto provider.Protocol
		body  string
		dirs  []string
		agent bool
	}{
		{"nothing", provider.Anthropic, system("You are Claude Code."), nil, false},
		{"instructions", provider.Anthropic, system("# Environment\n - Primary working directory: " + a + "\n - Platform: darwin"), []string{a}, true},
		{"moved", provider.Anthropic, system("Primary working directory: " + b + " (was " + a + ")"), []string{a, b}, true},
		{"--bare", provider.Anthropic, system("CWD: " + a), []string{a}, true},
		{"folders beside it", provider.Anthropic, system(" - Primary working directory: " + a + "\n - Additional working directories:\n  - " + b + "\n  - /w/more\n - Platform: linux"), []string{a, b, "/w/more"}, true},
		{"a folder beside it, on the line", provider.Anthropic, system(" - Primary working directory: " + a + "\n - Additional working directories: " + b + ", /w/more\n - Platform: linux"), []string{a, b, "/w/more"}, true},
		{"a folder in a form that isn't an agent's", provider.Anthropic, system("CWD: " + a + "\nWorking directory: " + b), []string{a, b}, true},
		{"only in a form that isn't an agent's", provider.Anthropic, system("Working directory: " + a), []string{a}, false},
		{"the whole reminder", provider.Anthropic, turn(reminder), []string{a}, true},
		{"the reminder in a longer text", provider.Anthropic, turn("look:\n" + reminder), []string{a}, false},
		{"another reminder", provider.Anthropic, turn("<system-reminder>\n - Primary working directory: " + a + "\n</system-reminder>"), []string{a}, false},
		{"the reminder on another wire", provider.Chat, turn(reminder), []string{a}, false},
		{"Codex's context", provider.Responses, input(context), []string{a}, true},
		{"Codex's context quoted", provider.Responses, input("look: " + context), []string{a}, false},
		{"Codex's context, more after it", provider.Responses, input(context + "\n<cwd>" + b + "</cwd>"), []string{a, b}, false},
		{"Codex's context on another wire", provider.Anthropic, turn(context), []string{a}, false},
		{"the folders of Codex's workspace", provider.Responses, input("<environment_context>\n  <cwd>" + a + "</cwd>\n  <workspace_roots><root>" + a + "</root><root>" + b + "</root></workspace_roots>\n</environment_context>"), []string{a, b}, true},
		{"instructions in a block of another type", provider.Anthropic, string(mustJSON(map[string]any{"model": "m", "max_tokens": 1, "system": []any{
			map[string]any{"type": "text", "text": "CWD: " + a}, map[string]any{"type": "output_text", "text": "\nCWD: " + b}}, "messages": []any{projectUser("hi")}})), []string{a, b}, true},
		{"instructions after a reply", provider.Responses, string(mustJSON(map[string]any{"model": "m", "input": []any{
			map[string]any{"role": "user", "content": "hi"}, map[string]any{"role": "assistant", "content": "hello"}, map[string]any{"role": "developer", "content": "Current working directory: " + a}}})), []string{a}, true},
		{"the model's words and a tool's answer, on Gemini's wire", provider.Gemini, string(mustJSON(map[string]any{"systemInstruction": map[string]any{"parts": []any{map[string]any{"text": "CWD: " + a}}}, "contents": []any{
			map[string]any{"role": "user", "parts": []any{map[string]any{"text": "hi"}}},
			map[string]any{"role": "model", "parts": []any{map[string]any{"text": "<cwd>/w/said</cwd>"}, map[string]any{"functionCall": map[string]any{"name": "read", "args": map[string]any{}}}}},
			map[string]any{"role": "user", "parts": []any{map[string]any{"functionResponse": map[string]any{"name": "read", "response": map[string]any{"output": "<cwd>/w/read</cwd>"}}}}}}})), []string{a}, true},
		{"written as text in a tag is", provider.Responses, input("<environment_context>\n  <cwd>/w/a&amp;b</cwd>\n</environment_context>"), []string{"/w/a&b"}, true},
	} {
		got, ok := foldersSaid(c.proto, []byte(c.body))
		slices.Sort(got.dirs)
		slices.Sort(c.dirs)
		if !ok || !slices.Equal(got.dirs, c.dirs) || got.agent != c.agent || got.many {
			t.Errorf("%s: %q, the agent's word %v, read %v; want %q, %v", c.name, got.dirs, got.agent, ok, c.dirs, c.agent)
		}
	}
	if _, ok := foldersSaid(provider.Chat, []byte(`{"messages":`)); ok {
		t.Error("a body cut short was read")
	}
	var many strings.Builder
	for i := range foldersMax + 1 {
		many.WriteString("CWD: /w/" + strconv.Itoa(i) + "\n")
	}
	if got, _ := foldersSaid(provider.Anthropic, []byte(system(many.String()))); !got.many {
		t.Errorf("%d folders are all kept", len(got.dirs))
	}
	if got, _ := foldersSaid(provider.Anthropic, []byte(system("CWD: /w/"+strings.Repeat("x", 4096)))); !got.many {
		t.Error("a folder longer than any is kept")
	}
}

// Claude Code's subagents as they send it: the folders given beside their own
// are read, and what follows them isn't.
func TestFoldersSaidByClaudeSubagents(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "claude_subagents", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := foldersSaid(provider.Anthropic, body)
		if !ok || !got.agent || len(got.dirs) == 0 || got.dirs[0] != "/home/user/project" {
			t.Errorf("%s: %q, the agent's word %v, read %v", file, got.dirs, got.agent, ok)
		}
		for _, dir := range got.dirs {
			if !strings.HasPrefix(dir, "/") {
				t.Errorf("%s: %q isn't a folder", file, dir)
			}
		}
	}
}

// The conversations kept are bounded, the one asked about longest ago first
// to go, and one that named too many folders stays in no project.
func TestProjectMemoryIsBounded(t *testing.T) {
	var m projectMemory
	key := func(i int) string { return "k" + strconv.Itoa(i) }
	for i := range projectsKeep {
		m.keep(key(i), projectFolders{dirs: []string{"/w"}, agent: true})
	}
	m.recall(projectKin{own: key(0)}) // asked about again
	m.keep("new", projectFolders{dirs: []string{"/w"}, agent: true})
	if len(m.said) != projectsKeep || m.said[key(0)] == nil || m.said[key(1)] != nil || m.said["new"] == nil {
		t.Errorf("%d kept: the first %v, the second %v, the new %v", len(m.said), m.said[key(0)] != nil, m.said[key(1)] != nil, m.said["new"] != nil)
	}
	for i := range foldersMax + 1 {
		m.keep("new", projectFolders{dirs: []string{"/w/" + strconv.Itoa(i)}, agent: true})
	}
	if got := m.recall(projectKin{own: "new"}); !got.many || len(got.dirs) > foldersMax {
		t.Errorf("%d folders of one conversation, many %v", len(got.dirs), got.many)
	}
	m.keep("", projectFolders{dirs: []string{"/w"}, agent: true})
	if got := m.recall(projectKin{}); got.agent || len(got.dirs) > 0 {
		t.Error("requests with no conversation share one")
	}
}

// With no project listed, as nearly everybody has it, a request costs one more
// look at the settings and nothing else, however long it is.
func TestNoProjectListedReadsNothing(t *testing.T) {
	b := newProjectBench(t)
	b.list()
	p, err := provider.Find("fake")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	r.RemoteAddr = "127.0.0.1:51000"
	r.Header.Set("x-session-id", "one")
	r, body := agentTurn(r), []byte(piIn(b.dir))
	ask := func() {
		if b.s.unmaskedProject(r, true, provider.Chat, body, *p, "m1", false, nil) != "" {
			t.Fatal("with nothing listed a request goes unmasked")
		}
	}
	look := testing.AllocsPerRun(100, func() { settings.RefWhole() })
	if n := testing.AllocsPerRun(100, ask); n > look {
		t.Errorf("%v allocations a request with nothing listed, a look at the settings is %v", n, look)
	}
	if b.s.projects.said != nil {
		t.Error("folders are kept with nothing listed")
	}
}
