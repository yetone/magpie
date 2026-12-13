package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// TestUnquotedLenAsUnquoted: unquotedLen is len of what unquoteJSON gives,
// and refuses what it refuses.
func TestUnquotedLenAsUnquoted(t *testing.T) {
	for _, q := range []string{
		`""`, `"a"`, `"exactly8"`, `"sixteen byte str"`, `"line\nnext \"q\" \\ \/ \b\f\r\t"`, `"\'"`,
		`"\u00e9\u4e2d"`, `"\ud83d\ude00"`, `"\ud83d"`, `"\ud83dx"`, `"\ude00"`, `"\ud83d\u0041"`,
		`"\u12"`, `"\x"`, `"\"`, `"é中😀"`, "\"bad \xff\xfe\"", "\"cut \xe4\xb8\"", "\"\xed\xa0\x80\"",
		"\"raw\ttab\"", `"a"b"`, `"`, `x`, `"` + strings.Repeat(`ab\n`, 300) + `"`,
	} {
		s, ok := unquoteJSON([]byte(q))
		n, nok := unquotedLen([]byte(q))
		if ok != nok || ok && n != len(s) {
			t.Errorf("unquotedLen(%q) = %d %v, unquoteJSON %d %v", q, n, nok, len(s), ok)
		}
	}
}

// TestLiveAnthropicInPlaceAsUnmarshalled: an Anthropic event read in place
// counts what json.Unmarshal into the struct counted, over keys in any
// case or folded from other runes (a Kelvin sign, a long s, a dotless ı,
// an İ), escaped keys, members given twice, nulls, values of each wrong
// kind, and escaped, invalid or lone-surrogate text.
func TestLiveAnthropicInPlaceAsUnmarshalled(t *testing.T) {
	texts := []string{`"word "`, `"a\nb \"q\" é 🙂"`, "\"bad \xff\"", `"\ud800 x"`, `""`, `null`, `1`, `true`, `{}`, `["x"]`}
	keys := map[string][]string{
		"type":          {`"type"`, `"TYPE"`, `"Type"`, `"typ\u0065"`, `"tYpe "`},
		"delta":         {`"delta"`, `"DeLtA"`, `"d\u0065lta"`},
		"text":          {`"text"`, `"TEXT"`, `"tex"`},
		"thinking":      {`"thinking"`, `"thin\u212aing"`, `"th\u0131nking"`, `"th\u0130nking"`, `"thınking"`, `"thinkinG"`},
		"partial_json":  {`"partial_json"`, `"partial_\u017fon"`, `"partial_ſon"`, `"Partial_Json"`, `"partialjson"`},
		"content_block": {`"content_block"`, `"CONTENT_BLOC\u212a"`, `"CONTENT_BLOCK"`, `"content-block"`},
		"name":          {`"name"`, `"NAME"`, `"nam\u0065"`},
	}
	var evs []string
	for _, x := range texts {
		for _, tk := range keys["type"] {
			for _, dk := range keys["delta"] {
				for _, xk := range keys["text"] {
					evs = append(evs, `{`+tk+`:"content_block_delta","index":0,`+dk+`:{"type":"text_delta",`+xk+`:`+x+`}}`)
				}
				for _, hk := range keys["thinking"] {
					evs = append(evs, `{`+tk+`:"content_block_delta",`+dk+`:{`+hk+`:`+x+`,"text":"ab"}}`)
				}
				for _, pk := range keys["partial_json"] {
					evs = append(evs, `{"type":"x",`+dk+`:{`+pk+`:`+x+`}}`)
				}
			}
			evs = append(evs, `{`+tk+`:`+x+`,"delta":{"text":"abc"}}`)
		}
		for _, ck := range keys["content_block"] {
			for _, nk := range keys["name"] {
				for _, ty := range []string{`"tool_use"`, `"tool_us\u0065"`, `"TOOL_USE"`, `"text"`, `null`, `1`} {
					evs = append(evs, `{"type":"content_block_start","index":1,`+ck+`:{"type":`+ty+`,`+nk+`:`+x+`,"input":{}}}`)
				}
			}
		}
		evs = append(evs,
			`{"delta":{"text":"aa"},"delta":{"thinking":`+x+`}}`,
			`{"delta":{"text":"aa"},"delta":null,"delta":{"text":`+x+`}}`,
			`{"delta":`+x+`}`, `{"content_block":`+x+`}`,
			`{"content_block":{"type":"tool_use","name":"nm"},"content_block":{"name":`+x+`}}`,
			`{"content_block":{"type":"tool_use","name":"nm"},"CONTENT_BLOCK":{"type":`+x+`}}`,
			`{"delta":{"text":"aa","text":`+x+`}}`,
		)
	}
	evs = append(evs, `null`, ` null `, `"x"`, `[]`, `1`, `{}`, ` {"delta":{"text":"sp"}} `, `{"delta":{"text":"a"}`,
		`{"delta":{"text":"a"}} x`, `{"delta":{"text":"a",}}`, ``, `{"delta":{"text":"a\x"}}`)
	counted := 0
	for _, s := range evs {
		got, want := liveContentOf(provider.Anthropic, []byte(s)), liveContentUnmarshalled(provider.Anthropic, []byte(s))
		if got != want {
			t.Errorf("%s: %d, unmarshalled %d", s, got, want)
		}
		if want > 0 {
			counted++
		}
	}
	if counted < len(evs)/4 {
		t.Fatalf("only %d of %d events count anything", counted, len(evs))
	}
}
