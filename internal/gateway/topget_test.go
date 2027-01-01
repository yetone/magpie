package gateway

import (
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// TestTopGetIsGjson holds topGet to gjson.GetBytes for every top-level key
// of long bodies and short ones: the first member of a name a body has
// twice, a key written with escapes, a missing key, values of each kind,
// where the value starts (Index, which rewriteModel splices at), a body
// with leading spaces, and bodies that aren't an object or aren't valid.
func TestTopGetIsGjson(t *testing.T) {
	pad := strings.Repeat("x", validMemoMin)
	bodies := []string{
		`{"model":"a","messages":[{"role":"user","content":"` + pad + `"}],"thinking":{"type":"enabled","budget_tokens":8},"temperature":0.5,"stream":true,"store":false,"thread":null}`,
		"  \n{\"messages\":\"" + pad + "\",\"model\":\"first\",\"model\":\"second\",\"top_p\":1}",
		`{"model":"escaped","tools":[1,2],"pad":"` + pad + `"}`,
		`{"model":"short","temperature":0}`,
		`[{"model":"in an array"},"` + pad + `"]`,
		`{"model":"cut short","pad":"` + pad,
		`{"model":"bad","pad":"` + pad + `",}`,
	}
	keys := []string{"model", "messages", "thinking", "temperature", "top_p", "stream", "store", "thread", "tools", "pad", "missing"}
	for i, b := range bodies {
		for _, k := range keys {
			want := gjson.GetBytes([]byte(b), k)
			got := topGet([]byte(b), k)
			if got.Type != want.Type || got.Raw != want.Raw || got.Str != want.Str || got.Num != want.Num || got.Index != want.Index {
				t.Errorf("body %d, %s: topGet = %+v, gjson = %+v", i, k, short(got), short(want))
			}
			if want.Type == gjson.JSON {
				if g, w := got.Get("type").String(), want.Get("type").String(); g != w {
					t.Errorf("body %d, %s.type: %q, gjson %q", i, k, g, w)
				}
			}
		}
	}
}

func short(r gjson.Result) gjson.Result {
	if len(r.Raw) > 40 {
		r.Raw = r.Raw[:40] + "…"
	}
	if len(r.Str) > 40 {
		r.Str = r.Str[:40] + "…"
	}
	return r
}

// TestBlockIDsReadOnlyIDs holds blockIDs to the members it reads: a
// result's output, escapes and all, isn't read out of them.
func TestBlockIDsReadOnlyIDs(t *testing.T) {
	b := []byte(`{"type":"tool_result","tool_use_id":"t1","content":"line\none\ttab \"q\" ` + strings.Repeat(`\n`, 1000) + `","id":7}`)
	typ, id, use := blockIDs(b)
	if typ != "tool_result" || id != "" || use != "t1" {
		t.Fatalf("blockIDs = %q %q %q", typ, id, use)
	}
	if n := testenv.AllocsPerRun(20, func() { blockIDs(b) }); n > 2 {
		t.Fatalf("blockIDs allocated %v times; the content was read out of its escapes", n)
	}
}

// TestNamesReasoningLongBody holds namesReasoning to each word a Chat
// client may name its reasoning in, extra_body's nested one included, on a
// body long enough to be read through topGet, and to none on a body that
// names none.
func TestNamesReasoningLongBody(t *testing.T) {
	pad := `"messages":[{"role":"user","content":"` + strings.Repeat("x", validMemoMin) + `"}]`
	for _, named := range []string{`"reasoning_effort":"low"`, `"thinking":{"type":"enabled"}`, `"enable_thinking":false`, `"chat_template_kwargs":{}`, `"reasoning":{}`, `"thinking_config":{}`, `"extra_body":{"google":{"thinking_config":{"thinking_budget":0}}}`} {
		if !namesReasoning(provider.Chat, []byte(`{`+pad+`,`+named+`}`)) {
			t.Errorf("%s: not seen", named)
		}
	}
	for _, none := range []string{`"extra_body":{"google":{}}`, `"extra_body":{"thinking_config":{}}`, `"model":"m"`} {
		if namesReasoning(provider.Chat, []byte(`{`+pad+`,`+none+`}`)) {
			t.Errorf("%s: seen as reasoning", none)
		}
	}
}

// BenchmarkNamesReasoningLong is namesReasoning on a long Chat body that
// names no reasoning: every word asked is missing, the case where gjson
// read the whole conversation through for each.
func BenchmarkNamesReasoningLong(b *testing.B) {
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"` + strings.Repeat("hello world ", 200_000) + `"}],"max_tokens":1000}`)
	for b.Loop() {
		namesReasoning(provider.Chat, body)
	}
}
