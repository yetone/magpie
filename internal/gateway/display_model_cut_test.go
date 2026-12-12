package gateway

import (
	"bytes"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// A long Claude Code request to a model that isn't a Claude has its
// thinking display taken out in the model's one copy, with the billing
// line too, byte for byte what the rewrites did in turn; forwardOnce's
// withoutForeignDisplay then finds nothing to do and copies nothing. A
// body it can't tell that of is left to withoutForeignDisplay as before.
func TestModelAndDisplayCutInOneCopy(t *testing.T) {
	prompt := quoteJSON(strings.Repeat("You are Claude Code. Use <tools> & read files. ", 900)) // ~43 KB
	line := `x-anthropic-billing-header: cc_version=2.1.325.382; cc_entrypoint=cli; cch=7f3a1;`
	sys := `"system":[{"type":"text","text":"` + line + `"},{"type":"text","text":` + prompt + `}]`
	msgs := `"messages":[{"role":"user","content":[{"type":"text","text":"hi \u003cthere\u003e"}]}]`
	const to = "deepseek-v4.1-flash"
	for _, c := range []struct {
		name, body string
		fused      bool
	}{
		{"Claude Code's", `{"model":"claude-opus-5-5","max_tokens":32000,` + sys + `,"tools":[],"thinking":{"type":"adaptive","display":"omitted"},"output_config":{"effort":"medium"},"stream":true,` + msgs + `}`, true},
		{"thinking first", ` {"thinking":{"display":"summarized","type":"enabled","budget_tokens":31999} ,"model":"claude-opus-5-5",` + sys + `,` + msgs + `} `, true},
		{"between model and system", `{"model":"claude-opus-5-5","thinking":{"type":"adaptive","display":"highlights"},` + sys + `,` + msgs + `}`, true},
		{"display alone", `{"model":"claude-opus-5-5",` + sys + `,"thinking":{"display":"omitted"},` + msgs + `}`, true},
		{"no billing line", `{"model":"claude-opus-5-5","system":[{"type":"text","text":` + prompt + `}],"thinking":{"type":"adaptive","display":"omitted"},` + msgs + `}`, true},
		{"display escaped", `{"model":"claude-opus-5-5",` + sys + `,"thinking":{"type":"adaptive","displa\u0079":"omitted"},` + msgs + `}`, false},
		{"no display", `{"model":"claude-opus-5-5",` + sys + `,"thinking":{"type":"adaptive"},"pad":{"display":"x"},` + msgs + `}`, false},
		{"thinking twice", `{"model":"claude-opus-5-5",` + sys + `,"thinking":{"type":"adaptive","display":"omitted"},"thinking":{"type":"adaptive","display":"summarized"},` + msgs + `}`, false},
		{"model twice", `{"model":"claude-opus-5-5",` + sys + `,"thinking":{"type":"adaptive","display":"omitted"},"model":"claude-opus-5-5",` + msgs + `}`, false},
		{"thinking not an object", `{"model":"claude-opus-5-5",` + sys + `,"thinking":"display",` + msgs + `}`, false},
	} {
		body := []byte(c.body)
		if len(body) < validMemoMin || !gjson.ValidBytes(body) {
			t.Fatalf("%s: the fixture is %d bytes, valid %v", c.name, len(body), gjson.ValidBytes(body))
		}
		// forwardOnce's, after the billing line's
		after := func(b []byte) []byte { return withoutForeignDisplay(withoutBillingLine(b)) }
		want := after(rewriteModel(body, to))
		valid, members := longBody(body)
		lead := skipJSONSpace(body, 0)
		var model memberSpan
		for _, m := range members {
			if keyIs(body[lead+m.k0:lead+m.k1], "model") {
				model = m
				break
			}
		}
		if _, _, fused := modelWithCuts(body, lead, members, model, []byte(`"`+to+`"`), false, modelCuts{display: true}); !valid || fused != c.fused {
			t.Errorf("%s: cut in one copy %v, want %v", c.name, fused, c.fused)
		}
		release := holdBodyScoped(body, nil)
		got, rel := rewriteModelHeldCut(body, to, modelCuts{billing: true, display: true})
		again := after(got)
		if !bytes.Equal(again, want) {
			t.Errorf("%s: one copy wrote\n%.200s…%.300s\nin turn\n%.200s…%.300s", c.name, again, again[len(again)-300:], want, want[len(want)-300:])
		}
		if c.fused && &again[0] != &got[0] {
			t.Errorf("%s: withoutForeignDisplay or withoutBillingLine copied the body again", c.name)
		}
		gjson.ParseBytes(got).ForEach(func(k, v gjson.Result) bool {
			at, val, long := topRaw(got, k.Str)
			first := gjson.GetBytes(got, gjson.Escape(k.Str))
			if c.fused && (!long || string(val) != first.Raw || at != first.Index) {
				t.Errorf("%s: member %s held at %d as %.40q, is at %d as %.40q", c.name, k.Str, at, val, first.Index, first.Raw)
			}
			return true
		})
		if rel != nil {
			rel()
		}
		// asked of a Claude, nothing is cut: passthrough asks no display
		// cut of it, and withoutForeignDisplay keeps it
		if !c.fused {
			release()
			continue
		}
		claude, rel2 := rewriteModelHeldCut(body, "claude-opus-5-5-20261101", modelCuts{display: foreignDisplay("claude-opus-5-5-20261101")})
		if !bytes.Equal(withoutForeignDisplay(claude), rewriteModel(body, "claude-opus-5-5-20261101")) {
			t.Errorf("%s: a Claude's display was cut", c.name)
		}
		if rel2 != nil {
			rel2()
		}
		release()
	}
	// passthrough asks it of an Anthropic request to a model that isn't
	// a Claude, the way forwardOnce takes it out
	var p provider.Provider
	for _, c := range []struct {
		proto    provider.Protocol
		upstream string
		display  bool
	}{
		{provider.Anthropic, "deepseek-v4.1-flash", true},
		{provider.Anthropic, "claude-opus-5-5-20261101", false},
		{provider.Chat, "deepseek-v4.1-flash", false},
		{provider.Responses, "glm-5.2", false},
	} {
		if got := passthroughCuts(p, c.proto, "claude-opus-5-5", c.upstream).display; got != c.display {
			t.Errorf("%s to %s: display cut %v, want %v", c.proto, c.upstream, got, c.display)
		}
	}
	for m, foreign := range map[string]bool{"deepseek-v4.1-flash": true, "fake/m1": true, "anthropic/claude-sonnet-5-5": false, "opus-5-5": false, "Claude-Next": false, "": false, "glm-5.2": true} {
		if foreignDisplay(m) != foreign {
			t.Errorf("foreignDisplay(%q) = %v", m, !foreign)
		}
	}
}
