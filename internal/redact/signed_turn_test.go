package redact

import (
	"strings"
	"testing"
)

// A bridge that serves Gemini through Anthropic's API signs a model turn
// whole, its text parts' boundaries with it, and turns the history away
// when a masked value changed a text's length: 500 "Signed GenAI history
// no longer matches its text Part boundaries" (#9566, xiaoqun666), or
// "contains content outside its Part layout" (_iryssss on X). These tests
// come from Dopetaiga's fork (fix/9566-preserve-text-in-signed-assistant-
// turns, 0319cc6cd), with the redacted_thinking turn and tool input added.

// The text and thinking beside a signed block of an assistant (or model)
// turn go as the vendor wrote them; a turn that isn't signed, a user's, a
// tool's and the same shapes deeper in the request are masked.
func TestSignedTurnTextStaysAsWritten(t *testing.T) {
	const email = "rina.k@acme-labs.io"
	const text = `{"type":"text","text":"write to ` + email + `"}`
	const seal = `{"type":"thinking","thinking":"reply","signature":"Eqk1"}`
	const part = `{"text":"write to ` + email + `"}`
	const call = `{"functionCall":{"name":"send","args":{"to":"` + email + `"}},"thoughtSignature":"Cs4B"}`
	o := Options{Personal: true, Model: func(texts []string) [][]Found {
		for _, value := range texts {
			if strings.Contains(value, email) {
				t.Errorf("sent signed text to masking model: %s", value)
			}
		}
		return make([][]Found, len(texts))
	}}
	for _, body := range []string{
		`{"messages":[{"role":"assistant","content":[` + seal + `,` + text + `]}]}`,
		`{"messages":[{"content":[` + text + `,{"type":"thinking","thinking":"` + email + `"},` + seal + `],"role":"assistant"}]}`,
		`{"contents":[{"role":"model","parts":[` + part + `,` + call + `]}]}`,
		`{"contents":[{"parts":[{"thought_signature":"Cs4B","text":"reply"},` + part + `],"role":"model"}]}`,
		`{"messages":[{"role":"assistant","content":[{"type":"redacted_thinking","data":"EmwKAhgB"},` + text + `]}]}`,
	} {
		if out, n := MaskJSON([]byte(body), o); n != 0 || string(out) != body {
			t.Errorf("rewrote signed history: %s", out)
		}
	}
	for _, body := range []string{
		`{"messages":[{"role":"assistant","content":[` + text + `]}]}`,
		`{"messages":[{"role":"assistant","content":[` + text + `,{"type":"thinking","signature":""}]}]}`,
		`{"messages":[{"role":"user","content":[` + seal + `,` + text + `]}]}`,
		`{"messages":[{"role":"assistant","content":[` + text + `,{"thoughtSignature":"Cs4B"}]}]}`,
		`{"messages":[{"role":"assistant","content":[` + text + `,{"nested":` + seal + `}]}]}`,
		`{"extra":{"messages":[{"role":"assistant","content":[` + seal + `,` + text + `]}]}}`,
		`{"contents":[{"role":"user","parts":[` + part + `,{"thoughtSignature":"Cs4B"}]}]}`,
		`{"contents":[{"role":"model","parts":[` + part + `,` + seal + `]}]}`,
		`{"contents":[{"role":"model","parts":[` + part + `,{"thoughtSignature":""}]}]}`,
		`{"contents":[{"role":"model","parts":[{"thoughtSignature":"Cs4B"},{"functionCall":{},"text":"` + email + `"}]}]}`,
		`{"messages":[{"role":"assistant","content":[` + seal + `,{"type":"text","text":{"nested":"` + email + `"}}]}]}`,
		`{"messages":[{"role":"assistant","content":[` + seal + `]},{"role":"assistant","content":[` + text + `]}]}`,
		`{"messages":[{"role":"assistant","content":[` + seal + `,{"type":"tool_result","content":"` + email + `"}]}]}`,
		`{"messages":[{"role":"assistant","content":[{"type":"redacted_thinking","data":""},` + text + `]}]}`,
		// a tool call's input is written for the agent, sealed turn or not
		`{"messages":[{"role":"assistant","content":[` + seal + `,{"type":"tool_use","id":"t1","name":"send","input":{"to":"` + email + `"}}]}]}`,
		`{"messages":[{"role":"assistant","content":[` + seal + `,{"type":"tool_use","id":"t1","name":"send","input":{"signature":"Eqk1","text":"` + email + `"}}]}]}`,
		`{"messages":[{"role":"assistant","content":[` + seal + `,{"type":"tool_use","id":"t1","name":"send","input":{"type":"text","text":"` + email + `"}}]}]}`,
		`{"messages":[{"role":"assistant","content":[` + seal + `,{"type":"tool_use","id":"t1","name":"send","input":{"content":[{"type":"thinking","thinking":"r","signature":"Eqk1"},` + text + `]}}]}]}`,
		// a new message from the user, after a signed turn
		`{"messages":[{"role":"assistant","content":[` + seal + `,{"type":"text","text":"ok"}]},{"role":"user","content":[` + text + `]}]}`,
	} {
		if out, n := MaskJSON([]byte(body), Options{Personal: true}); n != 1 || strings.Contains(string(out), email) {
			t.Errorf("kept unsigned text: %s", out)
		}
	}
}

