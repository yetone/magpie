package gateway

import (
	"bytes"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// A long Claude Code request to a vendor's model has its model and its
// billing line rewritten in one copy, byte for byte what the two did in
// turn, and its held members say where every member now is. A system the
// line would leave empty, or one with no line, is left to
// withoutBillingLine as before.
func TestModelAndBillingCutInOneCopy(t *testing.T) {
	prompt := quoteJSON(strings.Repeat("You are Claude Code. Use <tools> & read files. ", 900)) // ~43 KB
	line := `x-anthropic-billing-header: cc_version=2.1.325.382; cc_entrypoint=cli; cch=7f3a1;`
	msgs := `"messages":[{"role":"user","content":[{"type":"text","text":"hi \u003cthere\u003e"}]}]`
	for _, c := range []struct {
		name, body string
		fused      bool
	}{
		{"blocks", `{"model":"claude-opus-5-5","max_tokens":32000,"system":[{"type":"text","text":"` + line + `"},{"type":"text","text":"You are Claude Code.","cache_control":{"type":"ephemeral"}},{"type":"text","text":` + prompt + `}],"stream":true,` + msgs + `}`, true},
		{"system first", ` {"system":[{"type":"text","text":"` + line + `"} , {"type":"text","text":` + prompt + `}],"model":"claude-opus-5-5",` + msgs + `} `, true},
		{"line opens the first block", `{"model":"claude-opus-5-5","system":[{"type":"text","text":"` + line + `\nYou are Claude Code.","cache_control":{"type":"ephemeral"}},{"type":"text","text":` + prompt + `}],` + msgs + `}`, true},
		{"a string", `{"model":"claude-opus-5-5","system":"` + line + `\n` + strings.Trim(prompt, `"`) + `",` + msgs + `}`, true},
		{"twice named", `{"model":"claude-opus-5-5","system":[{"type":"text","text":"` + line + `"},{"type":"text","text":` + prompt + `}],"system":"` + line + `",` + msgs + `}`, true},
		{"the line alone", `{"model":"claude-opus-5-5","system":[{"type":"text","text":"` + line + `"}],"pad":` + prompt + `,` + msgs + `}`, false},
		{"no line", `{"model":"claude-opus-5-5","system":[{"type":"text","text":` + prompt + `}],` + msgs + `}`, false},
		{"the line in a message only", `{"model":"claude-opus-5-5","system":[{"type":"text","text":` + prompt + `}],"messages":[{"role":"user","content":"` + line + `"}]}`, false},
	} {
		body := []byte(c.body)
		if len(body) < validMemoMin || !gjson.ValidBytes(body) {
			t.Fatalf("%s: the fixture is %d bytes, valid %v", c.name, len(body), gjson.ValidBytes(body))
		}
		want := withoutBillingLine(rewriteModel(body, "deepseek-v4.1-flash"))
		valid, members := longBody(body)
		lead := skipJSONSpace(body, 0)
		var model memberSpan
		for _, m := range members {
			if keyIs(body[lead+m.k0:lead+m.k1], "model") {
				model = m
				break
			}
		}
		_, _, fused := modelWithCuts(body, lead, members, model, []byte(`"deepseek-v4.1-flash"`), false, modelCuts{billing: true})
		if !valid || fused != c.fused {
			t.Errorf("%s: cut in one copy %v, want %v", c.name, fused, c.fused)
		}
		release := holdBodyScoped(body, nil)
		got, rel := rewriteModelHeldCut(body, "deepseek-v4.1-flash", modelCuts{billing: true})
		// forwardOnce calls withoutBillingLine after, a no-op when cut
		again := withoutBillingLine(got)
		if !bytes.Equal(again, want) {
			t.Errorf("%s: one copy wrote\n%.300s\nthe two in turn\n%.300s", c.name, again, want)
		}
		if c.fused && &again[0] != &got[0] {
			t.Errorf("%s: withoutBillingLine copied the body again", c.name)
		}
		// every member where the held spans say
		gjson.ParseBytes(got).ForEach(func(k, v gjson.Result) bool {
			at, val, long := topRaw(got, k.Str)
			first := gjson.GetBytes(got, gjson.Escape(k.Str))
			if !long || string(val) != first.Raw || at != first.Index {
				t.Errorf("%s: member %s held at %d as %.40q, is at %d as %.40q", c.name, k.Str, at, val, first.Index, first.Raw)
			}
			return true
		})
		if rel != nil {
			rel()
		}
		release()
		// and through the thinking-off rewrite, which cuts it in the
		// same copy where it rewrites the model alone (a body that asked
		// for thinking)
		asked := []byte(strings.Replace(c.body, `"model":`, `"thinking":{"type":"adaptive"},"model":`, 1))
		got2, rel2 := rewriteModelAndThinkingOffHeldCut(asked, "deepseek-v4.1-flash", modelCuts{billing: true})
		if want2, rel3 := rewriteModelAndThinkingOffHeld(asked, "deepseek-v4.1-flash"); !bytes.Equal(withoutBillingLine(got2), withoutBillingLine(want2)) {
			t.Errorf("%s: thinking off, one copy wrote\n%.300s", c.name, got2)
		} else if rel3 != nil {
			rel3()
		}
		if rel2 != nil {
			rel2()
		}
	}
}

// The billing line's cut, read in place, is withoutBillingLine's as it
// was for every shape of system, short bodies too.
func TestSystemWithoutBillingAsBefore(t *testing.T) {
	line := `x-anthropic-billing-header: cc_version=2.1.325.382; cc_entrypoint=cli;`
	for _, c := range []struct{ body, want string }{
		{`{"system":[{"type":"text","text":"` + line + `"},{"type":"text","text":"a"}],"m":1}`, `{"system":[{"type":"text","text":"a"}],"m":1}`},
		{`{"system":[ {"type":"text","text":"` + line + `\nYou are <x>."} ,{"type":"image"}],"m":1}`, `{"system":[{"type":"text","text":"You are <x>."},{"type":"image"}],"m":1}`},
		{`{"system":[{"type":"text","text":"a"},{"type":"text","text":"` + line + `"}],"m":1}`, `{"system":[{"type":"text","text":"a"}],"m":1}`},
		{`{"system":[{"type":"text","text":"` + line + `"}],"m":1}`, `{"m":1}`},
		{`{"system":"` + line + `\nhi","m":1}`, `{"system":"hi","m":1}`},
		{`{"system":[{"type":"text","text":"` + line + `"},],"m":1}`, ``},
		{`{"system":[{"type":"text","text":"b"}],"m":"` + line + `"}`, ``},
	} {
		got := withoutBillingLine([]byte(c.body))
		if c.want == "" {
			c.want = c.body
		}
		if string(got) != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.body, got, c.want)
		}
	}
}
