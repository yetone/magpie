package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// pastTalk writes a conversation in one of the protocols, a message at a
// time, of every kind its reader tells apart.
type pastTalk struct {
	from  provider.Protocol
	r     *rand.Rand
	model string
	msgs  []any
	calls []string // ids called and not answered yet
	n     int
}

func newPastTalk(from provider.Protocol, seed uint64, messages int) *pastTalk {
	c := &pastTalk{from: from, r: rand.New(rand.NewPCG(seed, 7)), model: "claude-opus-5-6"}
	for range messages {
		c.say()
	}
	return c
}

func (c *pastTalk) words() string {
	some := []string{"please read the file ", "why is it red? ", "ünïcode “quoted” text\n", "<system-reminder>\nContents of /w/CLAUDE.md (project instructions):\n\nbe brief\n</system-reminder>",
		"Instructions from: /w/AGENTS.md\nuse tabs\n", "\n<available_skills>\n<skill>a</skill>\n</available_skills>\n", "a\tb\\c "}
	var s strings.Builder
	for range 1 + c.r.IntN(4) {
		s.WriteString(some[c.r.IntN(len(some))])
		s.WriteString(strings.Repeat("word ", c.r.IntN(120)))
	}
	return s.String()
}

func (c *pastTalk) call() (id, name string, args map[string]any) {
	c.n++
	id = fmt.Sprintf("call_%d", c.n)
	if c.r.IntN(9) == 0 && c.n > 3 {
		id = fmt.Sprintf("call_%d", c.n-3) // an id used again
	}
	c.calls = append(c.calls, id)
	name = []string{"Read", "Bash", "mcp__srv__find", "apply_patch"}[c.r.IntN(4)]
	return id, name, map[string]any{"file_path": fmt.Sprintf("/w/f%d.go", c.r.IntN(5)), "command": "cat a.go b.go", "note": c.words()}
}

// answers is the id a result answers: mostly one that was called, at times
// one that never was.
func (c *pastTalk) answers() string {
	if len(c.calls) == 0 || c.r.IntN(12) == 0 {
		return "call_unknown"
	}
	i := c.r.IntN(len(c.calls))
	id := c.calls[i]
	if c.r.IntN(3) > 0 {
		c.calls = append(c.calls[:i], c.calls[i+1:]...)
	}
	return id
}

// pastPicture is large enough that what it counts goes by the model.
var pastPicture = base64.StdEncoding.EncodeToString(pngHeader(4000, 3000, 8, 6))

