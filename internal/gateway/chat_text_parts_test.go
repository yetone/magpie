package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// stringContentOnly answers as an OpenAI-compatible server whose Chat
// schema takes a message's content as a string alone (pydantic, as the
// Intern discovery API's Atria answered DeepSeek Harness on Discord): a
// 422 with one "Input should be a valid string" per message whose content
// is a list, the list itself as the error's "input".
func stringContentOnly(body []byte) (int, string) {
	var q struct {
		Messages []map[string]json.RawMessage `json:"messages"`
	}
	json.Unmarshal(body, &q)
	var errs []string
	for i, m := range q.Messages {
		c := bytes.TrimSpace(m["content"])
		if len(c) > 0 && c[0] == '[' {
			errs = append(errs, fmt.Sprintf(`{"type":"string_type","loc":["body","messages",%d,"content"],"msg":"Input should be a valid string","input":%s}`, i, c))
		}
	}
	if len(errs) == 0 {
		return 0, ""
	}
	return 422, `{"detail":[` + strings.Join(errs, ",") + `]}`
}

// strictToolContent answers as the OpenCode Go backend in #8457 does a
// tool message whose content is a list: a 422 string_type at that
// message's content. The same server takes lists in user content.
func strictToolContent(body []byte) (int, string) {
	var q struct {
		Messages []map[string]json.RawMessage `json:"messages"`
	}
	json.Unmarshal(body, &q)
	var errs []string
	for i, m := range q.Messages {
		var role string
		json.Unmarshal(m["role"], &role)
		c := bytes.TrimSpace(m["content"])
		if role == "tool" && len(c) > 0 && c[0] == '[' {
			errs = append(errs, fmt.Sprintf(`{"type":"string_type","loc":["body","messages",%d,"content"],"msg":"Input should be a valid string","input":%s}`, i, c))
		}
	}
	if len(errs) == 0 {
		return 0, ""
	}
	return 422, `{"detail":[` + strings.Join(errs, ",") + `]}`
}

// OpenCode Go sends a Chat tool message's screenshots as image_url parts in
// its content. Some backends take a tool message's content as a string
// alone (#8457). Tool text stays there as a string, images from the same
// run of tool messages follow in one user message, and a user message
// already there takes them at its start.
func TestChatRelayToolImagesFollowToolMessages(t *testing.T) {
	f := &fake{t: t, reply: chatWholeOK, ctype: "application/json", refuse: strictToolContent}
	up := setup(t, provider.Chat, f)
	chatProvider(t, up.URL, provider.Provider{ID: "opencode-go", Models: []string{"deepseek-v4.1-flash"}})
	code, body := postTo(t, New(), "/v1/chat/completions", `{"model":"opencode-go/deepseek-v4.1-flash","stream":false,
		"messages":[
			{"role":"user","content":"open the preview"},
			{"role":"assistant","content":null,"tool_calls":[
				{"id":"call_1","type":"function","function":{"name":"screenshot","arguments":"{}"}},
				{"id":"call_2","type":"function","function":{"name":"inspect","arguments":"{}"}}]},
			{"role":"tool","tool_call_id":"call_1","content":[
				{"type":"text","text":"screenshot below"},
				{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA","detail":"high"}},
				{"type":"text","text":"look at the dialog"}]},
			{"role":"tool","tool_call_id":"call_2","content":[
				{"type":"image_url","image_url":{"url":"data:image/png;base64,BBBB"}}]},
			{"role":"user","content":"what changed?"}
		]}`)
	if code != 200 || f.calls != 1 {
		t.Fatalf("%d after %d calls, sent %s: %s", code, f.calls, f.got, body)
	}
	want := []string{
		`{"role":"user","content":"open the preview"}`,
		`{"role":"assistant","content":null,"reasoning_content":" ","tool_calls":[
			{"id":"call_1","type":"function","function":{"name":"screenshot","arguments":"{}"}},
			{"id":"call_2","type":"function","function":{"name":"inspect","arguments":"{}"}}]}`,
		`{"role":"tool","tool_call_id":"call_1","content":"screenshot below\nlook at the dialog\n\n[The tool returned an image; it follows in the next message.]"}`,
		`{"role":"tool","tool_call_id":"call_2","content":"[The tool returned an image; it follows in the next message.]"}`,
		`{"role":"user","content":[
			{"type":"text","text":"[From the result of screenshot (tool call call_1):]"},
			{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA","detail":"high"}},
			{"type":"text","text":"[From the result of inspect (tool call call_2):]"},
			{"type":"image_url","image_url":{"url":"data:image/png;base64,BBBB"}},
			{"type":"text","text":"what changed?"}]}`,
	}
	got := sentMessages(t, f.got)
	if len(got) != len(want) {
		t.Fatalf("sent %s", f.got)
	}
	for i, w := range want {
		sameJSON(t, got[i], w)
	}
}

