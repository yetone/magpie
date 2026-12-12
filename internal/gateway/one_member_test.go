package gateway

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// longConversation is a Messages body of more than validMemoMin, its
// members in the agent's order and its text with escapes a decoder would
// write again another way.
func longConversation(thinking, tools string) []byte {
	var msgs []string
	for i := 0; len(strings.Join(msgs, ",")) < 3*validMemoMin; i++ {
		msgs = append(msgs, `{"role":"user","content":"look at <file> \"a.go\" é line `+strings.Repeat("x", 200)+`"}`)
	}
	return []byte(`{"model":"glm-5","messages":[` + strings.Join(msgs, ",") + `],"thinking":` + thinking + `,"tools":` + tools + `,"stream":true}`)
}

func sameDecoded(t *testing.T, a, b []byte) {
	t.Helper()
	var x, y any
	if err := json.Unmarshal(a, &x); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &y); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(x, y) {
		t.Fatalf("not the same JSON:\n%.300s\n%.300s", a, b)
	}
}

// Leaving out a Claude-only thinking.display for another vendor's model
// rewrites the thinking member only: the conversation's bytes go as the
// agent wrote them, in its order, and the request reads as it did when
// the whole body was decoded and written again.
func TestDisplayRewritesThinkingOnly(t *testing.T) {
	body := longConversation(`{"type":"adaptive","display":"omitted","budget_tokens":12345678901234567}`, `[]`)
	got := withoutForeignDisplay(body)
	want := bytes.Replace(body, []byte(`{"type":"adaptive","display":"omitted","budget_tokens":12345678901234567}`), []byte(`{"budget_tokens":12345678901234567,"type":"adaptive"}`), 1)
	if !bytes.Equal(got, want) {
		t.Fatalf("got\n%.400s\nwant\n%.400s", got[len(got)-200:], want[len(want)-200:])
	}
	sameDecoded(t, got, withFields(body, map[string]any{"thinking": map[string]any{"type": "adaptive", "budget_tokens": json.Number("12345678901234567")}}))

	// highlights is asked as summarized; a known display stays as it is
	if got := withDisplay(longConversation(`{"type":"adaptive","display":"highlights"}`, `[]`), false); !bytes.Contains(got, []byte(`"thinking":{"display":"summarized","type":"adaptive"}`)) || !bytes.Contains(got, []byte(`<file>`)) {
		t.Fatalf("highlights: %.200s", got[len(got)-200:])
	}
	known := longConversation(`{"type":"adaptive","display":"omitted"}`, `[]`)
	if got := withDisplay(known, false); &got[0] != &known[0] {
		t.Fatal("a known display was written again")
	}
	// a body that names thinking twice has both rewritten, from the last
	twice := []byte(`{"thinking":{"display":"x"},"model":"glm-5","thinking":{"type":"adaptive","display":"omitted"}}`)
	if got := string(withDisplay(twice, true)); got != `{"thinking":{"type":"adaptive"},"model":"glm-5","thinking":{"type":"adaptive"}}` {
		t.Fatalf("twice: %s", got)
	}
	// a body that can't be read goes as it came
	bad := []byte(`{"thinking":{"display":"omitted"},"model":"glm-5",`)
	if got := withDisplay(bad, true); !bytes.Equal(got, bad) {
		t.Fatalf("bad: %s", got)
	}
}

// Folding a tool's union root to an object rewrites the tools only, and a
// body whose only "anyOf" is in its conversation isn't rewritten at all.
func TestObjectRootsRewriteToolsOnly(t *testing.T) {
	tools := `[{"name":"pick","input_schema":{"anyOf":[{"type":"object","properties":{"a":{"type":"string"}}},{"type":"object","properties":{"b":{"type":"number"}}}]}}]`
	body := longConversation(`{"type":"adaptive"}`, tools)
	got, changed := objectRootsBody(provider.Anthropic, body)
	if !changed {
		t.Fatal("not folded")
	}
	at := bytes.Index(body, []byte(`,"tools":`))
	if !bytes.Equal(got[:at], body[:at]) || !bytes.HasSuffix(got, []byte(`],"stream":true}`)) {
		t.Fatalf("more than the tools rewritten: %.300s", got)
	}
	// what the whole body decoded, folded and written again gave
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		t.Fatal(err)
	}
	ts, _ := m["tools"].([]any)
	if !foldTools(provider.Anthropic, ts) {
		t.Fatal("the old way folds nothing")
	}
	old, _ := marshalPlain(m)
	sameDecoded(t, got, old)

	plain := longConversation(`{"type":"adaptive"}`, `[{"name":"read","input_schema":{"type":"object"}}]`)
	plain = bytes.Replace(plain, []byte(`{"role":"user",`), []byte(`{"role":"user","kind":"anyOf",`), 1)
	if got, changed := objectRootsBody(provider.Anthropic, plain); changed || &got[0] != &plain[0] {
		t.Fatal("a body with nothing to fold was written again")
	}
}
