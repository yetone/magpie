package gateway

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Gemini's thought signatures as its thought-signatures guide gives them:
// on the first function call of a step (parallel calls after it go
// unsigned), and on the last text part of a reply with no call, which a
// stream may send as an empty text part of its own (#1445, XYenon).
const (
	gSigCall = "CiQB0e2Kb7Zk8n1sX3qS4Q2iQh3VJb9K1Z0yR5mT6uW7xY8zA9BCsQEKrgEB0e2Kb2w=="
	gSigText = "CiUB0e2Kb3Xn8pQ4rT6vW8yA0cE2gI4kM6oQ8sU0wY2aC4eG6iK8mO0q"
)

// A Gemini request's signatures go back to Gemini as the client gave
// them: on the signed call, not on the call after it, and on the text.
// The old build put skip_thought_signature_validator on every call and
// dropped the text's.
func TestGeminiSignaturesGoBackAsTheyCame(t *testing.T) {
	body := `{"model":"gemini-3-pro-preview","contents":[
		{"role":"user","parts":[{"text":"Check flight AA100 and the weather in Paris."}]},
		{"role":"model","parts":[
			{"functionCall":{"name":"check_flight","args":{"flight":"AA100"}},"thoughtSignature":"` + gSigCall + `"},
			{"functionCall":{"name":"get_weather","args":{"location":"Paris"}}}]},
		{"role":"user","parts":[
			{"functionResponse":{"name":"check_flight","response":{"status":"on time"}}},
			{"functionResponse":{"name":"get_weather","response":{"temp":"15C"}}}]},
		{"role":"model","parts":[{"text":"AA100 is on time, and it's 15C in Paris.","thoughtSignature":"` + gSigText + `"}]},
		{"role":"user","parts":[{"text":"Thanks!"}]}]}`
	req, err := parse(provider.Gemini, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	type gContents struct {
		Contents []struct {
			Parts []map[string]any `json:"parts"`
		} `json:"contents"`
	}
	gemini, err := build(provider.Gemini, req, "gemini-3-pro-preview", "generativelanguage.googleapis.com", false)
	if err != nil {
		t.Fatal(err)
	}
	var ca struct {
		Request gContents `json:"request"`
	}
	if err := json.Unmarshal(buildCodeAssist(req, "gemini-3-pro-preview", "gemini"), &ca); err != nil {
		t.Fatal(err)
	}
	var g gContents
	if err := json.Unmarshal(gemini, &g); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]gContents{"Gemini API": g, "Code Assist": ca.Request} {
		if len(c.Contents) != 5 {
			t.Fatalf("%s: %d contents", name, len(c.Contents))
		}
		calls, text := c.Contents[1].Parts, c.Contents[3].Parts
		if len(calls) != 2 || calls[0]["thoughtSignature"] != gSigCall || calls[1]["thoughtSignature"] != nil {
			t.Fatalf("%s: calls %v", name, calls)
		}
		if len(text) != 1 || text[0]["thoughtSignature"] != gSigText {
			t.Fatalf("%s: text %v", name, text)
		}
	}
}

// geminiCallStream is a Code Assist stream answering with a signed call
// and an unsigned one after it.
var geminiCallStream = []string{
	`{"response":{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"check_flight","args":{"flight":"AA100"}},"thoughtSignature":"` + gSigCall + `"}]}}],"modelVersion":"gemini-3-pro-preview","responseId":"r1"}}`,
	`{"response":{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"get_weather","args":{"location":"Paris"}}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":20,"totalTokenCount":30},"modelVersion":"gemini-3-pro-preview","responseId":"r1"}}`,
}

// geminiTextStream is one answering in text, its signature in an empty
// text part of its own at the end.
var geminiTextStream = []string{
	`{"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"AA100 is on time."}]}}],"modelVersion":"gemini-3-pro-preview","responseId":"r2"}}`,
	`{"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"","thoughtSignature":"` + gSigText + `"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5,"totalTokenCount":15},"modelVersion":"gemini-3-pro-preview","responseId":"r2"}}`,
}

