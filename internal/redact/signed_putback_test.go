package redact

import (
	"encoding/json"
	"maps"
	"regexp"
	"strings"
	"testing"
)

// _iryssss on X (v0.1.6896), through a bridge that serves Gemini through
// Anthropic's API and signs each model turn whole. Turn 1's user message
// has postgres://demo:pass@localhost:5432/app, so a rule masks "pass" as
// its placeholder; the vendor answers with signed thinking and a tool
// call that name it. Turn 2's signed text is the vendor's own "share the
// root *pass* (from Latin *passus*)". Turn 3 sent that text with
// *{{PASSWORD_…}}* in it, which the bridge turns away: 500 "Signed GenAI
// history contains content outside its Part layout", on every later turn
// too. So was a signed turn from before the password was ever in the
// conversation. Each signed text goes back as the vendor wrote it: the
// placeholder where the vendor wrote it and magpie put the value back,
// the vendor's own words as they are. After a restart too.
const (
	iryssssURL  = "postgres://demo:pass@localhost:5432/app"
	iryssssText = "Two tables, users and orders. On the name: share the root *pass* (from Latin *passus*), a step."
	iryssssOld  = "Nothing to connect to yet. I will pass on guessing a database."
)

var passwordPlaceholder = regexp.MustCompile(`\{\{PASSWORD_[a-z2-7]{8}\}\}`)

// sse is one event of a stream.
func sse(name string, data any) string {
	b, _ := json.Marshal(data)
	return "event: " + name + "\ndata: " + string(b) + "\n\n"
}

// pieces3 is s in three pieces, cut at a and b.
func pieces3(s string, a, b int) []string { return []string{s[:a], s[a:b], s[b:]} }