// When no user message follows a run of tool messages, the images go in a
// new user message directly after the run. A tool list containing a part
// other than exact text or image_url is left alone.
func TestToolImagesFollowToolMessagesNoFollowingUser(t *testing.T) {
	body := []byte(`{"model":"m","messages":[
		{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"read","arguments":"{}"}}]},
		{"role":"tool","tool_call_id":"call_1","content":[{"type":"text","text":"read"},{"type":"image_url","image_url":{"url":"x"}}]}
	]}`)
	got := sentMessages(t, toolImagesFollowToolMessages(body))
	want := []string{
		`{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"read","arguments":"{}"}}]}`,
		`{"role":"tool","tool_call_id":"call_1","content":"read\n\n[The tool returned an image; it follows in the next message.]"}`,
		`{"role":"user","content":[{"type":"text","text":"[From the result of read (tool call call_1):]"},{"type":"image_url","image_url":{"url":"x"}}]}`,
	}
	if len(got) != len(want) {
		t.Fatalf("sent %s", got)
	}
	for i, w := range want {
		sameJSON(t, got[i], w)
	}

	kept := []byte(`{"model":"m","messages":[{"role":"tool","tool_call_id":"call_1","content":[
		{"type":"image_url","image_url":{"url":"x"},"cache_control":{"type":"ephemeral"}}]}]}`)
	if out := toolImagesFollowToolMessages(kept); !bytes.Equal(out, kept) {
		t.Fatalf("a marked image part was rewritten: %s", out)
	}
}

// A user message already after the tool results can be a list itself. The
// moved parts go at its start and its own parts stay in order.
func TestToolImagesMergeIntoUserArray(t *testing.T) {
	body := []byte(`{"model":"m","messages":[
		{"role":"tool","tool_call_id":"call_1","content":[
			{"type":"image_url","image_url":{"url":"x"}}]},
		{"role":"user","content":[
			{"type":"text","text":"compare"},{"type":"image_url","image_url":{"url":"y"}}]}
	]}`)
	got := sentMessages(t, toolImagesFollowToolMessages(body))
	want := []string{
		`{"role":"tool","tool_call_id":"call_1","content":"[The tool returned an image; it follows in the next message.]"}`,
		`{"role":"user","content":[
			{"type":"text","text":"[From the result of tool call call_1:]"},
			{"type":"image_url","image_url":{"url":"x"}},
			{"type":"text","text":"compare"},
			{"type":"image_url","image_url":{"url":"y"}}]}`,
	}
	if len(got) != len(want) {
		t.Fatalf("sent %s", toolImagesFollowToolMessages(body))
	}
	for i, w := range want {
		sameJSON(t, got[i], w)
	}
}