// say adds a message, or what one step of a tool loop does.
func (c *pastTalk) say() {
	type m = map[string]any
	kind := c.r.IntN(6)
	switch c.from {
	case provider.Anthropic:
		text := m{"type": "text", "text": c.words()}
		switch kind {
		case 0:
			c.msgs = append(c.msgs, m{"role": "user", "content": c.words()})
		case 1:
			c.msgs = append(c.msgs, m{"role": "user", "content": []any{text, m{"type": "image", "source": m{"type": "base64", "media_type": "image/png", "data": pastPicture}}}})
		case 2, 3:
			id, name, in := c.call()
			c.msgs = append(c.msgs, m{"role": "assistant", "content": []any{m{"type": "thinking", "thinking": c.words(), "signature": "c2ln"}, text, m{"type": "tool_use", "id": id, "name": name, "input": in}}})
		case 4:
			c.msgs = append(c.msgs, m{"role": "user", "content": []any{m{"type": "tool_result", "tool_use_id": c.answers(), "content": c.words()}}})
		default:
			c.msgs = append(c.msgs, m{"role": "user", "content": []any{m{"type": "tool_result", "tool_use_id": c.answers(), "content": []any{text}}, text}},
				m{"role": "system", "content": c.words()})
		}
	case provider.Responses:
		switch kind {
		case 0:
			c.msgs = append(c.msgs, m{"type": "message", "role": "user", "content": []any{m{"type": "input_text", "text": c.words()}, m{"type": "input_image", "image_url": "data:image/png;base64," + pastPicture}}})
		case 1:
			c.msgs = append(c.msgs, m{"type": "message", "role": "assistant", "content": []any{m{"type": "output_text", "text": c.words()}}})
		case 2, 3:
			id, name, in := c.call()
			args, _ := json.Marshal(in)
			c.msgs = append(c.msgs, m{"type": "reasoning", "summary": []any{m{"type": "summary_text", "text": c.words()}}, "encrypted_content": strings.Repeat("Zm9v", 40)},
				m{"type": "function_call", "call_id": id, "name": name, "arguments": string(args)})
		case 4:
			c.msgs = append(c.msgs, m{"type": "function_call_output", "call_id": c.answers(), "output": c.words()})
		default:
			id, _, _ := c.call()
			c.msgs = append(c.msgs, m{"type": "custom_tool_call", "call_id": id, "name": "apply_patch", "input": "*** Begin Patch\n*** Update File: a.go\n" + c.words()},
				m{"type": "custom_tool_call_output", "call_id": id, "output": c.words()},
				m{"role": "developer", "content": c.words()})
		}
	case provider.Chat:
		switch kind {
		case 0:
			c.msgs = append(c.msgs, m{"role": "user", "content": c.words()})
		case 1:
			c.msgs = append(c.msgs, m{"role": "user", "content": []any{m{"type": "text", "text": c.words()}, m{"type": "image_url", "image_url": m{"url": "data:image/png;base64," + pastPicture}}}})
		case 2, 3:
			id, name, in := c.call()
			args, _ := json.Marshal(in)
			c.msgs = append(c.msgs, m{"role": "assistant", "content": c.words(), "reasoning_content": c.words(),
				"tool_calls": []any{m{"id": id, "type": "function", "function": m{"name": name, "arguments": string(args)}}}})
		case 4:
			c.msgs = append(c.msgs, m{"role": "tool", "tool_call_id": c.answers(), "content": c.words()})
		default:
			c.msgs = append(c.msgs, m{"role": "system", "content": c.words()}, m{"role": "assistant", "content": nil})
		}
	default:
		switch kind {
		case 0:
			c.msgs = append(c.msgs, m{"role": "user", "parts": []any{m{"text": c.words()}, m{"inlineData": m{"mimeType": "image/png", "data": pastPicture}}}})
		case 1:
			c.msgs = append(c.msgs, m{"role": "model", "parts": []any{m{"text": c.words(), "thought": true}, m{"text": c.words()}}})
		case 2, 3:
			id, name, in := c.call()
			f := m{"name": name, "args": in}
			if c.r.IntN(2) == 0 {
				f["id"] = id
			}
			c.msgs = append(c.msgs, m{"role": "model", "parts": []any{m{"functionCall": f}}})
		default:
			c.msgs = append(c.msgs, m{"role": "user", "parts": []any{m{"functionResponse": m{"id": c.answers(), "name": "Read", "response": m{"output": c.words()}}}}})
		}
	}
}