// anthropicTurn is a vendor's streamed turn: signed thinking, then a text
// or a tool call (input as JSON text), each streamed in pieces; and the
// turn as the agent puts it together and sends it back.
func anthropicTurn(t *testing.T, thinking, sig string, text []string, input []string) map[string]any {
	t.Helper()
	ev := []string{sse("message_start", map[string]any{"type": "message_start", "message": map[string]any{"id": "msg_1", "role": "assistant", "content": []any{}}}),
		sse("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "thinking", "thinking": ""}})}
	cut := len(thinking) / 3
	if i := strings.Index(thinking, "{{"); i >= 0 {
		cut = i + 5 // a placeholder in two events
	}
	for _, p := range pieces3(thinking, cut/2, cut) {
		ev = append(ev, sse("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "thinking_delta", "thinking": p}}))
	}
	ev = append(ev, sse("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "signature_delta", "signature": sig}}),
		sse("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0}))
	if text != nil {
		ev = append(ev, sse("content_block_start", map[string]any{"type": "content_block_start", "index": 1, "content_block": map[string]any{"type": "text", "text": ""}}))
		for _, p := range text {
			ev = append(ev, sse("content_block_delta", map[string]any{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "text_delta", "text": p}}))
		}
	} else {
		ev = append(ev, sse("content_block_start", map[string]any{"type": "content_block_start", "index": 1, "content_block": map[string]any{"type": "tool_use", "id": "toolu_1", "name": "Bash", "input": map[string]any{}}}))
		for _, p := range input {
			ev = append(ev, sse("content_block_delta", map[string]any{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "input_json_delta", "partial_json": p}}))
		}
	}
	ev = append(ev, sse("content_block_stop", map[string]any{"type": "content_block_stop", "index": 1}),
		sse("message_stop", map[string]any{"type": "message_stop"}))
	// a chunk of the wire is not an event: cut each in two
	var wire []string
	for _, e := range ev {
		wire = append(wire, e[:len(e)/2], e[len(e)/2:])
	}
	got := throughWriter(wire...)
	var think, signature, txt, js string
	for line := range strings.SplitSeq(got, "\n") {
		d, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var e struct {
			Type  string `json:"type"`
			Delta struct {
				Type, Thinking, Signature, Text string
				PartialJSON                     string `json:"partial_json"`
			} `json:"delta"`
		}
		if err := json.Unmarshal([]byte(d), &e); err != nil {
			t.Fatalf("the agent read %q: %v", d, err)
		}
		think += e.Delta.Thinking
		signature += e.Delta.Signature
		txt += e.Delta.Text
		js += e.Delta.PartialJSON
	}
	content := []any{map[string]any{"type": "thinking", "thinking": think, "signature": signature}}
	if text != nil {
		content = append(content, map[string]any{"type": "text", "text": txt})
	} else {
		var in map[string]any
		if err := json.Unmarshal([]byte(js), &in); err != nil {
			t.Fatalf("tool input %q: %v", js, err)
		}
		content = append(content, map[string]any{"type": "tool_use", "id": "toolu_1", "name": "Bash", "input": in})
	}
	return map[string]any{"role": "assistant", "content": content}
}

func signedBody(t *testing.T, msgs ...any) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"model": "gemini-3-pro", "max_tokens": 100, "thinking": map[string]any{"type": "enabled", "budget_tokens": 64}, "messages": msgs})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// jsonText is s as it stands in a JSON body.
func jsonText(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

func TestSignedTurnKeepsTheVendorsOwnWord(t *testing.T) {
	for _, restart := range []bool{false, true} {
		name := "in memory"
		if restart {
			name = "after a restart"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			mu.Lock()
			oldKey, oldPath := keyOf, keyPath
			mu.Unlock()
			t.Cleanup(func() {
				FlushSent()
				SetSentPath("")
				Forget()
				mu.Lock()
				keyOf, keyPath = oldKey, oldPath
				mu.Unlock()
			})
			restartRedact(t, dir)
			o := Options{Secrets: true, Personal: true, Route: "bridge"}

			// a turn from before the password was in the conversation
			old := map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "thinking", "thinking": iryssssOld, "signature": "Eq0sig"},
				map[string]any{"type": "text", "text": "Hi. Which database?"}}}
			hi := map[string]any{"role": "user", "content": "hi"}
			user := map[string]any{"role": "user", "content": "connect to " + iryssssURL + " and list the tables"}

			// turn 1: the password goes as its placeholder
			out1, _ := MaskJSON(signedBody(t, hi, old, user), o)
			p := passwordPlaceholder.FindString(string(out1))
			if p == "" || strings.Contains(string(out1), "demo:pass@") {
				t.Fatalf("turn 1 should mask the password: %s", out1)
			}
			vendorURL := strings.Replace(iryssssURL, "pass", p, 1)
			thinking1 := "The user wants the tables of " + vendorURL + ". I will run psql."
			input1 := `{"command":"psql ` + vendorURL + ` -c \"\\dt\"","description":"List the tables"}`
			cut := strings.Index(input1, p) + 7
			asst1 := anthropicTurn(t, thinking1, "Eq1sig", nil, pieces3(input1, cut-12, cut))
			if got := asst1["content"].([]any)[0].(map[string]any)["thinking"]; got != strings.ReplaceAll(thinking1, p, "pass") {
				t.Fatalf("the agent read the thinking as %q", got)
			}
			result := map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "toolu_1", "content": " users\n orders"}}}

			// turn 2: the signed turn goes as the vendor wrote it
			out2, _ := MaskJSON(signedBody(t, hi, old, user, asst1, result), o)
			for _, want := range []string{jsonText(thinking1), jsonText(vendorURL) + ` -c`, iryssssOld} {
				if !strings.Contains(string(out2), want) {
					t.Errorf("turn 2 should have %s: %s", want, out2)
				}
			}
			text := strings.SplitAfter(iryssssText, " ")
			asst2 := anthropicTurn(t, "Explain the name, then answer.", "Eq2sig", []string{strings.Join(text[:5], ""), strings.Join(text[5:9], ""), strings.Join(text[9:], "")}, nil)

			if restart {
				restartRedact(t, dir)
			}
			// turn 3: the vendor's own word goes as it wrote it
			req3 := signedBody(t, hi, old, user, asst1, result, asst2, map[string]any{"role": "user", "content": "thanks, go on"})
			out3, _ := MaskJSON(req3, o)
			got := string(out3)
			for _, want := range []string{iryssssText, "share the root *pass* (from Latin *passus*)", iryssssOld, jsonText(thinking1), jsonText(vendorURL) + ` -c`} {
				if !strings.Contains(got, want) {
					t.Errorf("turn 3 should have %s: %s", want, got)
				}
			}
			if strings.Contains(got, "demo:pass@") || strings.Count(got, p) != 3 {
				t.Errorf("the password should go as its placeholder in the user's message and where the vendor wrote it (3): %s", got)
			}
			if restored := RestoreJSON(out3); string(restored) != string(req3) {
				t.Errorf("restored:\n%s\nwant:\n%s", restored, req3)
			}
		})
	}
}