func TestToolImagesWithMultilineContent(t *testing.T) {
	body := []byte(`{"messages":[{"role":"tool","tool_call_id":"shot","content" :
		[{"type":"image_url","image_url":{"url":"image.png"}}]}]}`)
	got := sentMessages(t, toolImagesFollowToolMessages(body))
	if len(got) != 2 {
		t.Fatalf("want tool followed by user, got %s", got)
	}
	sameJSON(t, got[0], `{"role":"tool","tool_call_id":"shot","content":"[The tool returned an image; it follows in the next message.]"}`)
	sameJSON(t, got[1], `{"role":"user","content":[{"type":"text","text":"[From the result of tool call shot:]"},{"type":"image_url","image_url":{"url":"image.png"}}]}`)
}

// Two images from one tool are told of as two, and a body whose images are
// the user's own, or whose tool message is already a string, goes byte for
// byte as the client sent it.
func TestToolImagesLeaveTheRestAlone(t *testing.T) {
	two := []byte(`{"messages":[{"role":"tool","tool_call_id":"c","content":[{"type":"image_url","image_url":{"url":"a"}},{"type":"image_url","image_url":{"url":"b"}}]}]}`)
	got := sentMessages(t, toolImagesFollowToolMessages(two))
	if len(got) != 2 {
		t.Fatalf("sent %s", got)
	}
	sameJSON(t, got[0], `{"role":"tool","tool_call_id":"c","content":"[The tool returned 2 images; they follow in the next message.]"}`)
	for _, body := range []string{
		`{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"x"}}]}]}`,
		`{"model":"m", "messages":[{"role":"assistant","content":null,"tool_calls":[{"id":"c","type":"function","function":{"name":"read","arguments":"{}"}}]},
			{"role":"tool","tool_call_id":"c","content":"text \"image_url\" only"},{"role":"user","content":[{"type":"image_url","image_url":{"url":"x"}}]}]}`,
	} {
		if out := toolImagesFollowToolMessages([]byte(body)); string(out) != body {
			t.Errorf("rewritten:\n%s\nto\n%s", body, out)
		}
	}
}

// DeepSeek Harness (pi-ai's openai-completions) sends every user message
// as a list of text parts, its system prompt, assistant text and tool
// results as strings. Relayed as it came to a custom provider on OpenAI
// compatible whose server takes a string alone, every request was turned
// away. The lists go as the string they say, the rest as it was sent.
func TestChatRelayTextPartsAsString(t *testing.T) {
	f := &fake{t: t, reply: chatWholeOK, ctype: "application/json", refuse: stringContentOnly}
	up := setup(t, provider.Chat, f)
	chatProvider(t, up.URL, provider.Provider{ID: "atria", Models: []string{"Atria-Dawn"}})
	code, body := postTo(t, New(), "/v1/chat/completions", `{"model":"atria/Atria-Dawn","stream":false,
		"tools":[{"type":"function","function":{"name":"read","parameters":{"type":"object","properties":{"path":{"type":"string"}}}}}],
		"messages":[
		{"role":"system","content":"You are dsh. <rules> & more"},
		{"role":"user","content":[{"type":"text","text":"read a.go"}]},
		{"role":"assistant","content":"Reading.","tool_calls":[{"id":"call_1","type":"function","function":{"name":"read","arguments":"{\"path\":\"a.go\"}"}}]},
		{"role":"tool","content":"package a","tool_call_id":"call_1"},
		{"role":"user","content":[{"text":"now <b>","type":"text"},{"type":"text","text":"and c.go"}]}]}`)
	if code != 200 || f.calls != 1 {
		t.Fatalf("%d after %d calls, sent %s: %s", code, f.calls, f.got, body)
	}
	want := []string{
		`{"role":"system","content":"You are dsh. <rules> & more"}`,
		`{"role":"user","content":"read a.go"}`,
		`{"role":"assistant","content":"Reading.","tool_calls":[{"id":"call_1","type":"function","function":{"name":"read","arguments":"{\"path\":\"a.go\"}"}}]}`,
		`{"role":"tool","content":"package a","tool_call_id":"call_1"}`,
		`{"role":"user","content":"now <b>\nand c.go"}`,
	}
	got := sentMessages(t, f.got)
	if len(got) != len(want) {
		t.Fatalf("sent %s", f.got)
	}
	for i, w := range want {
		sameJSON(t, got[i], w)
	}
}