// body is the request that has the first n messages, its cache mark on the
// last of them.
func (c *pastTalk) body(t testing.TB, n int) []byte {
	t.Helper()
	type m = map[string]any
	list := append([]any(nil), c.msgs[:n]...)
	if c.from == provider.Anthropic && n > 0 {
		last := m{"cache_control": m{"type": "ephemeral"}}
		for k, v := range list[n-1].(m) {
			last[k] = v
		}
		list[n-1] = last
	}
	tools := []any{m{"name": "Read", "description": c.model + " reads"}, m{"name": "mcp__srv__find", "description": "finds"}}
	var req m
	switch c.from {
	case provider.Anthropic:
		req = m{"model": c.model, "system": []any{m{"type": "text", "text": fmt.Sprintf("bill %d", n)}, m{"type": "text", "text": "You are an agent."}}, "tools": tools, "messages": list}
	case provider.Responses:
		req = m{"model": c.model, "instructions": "You are an agent.", "tools": []any{m{"type": "function", "name": "Read", "description": "reads"}}, "input": list}
	case provider.Chat:
		req = m{"model": c.model, "tools": []any{m{"type": "function", "function": m{"name": "Read", "description": "reads"}}}, "messages": list}
	default:
		req = m{"systemInstruction": m{"parts": []any{m{"text": "You are an agent."}}}, "tools": []any{m{"functionDeclarations": tools}}, "contents": list}
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// wholePromptOf is promptOf from every message, in the request's order,
// with nothing remembered.
func wholePromptOf(from provider.Protocol, body []byte) *Prompt {
	b := newPromptBuilder()
	b.keep, b.pieces = true, map[string][]PromptPiece{}
	read := map[provider.Protocol]func([]byte) bool{provider.Anthropic: b.anthropic, provider.Responses: b.responses,
		provider.Chat: b.chatCompletions, provider.Gemini: b.gemini}[from]
	if !read(body) {
		return nil
	}
	return b.prompt()
}

var pastFroms = []provider.Protocol{provider.Anthropic, provider.Responses, provider.Chat, provider.Gemini}

func promptsKept() int {
	promptPast.mu.Lock()
	defer promptPast.mu.Unlock()
	return len(promptPast.kept)
}

// A conversation is counted the same read on from what was kept of it as
// read whole: as it grows, when a message in it is changed or its end is
// taken back, and under another model.
func TestPromptReadOnIsTheWholePrompt(t *testing.T) {
	t.Cleanup(promptPast.forget)
	for _, from := range pastFroms {
		t.Run(string(from), func(t *testing.T) {
			for seed := range uint64(6) {
				promptPast.forget()
				c := newPastTalk(from, seed, 30)
				for step := range 40 {
					for range 1 + c.r.IntN(3) {
						c.say()
					}
					n := len(c.msgs)
					switch c.r.IntN(8) {
					case 0:
						n -= c.r.IntN(12) // the end taken back
					case 1:
						i := c.r.IntN(n) // one changed in the middle
						c.say()
						c.msgs[i] = c.msgs[n]
						c.msgs = c.msgs[:n]
					case 2:
						c.model = []string{"claude-opus-5-6", "gpt-5.5", "gemini-3-pro"}[c.r.IntN(3)]
					}
					body := c.body(t, n)
					want := wholePromptOf(from, bytes.Clone(body))
					if want == nil || want.Turns == 0 || len(want.Parts) < 4 {
						t.Fatalf("seed %d step %d: the conversation reads as %+v", seed, step, want)
					}
					got := promptOf(from, body)
					// the request's memory is another's once it is answered
					for i := range body {
						body[i] = '#'
					}
					if !reflect.DeepEqual(got, want) {
						g, _ := json.Marshal(got)
						w, _ := json.Marshal(want)
						t.Fatalf("seed %d step %d: read on\n%.900s\nwhole\n%.900s", seed, step, g, w)
					}
				}
				if promptsKept() == 0 {
					t.Fatal("nothing was kept of a long conversation")
				}
			}
		})
	}
}

// The messages of one protocol are another's bytes too: a Messages body read
// as a Chat one counts as that.
func TestPromptOfAnotherProtocol(t *testing.T) {
	t.Cleanup(promptPast.forget)
	promptPast.forget()
	c := newPastTalk(provider.Anthropic, 5, 60)
	body := c.body(t, len(c.msgs))
	was, want := promptOf(provider.Anthropic, body), wholePromptOf(provider.Chat, body)
	if promptsKept() == 0 || reflect.DeepEqual(was, want) {
		t.Fatalf("nothing kept, or both read the same: %+v", was)
	}
	if got := promptOf(provider.Chat, body); !reflect.DeepEqual(got, want) {
		t.Fatalf("read as Chat after Messages\n%+v\nwhole\n%+v", got, want)
	}
}

// The next request of a long conversation reads what is new in it, not the
// thousand messages before.
func TestPromptReadsOnlyWhatIsNew(t *testing.T) {
	if raceOn {
		t.Skip("allocations are counted without -race")
	}
	t.Cleanup(promptPast.forget)
	for _, from := range pastFroms {
		t.Run(string(from), func(t *testing.T) {
			c := newPastTalk(from, 3, 900)
			before, next := c.body(t, len(c.msgs)-2), c.body(t, len(c.msgs))
			promptPast.forget()
			promptOf(from, before)
			on := testenv.AllocsPerRun(5, func() { promptOf(from, next) })
			whole := testenv.AllocsPerRun(5, func() { wholePromptOf(from, next) })
			if on > whole/4 {
				t.Errorf("read on from the request before with %.0f allocations, whole with %.0f", on, whole)
			}
		})
	}
}

// A broken message is no prompt, wherever it is and whatever is kept, and
// neither is what isn't a list of them.
func TestPromptOfABrokenMessage(t *testing.T) {
	t.Cleanup(promptPast.forget)
	for _, from := range []provider.Protocol{provider.Anthropic, provider.Chat, provider.Gemini} {
		c := newPastTalk(from, 5, 90)
		if promptOf(from, c.body(t, len(c.msgs))) == nil || promptsKept() == 0 {
			t.Fatalf("%s: a sound conversation has no prompt", from)
		}
		for _, at := range []int{0, 20, len(c.msgs) - 1} {
			was := c.msgs[at]
			c.msgs[at] = map[string]any{"role": 7, "parts": 7, "content": 7}
			if p := promptOf(from, c.body(t, len(c.msgs))); p != nil {
				t.Errorf("%s: a message broken at %d gave %d tokens", from, at, p.Tokens)
			}
			c.msgs[at] = was
		}
		for list, sound := range map[string]bool{`null`: true, `[]`: true, `7`: false, `"x"`: false, `{}`: false} {
			body := []byte(`{"model":"m","messages":` + list + `,"contents":` + list + `}`)
			if got := promptOf(from, body); (got != nil) != sound {
				t.Errorf("%s: %s gave %+v", from, list, got)
			}
		}
		if promptOf(from, []byte(`{"model":"m"}`)) == nil {
			t.Errorf("%s: a request with no conversation has no prompt", from)
		}
	}
}

// Several requests of one conversation at once go on from the same memory.
func TestPromptReadOnAtOnce(t *testing.T) {
	t.Cleanup(promptPast.forget)
	promptPast.forget()
	c := newPastTalk(provider.Anthropic, 8, 120)
	promptOf(c.from, c.body(t, 60))
	bodies, want := [][]byte{}, []*Prompt{}
	for n := 80; n <= len(c.msgs); n += 7 {
		bodies = append(bodies, c.body(t, n))
		want = append(want, wholePromptOf(c.from, bodies[len(bodies)-1]))
	}
	var wg sync.WaitGroup
	for g := range 6 {
		wg.Go(func() {
			for i := range bodies {
				i = (i + g) % len(bodies)
				if got := promptOf(c.from, bodies[i]); !reflect.DeepEqual(got, want[i]) {
					t.Errorf("request %d read at once with others isn't the whole prompt", i)
				}
			}
		})
	}
	wg.Wait()
}

// What is kept of a conversation is bounded, whatever fills it, and one that
// comes to more is counted the same, read on from what was kept before.
func TestPromptPastIsBounded(t *testing.T) {
	t.Cleanup(promptPast.forget)
	turn := func(i int) string { return `{"role":"user","content":"a"}` }
	use := func(id, name, input string) string {
		return `{"role":"assistant","content":[{"type":"tool_use","id":"` + id + `","name":"` + name + `","input":` + input + `}]}`
	}
	long := strings.Repeat("x", pastMost)
	for what, c := range map[string]struct {
		n   int
		say func(i int) string
	}{
		"short turns":   {40000, turn},
		"calls":         {40000, func(i int) string { return use(fmt.Sprint("c", i), "Bash", `{}`) }},
		"a call's id":   {1, func(i int) string { return use(long, "Bash", `{}`) }},
		"a tool's name": {1, func(i int) string { return use("c", long, `{}`) }},
		"a result's tool": {1, func(i int) string {
			return use("c", long[pastMost/2:], `{}`) + `,{"role":"user","content":[{"type":"tool_result","tool_use_id":"c","content":"done"}]}`
		}},
		"a file's name": {1, func(i int) string { return use("c", "Read", `{"file_path":"`+long+`"}`) }},
		"a command's files": {1, func(i int) string {
			return use("c", "Bash", `{"command":"cat`+strings.Repeat(" a", pastMost/16)+`"}`)
		}},
	} {
		t.Run(what, func(t *testing.T) {
			promptPast.forget()
			var s strings.Builder
			s.WriteString(`{"model":"m","messages":[`)
			for i := range 400 {
				s.WriteString(turn(i) + `,{"role":"assistant","content":"` + strings.Repeat("w ", 60) + `"},`)
			}
			body := func() []byte { return []byte(strings.TrimSuffix(s.String(), ",") + `]}`) }
			promptOf(provider.Anthropic, body())
			if promptsKept() != 1 {
				t.Fatal("nothing was kept of an ordinary conversation")
			}
			for i := range c.n {
				s.WriteString(c.say(i) + ",")
			}
			for range prefixRest {
				s.WriteString(turn(0) + ",")
			}
			b := body()
			got, want := promptOf(provider.Anthropic, b), wholePromptOf(provider.Anthropic, b)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("read on from what was kept: %d tokens in %d turns, whole: %d in %d", got.Tokens, got.Turns, want.Tokens, want.Turns)
			}
			if promptsKept() != 1 {
				t.Errorf("%d parts of it are kept, want the first one alone", promptsKept())
			}
			for _, e := range promptPast.kept {
				n := 0
				for _, it := range e.read.items {
					n += int(unsafe.Sizeof(it)) + len(it.Name) + len(it.Tag)
				}
				for id, c := range e.read.calls {
					n += int(unsafe.Sizeof(id)+unsafe.Sizeof(c)) + len(id) + len(c.name)
					for _, f := range c.files {
						n += int(unsafe.Sizeof(f)) + len(f)
					}
				}
				if n > pastMost {
					t.Errorf("%d bytes are kept of it, want at most %d", n, pastMost)
				}
			}
		})
	}
}

// The files of a command are not pieces of it: a call's are kept past its
// request, and would keep the command's whole text.
func TestFilesOfCommandAreCopies(t *testing.T) {
	cmd := strings.Clone("cat a.go --token=secret b.go")
	files := filesOfCommand(cmd)
	if !reflect.DeepEqual(files, []string{"a.go", "b.go"}) {
		t.Fatalf("files %q", files)
	}
	at := uintptr(unsafe.Pointer(unsafe.StringData(cmd)))
	for _, f := range files {
		if p := uintptr(unsafe.Pointer(unsafe.StringData(f))); p >= at && p < at+uintptr(len(cmd)) {
			t.Errorf("%q is a piece of the command", f)
		}
	}
}

// A gateway at rest keeps nothing of the conversations it read.
func TestRestingGatewayForgetsPrompts(t *testing.T) {
	t.Cleanup(promptPast.forget)
	c := newPastTalk(provider.Anthropic, 2, 90)
	promptOf(c.from, c.body(t, len(c.msgs)))
	if promptsKept() == 0 {
		t.Fatal("nothing was kept of a long conversation")
	}
	s := &Server{}
	s.idle.rest = time.Nanosecond
	kept := -1
	s.idle.release = func() { kept = promptsKept() }
	s.releaseIfResting()
	if kept != 0 {
		t.Errorf("%d conversations were still kept as the memory was handed back", kept)
	}
}