// geminiReplyParts is every part a Gemini client was given, streamed or
// whole.
func geminiReplyParts(msgs ...map[string]any) []map[string]any {
	var out []map[string]any
	for _, m := range msgs {
		cands, _ := m["candidates"].([]any)
		for _, c := range cands {
			content, _ := c.(map[string]any)["content"].(map[string]any)
			parts, _ := content["parts"].([]any)
			for _, p := range parts {
				out = append(out, p.(map[string]any))
			}
		}
	}
	return out
}

// A Gemini client is given the signatures where Gemini gives them: on the
// signed call, with the call's own id, and on the text. The old decoder
// dropped both.
func TestGeminiReplyKeepsSignatures(t *testing.T) {
	for _, whole := range []bool{false, true} {
		var calls, texts []map[string]any
		var parts []map[string]any
		if whole {
			parts = geminiReplyParts(translateWhole(t, provider.CodeAssist, provider.Gemini, geminiCallStream...))
			parts = append(parts, geminiReplyParts(translateWhole(t, provider.CodeAssist, provider.Gemini, geminiTextStream...))...)
		} else {
			parts = geminiReplyParts(translateStream(t, provider.CodeAssist, provider.Gemini, geminiCallStream...)...)
			parts = append(parts, geminiReplyParts(translateStream(t, provider.CodeAssist, provider.Gemini, geminiTextStream...)...)...)
		}
		for _, p := range parts {
			if p["functionCall"] != nil {
				calls = append(calls, p)
			} else if p["text"] != nil {
				texts = append(texts, p)
			}
		}
		if len(calls) != 2 || calls[0]["thoughtSignature"] != gSigCall || calls[1]["thoughtSignature"] != nil {
			t.Fatalf("whole=%v: calls %v", whole, calls)
		}
		if id, _ := calls[0]["functionCall"].(map[string]any)["id"].(string); strings.Contains(id, sigMark) {
			t.Fatalf("whole=%v: the signature left in the call's id %q", whole, id)
		}
		signed := false
		for _, p := range texts {
			if p["thoughtSignature"] == gSigText {
				signed = true
			}
		}
		if !signed {
			t.Fatalf("whole=%v: text's signature lost: %v", whole, texts)
		}
	}
}

