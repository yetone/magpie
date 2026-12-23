package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// CodeArts' canned line, byte for byte as #5075's reply carried it
// (deepseek-v4.1-flash, 10 of 10 on one body) and #10389's ZCode showed it
// (kimi-k3 in group/kimi-3).
const codeArtsCanned = "作为一个人工智能语言模型，我还没学习如何回答这个问题，您可以向我问一些其它的问题，我会尽力帮您解决的。"

// codeArtsCannedStream is the line streamed as #5075's routing row read
// it (flow 1, its first text before the finish): one content chunk, then
// the finish, the usage and [DONE].
func codeArtsCannedStream(text, finish string) string {
	return sse(`data: {"id":"chatcmpl-as-5tivrpmrks","object":"chat.completion.chunk","model":"kimi-k3","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`,
		`data: {"id":"chatcmpl-as-5tivrpmrks","object":"chat.completion.chunk","model":"kimi-k3","choices":[{"index":0,"delta":{"content":"`+text+`"}}]}`,
		`data: {"id":"chatcmpl-as-5tivrpmrks","object":"chat.completion.chunk","model":"kimi-k3","choices":[{"index":0,"delta":{},"finish_reason":"`+finish+`"}]}`,
		`data: {"id":"chatcmpl-as-5tivrpmrks","object":"chat.completion.chunk","model":"kimi-k3","choices":[],"usage":{"prompt_tokens":44,"completion_tokens":47,"total_tokens":91}}`,
		`data: [DONE]`)
}

// codeArtsCannedWhole is #5075's reply as it was given, not streamed.
func codeArtsCannedWhole(finish string) string {
	return `{"choices":[{"finish_reason":"` + finish + `","index":0,"message":{"content":"` + codeArtsCanned + `","role":"assistant"}}],"created":1793706146,"id":"chatcmpl-as-5tivrpmrks","model":"codearts/deepseek-v4.1-flash","object":"chat.completion","usage":{"completion_tokens":47,"completion_tokens_details":{"reasoning_tokens":0},"prompt_tokens":44,"prompt_tokens_details":{"cache_write_tokens":0,"cached_tokens":0},"total_tokens":91}}`
}

// ZCode's ask: Anthropic Messages, streamed, no thinking asked for.
const zcodeAsk = `{"model":"group/g","max_tokens":1024,"stream":true,"messages":[{"role":"user","content":"继续"}]}`

var cannedClients = []struct{ name, path, ask string }{
	{"messages", "/v1/messages", zcodeAsk},
	{"chat", "/v1/chat/completions", chatStreamAsk},
	{"responses", "/v1/responses", codexAsk},
}

