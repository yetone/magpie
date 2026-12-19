package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Tool call arguments carrying integers beyond Number.MAX_SAFE_INTEGER
// (±9007199254740991) survive Go protocol translation across Anthropic,
// OpenAI Chat, OpenAI Responses, and Gemini without float64 rounding
// (ZeroX2017 on X).
func TestProtocolTranslationPreservesUnsafeIntegers(t *testing.T) {
	const (
		posBig = `9007199254740993`
		negBig = `-9007199254740993`
		u64Max = `18446744073709551615`
	)

	// 1. Anthropic request -> Chat / Responses / Gemini upstreams
	anthBody := []byte(`{
		"model":"m",
		"max_tokens":64,
		"messages":[
			{"role":"user","content":"lookup"},
			{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"db_get","input":{"order_id":` + posBig + `,"neg_id":` + negBig + `,"u64":` + u64Max + `}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok"}]}
		]
	}`)
	req, err := parseAnthropic(anthBody)
	if err != nil {
		t.Fatalf("parseAnthropic: %v", err)
	}
	for _, dst := range []provider.Protocol{provider.Anthropic, provider.Chat, provider.Responses, provider.Gemini} {
		built, err := build(dst, req, "m", "", false)
		if err != nil {
			t.Fatalf("build Anthropic->%s: %v", dst, err)
		}
		s := string(built)
		for _, want := range []string{posBig, negBig, u64Max} {
			if !strings.Contains(s, want) {
				t.Errorf("Anthropic->%s lost %s:\n%s", dst, want, s)
			}
		}
		if strings.Contains(s, `9007199254740992`) {
			t.Errorf("Anthropic->%s rounded %s to 9007199254740992:\n%s", dst, posBig, s)
		}
	}

	// 2. Chat request -> Anthropic / Responses / Gemini upstreams
	chatBody := []byte(`{
		"model":"m",
		"messages":[
			{"role":"user","content":"lookup"},
			{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"db_get","arguments":"{\"order_id\":` + posBig + `,\"neg_id\":` + negBig + `,\"u64\":` + u64Max + `}"}}]},
			{"role":"tool","tool_call_id":"call_1","content":"ok"}
		]
	}`)
	chatReq, err := parseChat(chatBody)
	if err != nil {
		t.Fatalf("parseChat: %v", err)
	}
	for _, dst := range []provider.Protocol{provider.Anthropic, provider.Chat, provider.Responses, provider.Gemini} {
		built, err := build(dst, chatReq, "m", "", false)
		if err != nil {
			t.Fatalf("build Chat->%s: %v", dst, err)
		}
		s := string(built)
		for _, want := range []string{posBig, negBig, u64Max} {
			if !strings.Contains(s, want) {
				t.Errorf("Chat->%s lost %s:\n%s", dst, want, s)
			}
		}
	}

	// 3. Gemini request -> Anthropic / Chat / Responses / Gemini / Vertex upstreams
	gemBody := []byte(`{
		"contents":[
			{"role":"user","parts":[{"text":"lookup"}]},
			{"role":"model","parts":[{"functionCall":{"name":"db_get","args":{"order_id":` + posBig + `,"neg_id":` + negBig + `,"u64":` + u64Max + `}}}]},
			{"role":"user","parts":[{"functionResponse":{"name":"db_get","response":{"result":"ok"}}}]}
		]
	}`)
	gemReq, err := parseGemini(gemBody)
	if err != nil {
		t.Fatalf("parseGemini: %v", err)
	}
	for _, dst := range []provider.Protocol{provider.Anthropic, provider.Chat, provider.Responses, provider.Gemini} {
		built, err := build(dst, gemReq, "m", "", false)
		if err != nil {
			t.Fatalf("build Gemini->%s: %v", dst, err)
		}
		s := string(built)
		for _, want := range []string{posBig, negBig, u64Max} {
			if !strings.Contains(s, want) {
				t.Errorf("Gemini->%s lost %s:\n%s", dst, want, s)
			}
		}
	}
	if vb, err := buildVertex(anthReqOr(t, anthBody), "gemini-3-flash"); err != nil {
		t.Fatalf("buildVertex: %v", err)
	} else {
		for _, want := range []string{posBig, negBig, u64Max} {
			if !strings.Contains(string(vb), want) {
				t.Errorf("Anthropic->vertex lost %s:\n%s", want, vb)
			}
		}
	}

	// 4. Non-streaming reply renderers preserve unsafe integers in ToolCall args.
	res := Result{
		ID:    "msg_1",
		Model: "m",
		Stop:  "tool_use",
		Parts: []Part{{
			Kind: ToolCall,
			ID:   "call_1",
			Name: "db_get",
			Args: []byte(`{"order_id":` + posBig + `,"neg_id":` + negBig + `,"u64":` + u64Max + `}`),
		}},
	}
	for name, out := range map[string][]byte{
		"anthropic": renderAnthropic(res, "m"),
		"chat":      renderChat(res, "m", nil),
		"responses": renderResponses(res, "m", nil),
		"gemini":    renderGemini(res, "m"),
	} {
		for _, want := range []string{posBig, negBig, u64Max} {
			if !strings.Contains(string(out), want) {
				t.Errorf("render %s lost %s:\n%s", name, want, out)
			}
		}
	}
}

func anthReqOr(t *testing.T, body []byte) *Request {
	t.Helper()
	r, err := parseAnthropic(body)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