// The same through Gemini's own API: a model turn's parts are signed by
// a thoughtSignature, a functionCall's args by the part's own, and the
// value put back in a streamed thought, in the args, or in a text the
// agent keeps chunk by chunk, goes back as its placeholder there only.
func TestSignedGeminiPartsKeepTheVendorsOwnWord(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	o := Options{Secrets: true, Personal: true, Route: "gemini"}
	user := map[string]any{"role": "user", "parts": []any{map[string]any{"text": "connect to " + iryssssURL}}}
	req := func(contents ...any) []byte {
		b, _ := json.Marshal(map[string]any{"contents": contents})
		return b
	}
	out1, _ := MaskJSON(req(user), o)
	p := passwordPlaceholder.FindString(string(out1))
	if p == "" {
		t.Fatalf("turn 1 should mask the password: %s", out1)
	}
	vendorURL := strings.Replace(iryssssURL, "pass", p, 1)
	chunk := func(parts ...any) string {
		b, _ := json.Marshal(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"role": "model", "parts": parts}, "index": 0}}})
		return "data: " + string(b) + "\n\n"
	}
	thought := "Connect to " + vendorURL + " first."
	at := strings.Index(thought, p) + 4
	got := throughWriter(
		chunk(map[string]any{"text": thought[:at], "thought": true}),
		chunk(map[string]any{"text": thought[at:], "thought": true}),
		chunk(map[string]any{"text": "Running psql on " + p}),
		chunk(map[string]any{"text": " now; I pass the rest on."}),
		chunk(map[string]any{"functionCall": map[string]any{"name": "run", "args": map[string]any{"command": "psql " + vendorURL}}, "thoughtSignature": "Cs4Bsig"}))
	var chunks []map[string]any
	for line := range strings.SplitSeq(got, "\n") {
		d, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var c struct {
			Candidates []struct {
				Content struct {
					Parts []map[string]any `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal([]byte(d), &c); err != nil {
			t.Fatalf("the agent read %q: %v", d, err)
		}
		chunks = append(chunks, c.Candidates[0].Content.Parts...)
	}
	// what the vendor wrote, each text of it whole
	wrote := []string{thought, "Running psql on " + p + " now; I pass the rest on."}
	for _, join := range []bool{false, true} {
		// the agent keeps each chunk a part of its own, or joins a
		// text's chunks into one part
		var parts []any
		for _, c := range chunks {
			c = maps.Clone(c)
			if last := len(parts) - 1; join && last >= 0 && c["text"] != nil {
				if l := parts[last].(map[string]any); l["text"] != nil && l["thought"] == c["thought"] {
					l["text"] = l["text"].(string) + c["text"].(string)
					continue
				}
			}
			parts = append(parts, c)
		}
		parts[0].(map[string]any)["thoughtSignature"] = "Cs4Athought"
		model := map[string]any{"role": "model", "parts": parts}
		own := map[string]any{"role": "model", "parts": []any{map[string]any{"text": iryssssText, "thoughtSignature": "Cs4Ctext"}}}
		back := req(user, model, map[string]any{"role": "user", "parts": []any{map[string]any{"functionResponse": map[string]any{"name": "run", "response": map[string]any{"output": "users orders"}}}}}, own,
			map[string]any{"role": "user", "parts": []any{map[string]any{"text": "go on"}}})
		out, _ := MaskJSON(back, o)
		var sent struct {
			Contents []struct {
				Parts []struct {
					Text         string
					Thought      bool
					FunctionCall *struct{ Args map[string]string }
				}
			}
		}
		if err := json.Unmarshal(out, &sent); err != nil {
			t.Fatal(err)
		}
		texts := map[bool]string{}
		var args string
		for _, part := range sent.Contents[1].Parts {
			texts[part.Thought] += part.Text
			if part.FunctionCall != nil {
				args = part.FunctionCall.Args["command"]
			}
		}
		if texts[true] != wrote[0] || texts[false] != wrote[1] || args != "psql "+vendorURL || sent.Contents[3].Parts[0].Text != iryssssText {
			t.Errorf("join %v: the model's turns not as the vendor wrote them: %s", join, out)
		}
		if strings.Contains(string(out), "demo:pass@") {
			t.Errorf("join %v: the password went as written: %s", join, out)
		}
		if restored := RestoreJSON(out); string(restored) != string(back) {
			t.Errorf("join %v: restored:\n%s\nwant:\n%s", join, restored, back)
		}
	}
}

// vendorWrote is text as the agent has it after the vendor wrote it,
// placeholders and all, and magpie put the values back on the way: in a
// whole answer's thinking.
func vendorWrote(text string) string {
	b, _ := json.Marshal(map[string]any{"content": []any{map[string]any{"type": "thinking", "thinking": text}}})
	var got struct {
		Content []struct{ Thinking string } `json:"content"`
	}
	json.Unmarshal(RestoreJSON(b), &got)
	return got.Content[0].Thinking
}

// A conversation going on across the update: an earlier magpie kept no
// record of what it put back, and sent each signed text with every value
// masked elsewhere swapped in where it stood alone. Such a text goes as it
// went then, or its signature, made over the placeholder, would no longer
// match. A text it never sent is judged the new way.
func TestSignedTurnSentBeforeTheUpdateGoesAsItWent(t *testing.T) {
	dir := t.TempDir()
	mu.Lock()
	oldKey, oldPath := keyOf, keyPath
	mu.Unlock()
	t.Cleanup(func() {
		FlushSent()
		SetSentPath("")
		Forget()
		mu.Lock()
		keyOf, keyPath = oldKey, oldPath
		mu.Unlock()
	})
	restartRedact(t, dir)
	o := Options{Secrets: true, Personal: true, Route: "bridge"}
	user := map[string]any{"role": "user", "content": "connect to " + iryssssURL + " and list the tables"}
	out1, _ := MaskJSON(signedBody(t, user), o)
	p := passwordPlaceholder.FindString(string(out1))
	if p == "" {
		t.Fatalf("turn 1 should mask the password: %s", out1)
	}
	asAgent := "I will sign in as demo with pass and list the tables."
	vendor := strings.Replace(asAgent, "pass", p, 1)
	// what the earlier magpie kept of it when it sent it
	ko := Options{Secrets: o.Secrets, Route: o.Route}
	sentSpans(sentKnown, vendor, ko, func() []span { return knownSpans(vendor, ko) })
	restartRedact(t, dir)

	turn := func(thinking string) map[string]any {
		return map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "thinking", "thinking": thinking, "signature": "Eq1sig"},
			map[string]any{"type": "text", "text": "Listing them."}}}
	}
	next := map[string]any{"role": "user", "content": "go on"}
	for range 2 { // and again, once it is known
		out, _ := MaskJSON(signedBody(t, user, turn(asAgent), next), o)
		if !strings.Contains(string(out), jsonText(vendor)) {
			t.Errorf("a signed text sent before the update should go as it went (%s): %s", vendor, out)
		}
	}
	// one it never sent: the vendor's own word
	other := "Or I could pass on it and ask first."
	out, _ := MaskJSON(signedBody(t, user, turn(other), next), o)
	if !strings.Contains(string(out), other) {
		t.Errorf("a signed text new to magpie should go as the vendor wrote it: %s", out)
	}
}