// A list with anything but plain text in it stays a list: an image, a
// cache point (OpenRouter's Claude), a part of another type. A body with
// no list of parts comes back byte for byte, and in one with, every byte
// around the lists joined stays as sent.
func TestTextPartsAsStringOnlyPlainText(t *testing.T) {
	clean := []byte(`{"model":"m","messages":[{"role":"user","content":"a <b> & c"},{"role":"assistant","content":"x","n":1.50}]}`)
	if got := textPartsAsString(clean); !bytes.Equal(got, clean) {
		t.Fatalf("a clean body was rewritten: %s", got)
	}
	for _, kept := range []string{
		`[{"type":"text","text":"see"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]`,
		`[{"type":"text","text":"long prompt","cache_control":{"type":"ephemeral"}}]`,
		`[{"type":"thinking","thinking":"hm"},{"type":"text","text":"ok"}]`,
		`[{"type":"input_text","text":"hi"}]`,
		`[{"type":"text"}]`,
		`["hi"]`,
		`[]`,
	} {
		body := []byte(`{"model":"m","messages":[{"role":"user","content":` + kept + `}]}`)
		if got := textPartsAsString(body); !bytes.Equal(got, body) {
			t.Errorf("%s was rewritten: %s", kept, got)
		}
	}
	body := []byte(`{"model":"m","temperature":0.70,"messages":[{"role":"user","content": [{"type":"text","text":"a <b>"}]},{"role":"user","content":[{"type":"image_url","image_url":{"url":"x"}}]},{"role":"user","content":[{"type":"text","text":"b"},{"type":"text","text":"c"}],"name":"u"}],"stream":true}`)
	want := `{"model":"m","temperature":0.70,"messages":[{"role":"user","content": "a <b>"},{"role":"user","content":[{"type":"image_url","image_url":{"url":"x"}}]},{"role":"user","content":"b\nc","name":"u"}],"stream":true}`
	if got := textPartsAsString(body); string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// A relayed Chat turn is read where it lies, its tool outputs passed by
// unread: each of the two rewrites copied the messages (topGet) and
// unescaped every string content whole to ask whether it was a list, ~3x
// the body each (precis1onz on X: a 512 MiB container went over with a few
// 10 MB agent turns at once).
func TestChatRewritesLeaveToolOutputsUnread(t *testing.T) {
	out := strings.Repeat(`    return self.v[\"k\"]  # line\n`, 20_000) // ~700 KB, escaped
	var msgs []string
	msgs = append(msgs, `{"role":"user","content":[{"type":"text","text":"see"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]}`)
	for i := range 6 {
		msgs = append(msgs, fmt.Sprintf(`{"role":"assistant","content":null,"tool_calls":[{"id":"c%d","type":"function","function":{"name":"read","arguments":"{}"}}]}`, i))
		msgs = append(msgs, fmt.Sprintf(`{"role":"tool","tool_call_id":"c%d","content":"%s"}`, i, out))
	}
	body := []byte(`{"model":"m","messages":[` + strings.Join(msgs, ",") + `]}`)
	if !json.Valid(body) {
		t.Fatal("the fixture isn't JSON")
	}
	for _, c := range []struct {
		name string
		f    func([]byte) []byte
	}{{"textPartsAsString", textPartsAsString}, {"toolImagesFollowToolMessages", toolImagesFollowToolMessages}} {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		got := c.f(body)
		runtime.ReadMemStats(&after)
		if !bytes.Equal(got, body) {
			t.Fatalf("%s changed a body with nothing to change", c.name)
		}
		if used := after.TotalAlloc - before.TotalAlloc; used > uint64(len(body))/4 {
			t.Errorf("%s allocated %d KB over a %d KB body", c.name, used>>10, len(body)>>10)
		} else {
			t.Logf("%s allocated %d KB over a %d KB body", c.name, used>>10, len(body)>>10)
		}
	}
}