func TestSignedTurnMasksOnlyKnownValuesInText(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	o := Options{Secrets: true, Personal: true}
	const prior = "Wv7otterPass9566"
	Mask("DB_PASSWORD="+prior, o)
	const current = "Kp3heronPass9566"
	body := `{"messages":[{"role":"assistant","content":[
 {"type":"text","text":"order 13800138000, shared@acme-labs.io, ` + prior + ` and ` + current + `","extra":"extra@acme-labs.io"},
 {"type":"thinking","thinking":"reply","signature":"Eqk1"},
 {"type":"tool_use","name":"login","input":{"password":"` + current + `"}},
 {"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + pngHead + `"}}
 ]},{"role":"user","content":[{"type":"tool_result","content":"shared@acme-labs.io"}]}],
 "contents":[{"role":"model","parts":[{"thoughtSignature":"Cs4B","text":"reply"},
 {"functionCall":{"name":"send","args":{"to":"call@acme-labs.io"}}},
 {"functionResponse":{"name":"send","response":{"text":"response@acme-labs.io"}}}]}]}`
	out, _ := MaskJSON([]byte(body), o)
	got := string(out)
	if strings.Contains(got, prior) || strings.Contains(got, current) || strings.Contains(got, "@acme-labs.io") || !strings.Contains(got, "order 13800138000") || strings.Count(got, "{{SECRET_") != 3 {
		t.Fatalf("masked history: %s", got)
	}
	if restored := RestoreJSON(out); string(restored) != body {
		t.Fatalf("restored: %s", restored)
	}
	if images := Images(out); len(images) != 1 || images[0].Data != pngHead {
		t.Fatalf("images: %v", images)
	}
}

// A literal extension key can spell the path of a signed sibling. Only
// the sibling keeps the model's address, wherever the extension appears.
func TestSignedTurnDottedKeysStayMasked(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	o := Options{Secrets: true, Personal: true}
	const prior = "Wt9finchPass9566"
	Mask("DB_PASSWORD="+prior, o)
	const value = "write to rina.k@acme-labs.io about shared@acme-labs.io and " + prior
	for _, tc := range []struct{ path, history string }{
		{"messages.0.content.0.text", `"messages":[{"role":"assistant","content":[{"type":"text","text":"` + value + `"},{"type":"thinking","thinking":"reply","signature":"Eqk1"}]}]`},
		{"messages.0.content.1.thinking", `"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"reply","signature":"Eqk1"},{"type":"thinking","thinking":"` + value + `"}]}]`},
		{"contents.0.parts.0.text", `"contents":[{"role":"model","parts":[{"text":"` + value + `"},{"thoughtSignature":"Cs4B","text":"reply"}]}]`},
	} {
		extension := `"` + tc.path + `":"write to private@acme-labs.io about shared@acme-labs.io"`
		for _, body := range []string{"{" + extension + "," + tc.history + "}", "{" + tc.history + "," + extension + "}"} {
			out, _ := MaskJSON([]byte(body), o)
			got := string(out)
			if !strings.Contains(got, "rina.k@acme-labs.io") || strings.Contains(got, "private@") || strings.Contains(got, "shared@") || strings.Contains(got, prior) || strings.Count(got, "{{EMAIL_") != 3 || strings.Count(got, "{{SECRET_") != 1 {
				t.Errorf("%s: %s", tc.path, got)
			}
			if restored := RestoreJSON(out); string(restored) != body {
				t.Errorf("%s restored: %s", tc.path, restored)
			}
		}
	}
}
