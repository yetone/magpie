package gateway

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// #10257: native Gemini clients (such as Antigravity Desktop IDE) omit id on
// historical functionCall/functionResponse parts. decodeGemini must synthesize
// deterministic ordinal IDs (call_g_1, call_g_2, ...) so consecutive turns
// produce byte-identical translated prefixes across Chat (including synthetic
// tool-image follow-up messages for agy-tui), Anthropic and Responses, and
// skip any explicit IDs already present in g.Contents.
func TestGeminiIdlessCallIDsDeterministicPrefix(t *testing.T) {
	const tinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	prefixContents := `{"role":"user","parts":[{"text":"inspect shot.png"}]},` +
		`{"role":"model","parts":[{"functionCall":{"name":"read_file","args":{"path":"shot.png"}}}]},` +
		`{"role":"user","parts":[{"functionResponse":{"name":"read_file","response":{"output":"ok"},"parts":[{"inlineData":{"mimeType":"image/png","data":"` + tinyPNG + `"}}]}}]},` +
		`{"role":"model","parts":[{"functionCall":{"name":"read_file","args":{"path":"a.go"}}},{"functionCall":{"name":"read_file","args":{"path":"b.go"}}}]},` +
		`{"role":"user","parts":[{"functionResponse":{"name":"read_file","response":{"output":"pkg a"}}},{"functionResponse":{"name":"read_file","response":{"output":"pkg b"}}}]}`

	turn1Body := []byte(`{"contents":[` + prefixContents + `]}`)
	turn2Body := []byte(`{"contents":[` + prefixContents + `,` +
		`{"role":"model","parts":[{"text":"looks good"}]},` +
		`{"role":"user","parts":[{"text":"now check c.go"}]}]}`)

	r1, err := parseGemini(turn1Body)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := parseGemini(turn2Body)
	if err != nil {
		t.Fatal(err)
	}

	// Deterministic IDs across separate parseGemini calls
	var ids1, ids2 []string
	for _, m := range r1.Messages {
		for _, p := range m.Parts {
			if p.Kind == ToolCall {
				ids1 = append(ids1, p.ID)
			}
			if p.Kind == ToolResult {
				ids1 = append(ids1, "res:"+p.CallID)
			}
		}
	}
	for _, m := range r2.Messages[:len(r1.Messages)] {
		for _, p := range m.Parts {
			if p.Kind == ToolCall {
				ids2 = append(ids2, p.ID)
			}
			if p.Kind == ToolResult {
				ids2 = append(ids2, "res:"+p.CallID)
			}
		}
	}
	wantIDs := []string{"call_g_1", "res:call_g_1", "call_g_2", "call_g_3", "res:call_g_2", "res:call_g_3"}
	if strings.Join(ids1, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("turn1 ids = %v, want %v", ids1, wantIDs)
	}
	if strings.Join(ids2, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("turn2 prefix ids = %v, want %v", ids2, wantIDs)
	}

	// Byte-identical translated prefixes across Chat (including synthetic image user message), Anthropic and Responses
	for _, tc := range []struct {
		name  string
		proto provider.Protocol
		field string
	}{
		{"chat", provider.Chat, "messages"},
		{"anthropic", provider.Anthropic, "messages"},
		{"responses", provider.Responses, "input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b1, err := build(tc.proto, r1, "gpt-5.5", "", false)
			if err != nil {
				t.Fatalf("turn1 build: %v", err)
			}
			b2, err := build(tc.proto, r2, "gpt-5.5", "", false)
			if err != nil {
				t.Fatalf("turn2 build: %v", err)
			}
			a1 := gjson.GetBytes(b1, tc.field).Array()
			a2 := gjson.GetBytes(b2, tc.field).Array()
			if len(a1) == 0 || len(a2) <= len(a1) {
				t.Fatalf("%s lengths: turn1=%d turn2=%d", tc.name, len(a1), len(a2))
			}
			for i := range a1 {
				got1, got2 := a1[i].Raw, a2[i].Raw
				// Anthropic places a moving ephemeral cache_control breakpoint on
				// the final user message of each request, so only that trailing
				// message differs in cache_control once another turn is appended.
				if tc.proto == provider.Anthropic && i == len(a1)-1 {
					got1 = strings.ReplaceAll(got1, `,"cache_control":{"type":"ephemeral"}`, "")
					got2 = strings.ReplaceAll(got2, `,"cache_control":{"type":"ephemeral"}`, "")
				}
				if !bytes.Equal([]byte(got1), []byte(got2)) {
					t.Fatalf("%s prefix[%d] drifted across turns:\nturn1: %s\nturn2: %s", tc.name, i, a1[i].Raw, a2[i].Raw)
				}
			}
			if tc.proto == provider.Chat && !strings.Contains(string(b1), "[From the result of read_file (tool call call_g_1):]") {
				t.Errorf("chat synthetic image follow-up missing deterministic call_g_1: %s", b1)
			}
		})
	}
}

func TestGeminiIdlessCallIDsSkipExplicitCollisions(t *testing.T) {
	body := []byte(`{"contents":[
		{"role":"user","parts":[{"text":"go"}]},
		{"role":"model","parts":[
			{"functionCall":{"name":"a","args":{}}},
			{"functionCall":{"id":"call_g_1","name":"b","args":{}}},
			{"functionCall":{"name":"c","args":{}}}
		]},
		{"role":"user","parts":[
			{"functionResponse":{"name":"a","response":{"ok":true}}},
			{"functionResponse":{"id":"call_g_1","name":"b","response":{"ok":true}}},
			{"functionResponse":{"name":"c","response":{"ok":true}}},
			{"functionResponse":{"id":"call_g_3","name":"d","response":{"ok":true}}}
		]}
	]}`)
	r, err := parseGemini(body)
	if err != nil {
		t.Fatal(err)
	}
	var calls, results []string
	for _, m := range r.Messages {
		for _, p := range m.Parts {
			switch p.Kind {
			case ToolCall:
				calls = append(calls, p.Name+"="+p.ID)
			case ToolResult:
				results = append(results, p.Name+"="+p.CallID)
			}
		}
	}
	// call_g_1 and call_g_3 are explicitly present in g.Contents, so the two
	// id-less calls must get call_g_2 and call_g_4 without colliding.
	if got, want := strings.Join(calls, ","), "a=call_g_2,b=call_g_1,c=call_g_4"; got != want {
		b, _ := json.Marshal(r.Messages)
		t.Fatalf("calls = %q, want %q (messages=%s)", got, want, b)
	}
	if got, want := strings.Join(results, ","), "a=call_g_2,b=call_g_1,c=call_g_4,d=call_g_3"; got != want {
		t.Fatalf("results = %q, want %q", got, want)
	}
}