// Another API's client on a Google account is given the call's signature
// in its id, as on chat (#687), and it goes back to Google on the next
// turn. The text's goes to no Messages or Responses client, and to a Chat
// client only as magpie's reference in reasoning_details (textSigDetail),
// never the signature itself.
func TestGeminiCallSignatureRidesInTheID(t *testing.T) {
	fresh(t)
	out := translateWhole(t, provider.CodeAssist, provider.Chat, geminiCallStream...)
	msg := out["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	calls := msg["tool_calls"].([]any)
	id := calls[0].(map[string]any)["id"].(string)
	if _, sig := unsignedID(id); sig != gSigCall {
		t.Fatalf("call id %q carries %q", id, sig)
	}
	next := `{"model":"gemini-3-pro-preview","messages":[{"role":"user","content":"go"},
		{"role":"assistant","content":null,"tool_calls":[{"id":"` + id + `","type":"function","function":{"name":"check_flight","arguments":"{\"flight\":\"AA100\"}"}}]},
		{"role":"tool","tool_call_id":"` + id + `","content":"on time"}]}`
	req, err := parse(provider.Chat, []byte(next))
	if err != nil {
		t.Fatal(err)
	}
	sent := buildCodeAssist(req, "gemini-3-pro-preview", "gemini")
	if !bytes.Contains(sent, []byte(`"thoughtSignature":"`+gSigCall+`"`)) || bytes.Contains(sent, []byte(sigMark)) {
		t.Fatalf("sent %s", sent)
	}
	for _, from := range []provider.Protocol{provider.Anthropic, provider.Responses, provider.Chat} {
		b, _ := json.Marshal(translateWhole(t, provider.CodeAssist, from, geminiTextStream...))
		s, _ := json.Marshal(translateStream(t, provider.CodeAssist, from, geminiTextStream...))
		if bytes.Contains(b, []byte(gSigText)) || bytes.Contains(s, []byte(gSigText)) {
			t.Fatalf("%s client handed Gemini's text signature:\n%s\n%s", from, b, s)
		}
		if !bytes.Contains(b, []byte("AA100 is on time.")) {
			t.Fatalf("%s client lost the text: %s", from, b)
		}
		if carries := bytes.Contains(b, []byte(sigMark)) || bytes.Contains(s, []byte(sigMark)); carries != (from == provider.Chat) {
			t.Fatalf("%s client given a reference to the text's signature: %v\n%s\n%s", from, carries, b, s)
		}
	}
}

// chatSigDetails are the reasoning_details entries a Chat client was
// given, streamed (its chunks) or whole.
func chatSigDetails(t *testing.T, msgs ...map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, m := range msgs {
		choices, _ := m["choices"].([]any)
		for _, c := range choices {
			for _, k := range []string{"delta", "message"} {
				msg, _ := c.(map[string]any)[k].(map[string]any)
				list, _ := msg["reasoning_details"].([]any)
				for _, d := range list {
					out = append(out, d.(map[string]any))
				}
			}
		}
	}
	return out
}

// chatTurnWith is a Chat client's next request after a Gemini reply,
// the assistant turn as pi-ai's openai-completions sends it back: the
// text, and the reasoning_details it kept in place of reasoning_content.
func chatTurnWith(text, details string) string {
	return `{"model":"gemini-3-pro-preview","stream":true,"messages":[
		{"role":"user","content":"Check flight AA100."},
		{"role":"assistant","content":` + strconvQuote(text) + `,"reasoning_details":` + details + `},
		{"role":"user","content":"Thanks!"}]}`
}

// sentTextSig is the thoughtSignature on the model turn's text a Code
// Assist request carries, and whether it had a text part.
func sentTextSig(t *testing.T, req *Request) (string, bool) {
	t.Helper()
	var ca struct {
		Request struct {
			Contents []struct {
				Role  string           `json:"role"`
				Parts []map[string]any `json:"parts"`
			} `json:"contents"`
		} `json:"request"`
	}
	b := buildCodeAssist(req, "gemini-3-pro-preview", "gemini")
	if err := json.Unmarshal(b, &ca); err != nil {
		t.Fatal(err)
	}
	for _, c := range ca.Request.Contents {
		if c.Role != "model" {
			continue
		}
		for _, p := range c.Parts {
			if _, ok := p["text"]; ok {
				sig, _ := p["thoughtSignature"].(string)
				return sig, true
			}
		}
	}
	return "", false
}

// A Chat client on a Google account (pi, mu and stepcode reach Gemini
// over chat completions) is given Gemini's signature on its text in
// reasoning_details, streamed or whole, the entry pi-ai keeps and sends
// back with the turn; it goes back to Gemini on that text (XYenon, #3282).
// Before, the Chat encoder dropped it, and the turn went back unsigned.
func TestGeminiTextSignatureThroughChat(t *testing.T) {
	fresh(t)
	for _, whole := range []bool{false, true} {
		var details []map[string]any
		if whole {
			details = chatSigDetails(t, translateWhole(t, provider.CodeAssist, provider.Chat, geminiTextStream...))
		} else {
			details = chatSigDetails(t, translateStream(t, provider.CodeAssist, provider.Chat, geminiTextStream...)...)
		}
		if len(details) != 1 {
			t.Fatalf("whole=%v: reasoning_details %v", whole, details)
		}
		d := details[0]
		data, _ := d["data"].(string)
		// the shape pi-ai's isOpenAIReasoningDetail keeps, and magpie's
		// reference in place of the signature's own bytes
		if d["type"] != "reasoning.encrypted" || d["format"] != textSigFormat || d["index"] != float64(0) ||
			!strings.HasPrefix(data, sigMark+sigKept) || strings.Contains(data, gSigText) {
			t.Fatalf("whole=%v: entry %v", whole, d)
		}
		if got := carriedSignature(data, new(keptReads)); got != gSigText {
			t.Fatalf("whole=%v: the entry refers to %q", whole, got)
		}
		raw, _ := json.Marshal(details)
		req, err := parse(provider.Chat, []byte(chatTurnWith("AA100 is on time.", string(raw))))
		if err != nil {
			t.Fatal(err)
		}
		if sig, ok := sentTextSig(t, req); !ok || sig != gSigText {
			t.Fatalf("whole=%v: Code Assist was sent the text with %q (%v)", whole, sig, ok)
		}
		gemini, err := build(provider.Gemini, req, "gemini-3-pro-preview", "generativelanguage.googleapis.com", false)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(gemini, []byte(`"text":"AA100 is on time.","thoughtSignature":"`+gSigText+`"`)) {
			t.Fatalf("whole=%v: Gemini API was sent %s", whole, gemini)
		}
		// a client that kept the entry but no text: the signature on a
		// text of its own
		req, err = parse(provider.Chat, []byte(chatTurnWith("", string(raw))))
		if err != nil {
			t.Fatal(err)
		}
		if sig, ok := sentTextSig(t, req); !ok || sig != gSigText {
			t.Fatalf("whole=%v: with no text, Code Assist was sent %q (%v)", whole, sig, ok)
		}
	}
}

// What isn't magpie's own signature for this provider never reaches
// Google from reasoning_details: another provider's (ownSignatures, as on
// calls), OpenRouter's raw entry, a reference magpie no longer has. And a
// request relayed as it is goes to no upstream with magpie's entries,
// Google's OpenAI-compatible API included; another vendor's are kept.
func TestGeminiTextSignatureOnlyItsOwn(t *testing.T) {
	fresh(t)
	entry := textSigDetail(gSigText, 0)
	raw, _ := json.Marshal([]any{entry})
	noteSigner(gSigText, "google-vertex")
	req, err := parse(provider.Chat, []byte(chatTurnWith("AA100 is on time.", string(raw))))
	if err != nil {
		t.Fatal(err)
	}
	if sig, _ := sentTextSig(t, ownSignatures(req, "google-vertex")); sig != gSigText {
		t.Errorf("its own provider was sent %q", sig)
	}
	if sig, _ := sentTextSig(t, ownSignatures(req, "google-aistudio-paid")); sig != "" {
		t.Errorf("another provider was sent Vertex AI's signature %q", sig)
	}
	if r, had := withoutSignatures(req); !had {
		t.Error("asked again without signatures, the text's stayed")
	} else if sig, _ := sentTextSig(t, r); sig != "" {
		t.Errorf("asked again without signatures, sent %q", sig)
	}

	openRouter := `{"type":"reasoning.encrypted","data":"` + gSigText + `","format":"google-gemini-v1","index":0}`
	for name, details := range map[string]string{
		"OpenRouter's": `[` + openRouter + `]`,
		"stale":        `[{"type":"reasoning.encrypted","data":"` + sigMark + sigKept + `16` + sigEnd + `AAAAAAAAAAAAAAAA","format":"google-gemini-v1","index":0}]`,
		"as text":      `[{"type":"reasoning.text","text":"` + sigMark + sigKept + `16` + sigEnd + `x"}]`,
	} {
		req, err := parse(provider.Chat, []byte(chatTurnWith("AA100 is on time.", details)))
		if err != nil {
			t.Fatal(err)
		}
		if sig, _ := sentTextSig(t, req); sig != "" {
			t.Errorf("%s entry went to Google as %q", name, sig)
		}
	}

	both := []byte(chatTurnWith("AA100 is on time.", `[`+openRouter+`,`+string(raw[1:])))
	only := []byte(chatTurnWith("AA100 is on time.", string(raw)))
	for _, gemini := range []bool{true, false} {
		got := chatCallSignatures(both, gemini, "google", true)
		if bytes.Contains(got, []byte(sigMark)) || !bytes.Contains(got, []byte(`"data":"`+gSigText+`"`)) {
			t.Errorf("gemini=%v: relayed as %s", gemini, got)
		}
		got = chatCallSignatures(only, gemini, "google", true)
		if bytes.Contains(got, []byte(sigMark)) || bytes.Contains(got, []byte("reasoning_details")) {
			t.Errorf("gemini=%v: relayed as %s", gemini, got)
		}
	}
	// a body with none of magpie's comes back byte for byte
	plain := []byte(chatTurnWith("AA100 is on time.", `[`+openRouter+`]`))
	if got := chatCallSignatures(plain, false, "openrouter", true); !bytes.Equal(got, plain) {
		t.Errorf("another vendor's reasoning_details changed: %s", got)
	}
}
