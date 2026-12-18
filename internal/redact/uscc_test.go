package redact

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUSCCMask(t *testing.T) {
	// The first code is GB 32100's worked example. The second is a
	// synthetic code with a valid outer checksum and no live data.
	const example = "91350100M000100Y43"
	const synthetic = "91310115Q7W8E9R0TM"
	on := Options{Personal: true, Kinds: map[string]bool{"uscc": true}}
	for _, o := range []Options{
		{Personal: true},
		{Personal: true, Kinds: map[string]bool{"uscc": false}},
		{Secrets: true, Kinds: on.Kinds},
	} {
		in := "统一社会信用代码：" + example
		if got, n := Mask(in, o); got != in || n != 0 {
			t.Errorf("USCC off: %d masked in %q", n, got)
		}
	}
	for _, in := range []string{
		"订单号：" + synthetic,
		"serial_id=" + synthetic,
		"xuscc=" + synthetic,
		"uscc=" + synthetic + "_1",
		"uscc=" + synthetic + "1",
		"uscc=" + synthetic[:17] + "N",                 // wrong checksum
		"uscc=" + synthetic[:9] + "O" + synthetic[10:], // excluded letter
	} {
		if got, n := Mask(in, on); got != in || n != 0 {
			t.Errorf("%q: %d masked in %q", in, n, got)
		}
	}
	for _, tc := range []struct{ prefix, code, suffix string }{
		{"统一社会信用代码：", example, "；金额：100 元"},
		{"統一社會信用代碼　", example, "。"},
		{`{"unifiedSocialCreditCode":"`, synthetic, `","amount":100}`},
		{"Unified Social Credit Code: ", strings.ToLower(synthetic), "."},
		{"USCC=", synthetic, "\n"},
	} {
		in := tc.prefix + tc.code + tc.suffix
		var hits []Hit
		o := on
		o.Seen = func(h Hit) { hits = append(hits, h) }
		got, n := Mask(in, o)
		want := tc.prefix + placeholder("USCC", tc.code) + tc.suffix
		if got != want || n != 1 || len(hits) != 1 || hits[0].By != ByRule {
			t.Errorf("%q: %d masked in %q, want %q and a rule hit", in, n, got, want)
		}
		if back := Restore(got, false); back != in {
			t.Errorf("restore %q: got %q", in, back)
		}
	}
	if out, n := Mask("先前的编号 "+synthetic, on); n != 1 || out != "先前的编号 "+placeholder("USCC", synthetic) {
		t.Errorf("known USCC: %d masked in %q", n, out)
	}
	for _, in := range []string{"ref_" + synthetic, synthetic + "-suffix"} {
		if out, n := Mask(in, on); out != in || n != 0 {
			t.Errorf("known USCC inside a longer identifier: %d masked in %q", n, out)
		}
	}
}

func TestUSCCMaskJSON(t *testing.T) {
	const code = "91310115AB00000001"
	const other = "91310115A00000000A"
	body := []byte(`{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"toolu_9","name":"review_invoice","input":{"unified_social_credit_code":"` + code + `","order_id":"` + other + `"}}]}]}`)
	on := Options{Personal: true, Kinds: map[string]bool{"uscc": true}}
	out, n := MaskJSON(body, on)
	if n != 1 || !json.Valid(out) || strings.Contains(string(out), code) || !strings.Contains(string(out), `"order_id":"`+other+`"`) || !strings.Contains(string(out), placeholder("USCC", code)) {
		t.Fatalf("structured tool input: %d masked in %s", n, out)
	}
	if back := RestoreJSON(out); string(back) != string(body) {
		t.Fatalf("restored %s, want %s", back, body)
	}
	if got, n := MaskJSON(body, Options{Personal: true}); n != 0 || string(got) != string(body) {
		t.Fatalf("USCC off after being masked: %d masked in %s", n, got)
	}
}