// A group member whose filter answers with its canned line, said as the
// whole reply, is refused as its finish code would be, and the next
// member answers, for an agent on any protocol (#10389). Before, the line
// went to the agent as soon as it came: #5075 handed the try over after
// it only for an agent reading Chat chunks and only on the content_filter
// code, so ZCode, on Anthropic Messages, was given the line, and one that
// ended "stop" went to every agent. Nobody rests for it.
func TestCannedLineAsksTheNextMember(t *testing.T) {
	for _, up := range []struct{ name, body string }{
		{"content_filter", codeArtsCannedStream(codeArtsCanned, "content_filter")},
		{"stop", codeArtsCannedStream(codeArtsCanned, "stop")},
		{"stop in its chunk", sse(`data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`,
			`data: {"id":"c1","choices":[{"index":0,"delta":{"content":"`+codeArtsCanned+`\n"},"finish_reason":"stop"}]}`,
			`data: [DONE]`)},
		{"in pieces", sse(`data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`,
			`data: {"id":"c1","choices":[{"index":0,"delta":{"content":"作为一个人工智能语言模型，"}}]}`,
			`data: {"id":"c1","choices":[{"index":0,"delta":{"content":"我还没学习如何回答这个问题，"}}]}`,
			`data: {"id":"c1","choices":[{"index":0,"delta":{"content":"您可以向我问一些其它的问题，我会尽力帮您解决的。"}}]}`,
			`data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			`data: [DONE]`)},
	} {
		for _, client := range cannedClients {
			t.Run(up.name+" to "+client.name, func(t *testing.T) {
				fresh(t)
				a := &scripted{replies: []reply{{200, "text/event-stream", up.body}}}
				b := &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
				scriptedOn(t, "a", provider.Chat, a)
				scriptedOn(t, "b", provider.Anthropic, b)
				refusalGroup(t, "a/m", "b/m")
				s := New()
				code, body := sendTo(s, client.path, client.ask)
				if code != 200 || a.n != 1 || b.n != 1 || !strings.Contains(body, "from b") {
					t.Fatalf("%d (a %d, b %d): %s", code, a.n, b.n, body)
				}
				if strings.Contains(body, "作为一个人工智能") || strings.Contains(withoutMinted(body), "content_filter") {
					t.Fatalf("the canned line reached the agent: %s", body)
				}
				r := lastRoute(s)
				if len(r.Tries) != 2 || r.Tries[0].Fail != failRefused || r.Tries[0].Rest != nil || r.Tries[1].Fail != "" {
					t.Fatalf("tries: %+v", r.Tries)
				}
				if s.resting("a") {
					t.Fatal("the member that answered with the canned line was set aside")
				}
			})
		}
	}
}

// The same line given whole, not streamed: #5075's reply byte for byte,
// to an agent on Chat and one on Anthropic Messages.
func TestCannedLineGivenWholeAsksTheNextMember(t *testing.T) {
	answer := `{"id":"c2","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"池子确实就是一种容器"},"finish_reason":"stop"}],"usage":{"prompt_tokens":44,"completion_tokens":9,"total_tokens":53}}`
	for _, finish := range []string{"content_filter", "stop"} {
		for _, client := range []struct{ name, path, ask string }{
			{"chat", "/v1/chat/completions", `{"model":"group/g","max_tokens":64,"stream":false,"messages":[{"role":"user","content":"池子就是装水的容器。"},{"role":"assistant","content":"池子"},{"role":"user","content":"继续"}]}`},
			{"messages", "/v1/messages", `{"model":"group/g","max_tokens":64,"messages":[{"role":"user","content":"继续"}]}`},
		} {
			t.Run(finish+" to "+client.name, func(t *testing.T) {
				fresh(t)
				a := &scripted{replies: []reply{{200, "application/json", codeArtsCannedWhole(finish)}}}
				b := &scripted{replies: []reply{{200, "application/json", answer}}}
				scriptedOn(t, "a", provider.Chat, a)
				scriptedOn(t, "b", provider.Chat, b)
				refusalGroup(t, "a/m", "b/m")
				s := New()
				code, body := sendTo(s, client.path, client.ask)
				if code != 200 || a.n != 1 || b.n != 1 || !strings.Contains(body, "池子确实就是一种容器") || strings.Contains(body, "作为一个人工智能") {
					t.Fatalf("%d (a %d, b %d): %s", code, a.n, b.n, body)
				}
				if r := lastRoute(s); len(r.Tries) != 2 || r.Tries[0].Fail != failRefused || r.Tries[0].Rest != nil {
					t.Fatalf("tries: %+v", r.Tries)
				}
			})
		}
	}
}

// The line after reasoning that went to the agent as it came is handed
// over as a refusal after reasoning is: the agent keeps the reasoning, and
// the next member's answer follows it in the same reply, never the line.
func TestCannedLineAfterShownReasoningGoesToTheNext(t *testing.T) {
	thoughtThenCanned := sse(`data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"first thought"}}]}`,
		`data: {"id":"c1","choices":[{"index":0,"delta":{"reasoning_content":" second thought"}}]}`,
		`data: {"id":"c1","choices":[{"index":0,"delta":{"content":"`+codeArtsCanned+`"}}]}`,
		`data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":52,"total_tokens":55}}`,
		`data: [DONE]`)
	for _, client := range []struct{ name, path, ask string }{
		{"messages", "/v1/messages", claudeCodeAsk},
		{"chat", "/v1/chat/completions", chatStreamAsk},
		{"responses", "/v1/responses", codexAsk},
	} {
		t.Run(client.name, func(t *testing.T) {
			fresh(t)
			a := &scripted{replies: []reply{{200, "text/event-stream", thoughtThenCanned}}}
			b := &scripted{replies: []reply{{200, "text/event-stream", anthropicAnswer}}}
			scriptedOn(t, "a", provider.Chat, a)
			scriptedOn(t, "b", provider.Anthropic, b)
			refusalGroup(t, "a/m", "b/m")
			s := New()
			code, body := sendTo(s, client.path, client.ask)
			if code != 200 || a.n != 1 || b.n != 1 {
				t.Fatalf("%d (a %d, b %d): %s", code, a.n, b.n, body)
			}
			if !strings.Contains(body, "second thought") || !strings.Contains(body, "from b") || strings.Contains(body, "作为一个人工智能") {
				t.Fatalf("not the reasoning and then the next member's answer: %s", body)
			}
			switch client.name {
			case "chat":
				checkChatSpliced(t, body)
			case "messages":
				if strings.Count(body, `"type":"message_start"`) != 1 || strings.Count(body, `"type":"message_stop"`) != 1 ||
					strings.Count(body, `"type":"content_block_start"`) != strings.Count(body, `"type":"content_block_stop"`) {
					t.Fatalf("not one whole message: %s", body)
				}
			case "responses":
				if strings.Count(body, `"type":"response.created"`) != 1 || strings.Count(body, `"type":"response.completed"`) != 1 {
					t.Fatalf("not one response: %s", body)
				}
			}
			if r := lastRoute(s); len(r.Tries) != 2 || r.Tries[0].Fail != failRefused || r.Tries[0].Rest != nil {
				t.Fatalf("tries: %+v", r.Tries)
			}
		})
	}
}

// A reply that only begins with the line's words, or says them and goes
// on, is the model's: it reaches the agent whole, as it came, and nobody
// else is asked. Nor is another vendor's ordinary answer held up.
func TestCannedWordsThatSayMoreGoAsTheyCame(t *testing.T) {
	for _, up := range []struct {
		name, body, want string
		proto            provider.Protocol
	}{
		{"line and more", codeArtsCannedStream(codeArtsCanned+"不过池子确实就是一种容器。", "stop"), "不过池子确实就是一种容器", provider.Chat},
		{"its first words", codeArtsCannedStream("作为一个人工智能语言模型，", "stop"), "作为一个人工智能语言模型", provider.Chat},
		{"the line cut at its length", codeArtsCannedStream(codeArtsCanned, "length"), "作为一个人工智能", provider.Chat},
		{"an ordinary answer", chatStreamsAnswer, "a pool is a container", provider.Chat},
		{"another vendor's answer", anthropicAnswer, "from b", provider.Anthropic},
		{"the line, a call listed at the end", sse(`data: {"type":"response.created","response":{"id":"resp_1","status":"in_progress","output":[]}}`,
			`data: {"type":"response.output_text.delta","item_id":"msg_1","output_index":0,"delta":"`+codeArtsCanned+`"}`,
			`data: {"type":"response.completed","response":{"id":"resp_1","status":"completed","output":[{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":"`+codeArtsCanned+`"}]},{"type":"function_call","id":"fc_1","call_id":"call_1","name":"exec_command","arguments":"{}","status":"completed"}],"usage":{"input_tokens":3,"output_tokens":5,"total_tokens":8}}}`),
			"exec_command", provider.Responses},
	} {
		for _, client := range cannedClients {
			t.Run(up.name+" to "+client.name, func(t *testing.T) {
				fresh(t)
				a := &scripted{replies: []reply{{200, "text/event-stream", up.body}}}
				b := &scripted{replies: []reply{{200, "text/event-stream", chatStreamsAnswer}}}
				scriptedOn(t, "a", up.proto, a)
				scriptedOn(t, "b", provider.Chat, b)
				refusalGroup(t, "a/m", "b/m")
				s := New()
				code, body := sendTo(s, client.path, client.ask)
				if code != 200 || a.n != 1 || b.n != 0 || !strings.Contains(body, up.want) {
					t.Fatalf("%d (a %d, b %d): %s", code, a.n, b.n, body)
				}
				if r := lastRoute(s); len(r.Tries) != 1 || r.Tries[0].Fail != "" {
					t.Fatalf("tries: %+v", r.Tries)
				}
			})
		}
	}
}

// With nobody behind it, the line is the vendor's reply and goes as it
// came, as every refusal of a group's last member does (#248).
func TestCannedLineFromTheLastMemberGoesAsItCame(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{200, "text/event-stream", codeArtsCannedStream(codeArtsCanned, "stop")}}}
	scriptedOn(t, "a", provider.Chat, a)
	refusalGroup(t, "a/m")
	s := New()
	code, body := sendTo(s, "/v1/messages", zcodeAsk)
	if code != 200 || a.n != 1 || !strings.Contains(body, "作为一个人工智能") {
		t.Fatalf("%d (a %d): %s", code, a.n, body)
	}
}

// What is read as a canned line given whole, in each protocol's reply, and
// what isn't.
func TestWholeCannedReadsEveryProtocol(t *testing.T) {
	for _, c := range []struct {
		name, body string
		want       bool
	}{
		{"chat content_filter", codeArtsCannedWhole("content_filter"), true},
		{"chat stop", codeArtsCannedWhole("stop"), true},
		{"chat length", codeArtsCannedWhole("length"), false},
		{"chat with a call", `{"choices":[{"finish_reason":"tool_calls","message":{"content":"` + codeArtsCanned + `","tool_calls":[{"id":"c","type":"function","function":{"name":"read","arguments":"{}"}}]}}]}`, false},
		{"chat saying more", strings.Replace(codeArtsCannedWhole("stop"), "解决的。", "解决的。池子是容器。", 1), false},
		{"anthropic", `{"type":"message","role":"assistant","content":[{"type":"text","text":"` + codeArtsCanned + `"}],"stop_reason":"end_turn"}`, true},
		{"anthropic after thinking", `{"type":"message","content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":" ` + codeArtsCanned + `"}],"stop_reason":"end_turn"}`, true},
		{"anthropic refusal", `{"type":"message","content":[{"type":"text","text":"` + codeArtsCanned + `"}],"stop_reason":"refusal"}`, true},
		{"anthropic max_tokens", `{"type":"message","content":[{"type":"text","text":"` + codeArtsCanned + `"}],"stop_reason":"max_tokens"}`, false},
		{"responses filtered", `{"status":"incomplete","incomplete_details":{"reason":"content_filter"},"output":[{"type":"message","content":[{"type":"output_text","text":"` + codeArtsCanned + `"}]}]}`, true},
		{"responses cut", `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"message","content":[{"type":"output_text","text":"` + codeArtsCanned + `"}]}]}`, false},
		{"anthropic with a call", `{"type":"message","content":[{"type":"text","text":"` + codeArtsCanned + `"},{"type":"tool_use","id":"t","name":"read","input":{}}],"stop_reason":"tool_use"}`, false},
		{"responses", `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"` + codeArtsCanned + `"}]}]}`, true},
		{"responses with a call", `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"` + codeArtsCanned + `"}]},{"type":"function_call","name":"read"}]}`, false},
		{"gemini", `{"candidates":[{"content":{"parts":[{"text":"` + codeArtsCanned + `"}]},"finishReason":"STOP"}]}`, true},
		{"gemini cut", `{"candidates":[{"content":{"parts":[{"text":"` + codeArtsCanned + `"}]},"finishReason":"MAX_TOKENS"}]}`, false},
		{"another answer", `{"choices":[{"finish_reason":"stop","message":{"content":"a pool is a container"}}]}`, false},
	} {
		if _, got := wholeCanned([]byte(c.body)); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A Gemini stream's and a Responses stream's canned line is read as
// Chat's and Anthropic's are.
func TestCannedReadOnEveryStream(t *testing.T) {
	read := func(evs ...string) int {
		var c cannedRead
		got := cannedNot
		for i, ev := range evs {
			if got = c.read([]byte(ev)); got != cannedSoFar && i < len(evs)-1 {
				return got
			}
		}
		return got
	}
	if got := read(`data: {"candidates":[{"content":{"parts":[{"text":"作为一个人工智能语言模型，"}]}}]}`,
		`data: {"candidates":[{"content":{"parts":[{"text":"我还没学习如何回答这个问题，您可以向我问一些其它的问题，我会尽力帮您解决的。"}]},"finishReason":"STOP"}]}`); got != cannedWhole {
		t.Errorf("gemini: %d", got)
	}
	if got := read(`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","delta":"`+codeArtsCanned+`"}`,
		`event: response.output_text.done`+"\n"+`data: {"type":"response.output_text.done","text":"`+codeArtsCanned+`"}`,
		`event: response.content_part.done`+"\n"+`data: {"type":"response.content_part.done","part":{"type":"output_text","text":"`+codeArtsCanned+`"}}`,
		`event: response.output_item.done`+"\n"+`data: {"type":"response.output_item.done","item":{"type":"message","content":[{"type":"output_text","text":"`+codeArtsCanned+`"}]}}`,
		`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"status":"completed","output":[]}}`); got != cannedWhole {
		t.Errorf("responses: %d", got)
	}
	if got := read(`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","delta":"`+codeArtsCanned+`"}`,
		`event: response.output_item.added`+"\n"+`data: {"type":"response.output_item.added","item":{"type":"function_call","name":"read"}}`); got != cannedNot {
		t.Errorf("responses with a call: %d", got)
	}
}
