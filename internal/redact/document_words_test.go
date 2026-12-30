package redact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// The words of a document sent as text (Anthropic's source of type "text",
// its words under "data") are masked like the rest of what is said, and the
// model's answer has them back. A picture's or a sound's data, a PDF's, and
// what a vendor sealed go as written, whatever digits are in them.
func TestDocumentWordsMasked(t *testing.T) {
	t.Cleanup(Forget)
	Forget()
	o := Options{Secrets: true, Personal: true}
	const phone, mail = "13800138000", "zhang.san@corp-mail.cn"
	key := "ghp_" + "016C7f2e9Ab3dE4gH5jK6mN8pQ1rS2tU3vW4"
	doc := `call ` + phone + `\nmail ` + mail + `\ntoken ` + key
	user := func(block string) string {
		return `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"look"},` + block + `]}]}`
	}
	source := func(members string) string { return user(`{"type":"document","source":{` + members + `}}`) }
	long := strings.Repeat("a line of the log\\n", 4<<10)

	for name, body := range map[string]string{
		"a document":       source(`"type":"text","media_type":"text/plain","data":"` + doc + `"`),
		"type after data":  source(`"data":"` + doc + `","media_type":"text/plain","type":"text"`),
		"escaped names":    source(`"\u0074ype":"te\u0078t","d\u0061ta":"` + doc + `"`),
		"data twice":       source(`"data":"` + doc + `","type":"text","data":"` + doc + `"`),
		"in a tool result": user(`{"type":"tool_result","tool_use_id":"t","content":[{"type":"document","source":{"type":"text","media_type":"text/plain","data":"` + doc + `"}}]}`),
		"in system":        `{"model":"m","system":[{"type":"document","source":{"type":"text","media_type":"text/plain","data":"` + doc + `"}}],"messages":[]}`,
		"a long one":       source(`"type":"text","media_type":"text/plain","data":"` + long + doc + long + `"`),
		"one number":       source(`"type":"text","media_type":"text/plain","data":"` + phone + `"`),
		"one address":      source(`"type":"text","media_type":"text/plain","data":"` + mail + `"`),
		"words, no type":   user(`{"type":"note","data":"` + doc + `"}`),
		"Chinese, no type": user(`{"type":"note","data":"\u7535\u8bdd` + phone + `"}`),
	} {
		t.Run(name, func(t *testing.T) {
			for range 2 { // the second time as a message known from before
				out, n := MaskJSON([]byte(body), o)
				if n == 0 || !gjson.ValidBytes(out) {
					t.Fatalf("masked %d: %.300s", n, out)
				}
				for _, v := range []string{phone, mail, key} {
					if strings.Contains(string(out), v) {
						t.Errorf("%s went out: %.300s", v, out)
					}
				}
				if back := RestoreJSON(out); gjson.GetBytes(back, "@this|@ugly").Raw != gjson.Get(body, "@this|@ugly").Raw && !strings.Contains(body, `\u`) {
					t.Errorf("put back as %.300s", back)
				}
			}
		})
	}

	sealed := "EmwKAhgBEgy3" + phone + "Ab9/xQ+7" + strings.Repeat("k3Zp9Lw2", 40) + "=="
	for name, body := range map[string]string{
		"a picture":                    user(`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + sealed + `"}}`),
		"slashes escaped":              user(`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + strings.ReplaceAll(strings.ReplaceAll(sealed, "/", `\/`), "=", `\u003d`) + `"}}`),
		"in lines":                     source(`"type":"base64","media_type":"application/pdf","data":"` + sealed + `\r\n` + sealed + `"`),
		"in lines, indented":           source(`"type":"base64","media_type":"application/pdf","data":"` + strings.Repeat(sealed[:76]+`\n    `, 9) + `"`),
		"a short PDF":                  source(`"type":"base64","media_type":"application/pdf","data":"` + phone + `"`),
		"a sound":                      user(`{"type":"input_audio","input_audio":{"format":"wav","data":"` + sealed + `"}}`),
		"Gemini's":                     `{"contents":[{"role":"user","parts":[{"inlineData":{"mimeType":"image/png","data":"` + sealed + `"}}]}]}`,
		"redacted thinking":            `{"messages":[{"role":"assistant","content":[{"type":"redacted_thinking","data":"` + sealed + `"},{"type":"text","text":"ok"}]}]}`,
		"sealed with words":            `{"messages":[{"role":"assistant","content":[{"type":"redacted_thinking","data":"v1 ` + phone + ` ` + sealed + `"},{"type":"text","text":"ok"}]}]}`,
		"sealed reasoning, with words": `{"messages":[{"role":"assistant","content":"ok","reasoning_details":[{"type":"reasoning.encrypted","data":"v1 ` + phone + ` ` + sealed + `"}]}]}`,
		"sealed reasoning":             `{"messages":[{"role":"assistant","content":"ok","reasoning_details":[{"type":"reasoning.encrypted","data":"` + sealed + `"}]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			Forget()
			if out, n := MaskJSON([]byte(body), o); n != 0 || string(out) != body {
				t.Errorf("changed, masked %d: %.300s", n, out)
			}
		})
	}
}

// What tells words under "data" from an encoding, read as the body has it
// and as decoded. A picture's is read at its ends, not all of it.
func TestWordsIn(t *testing.T) {
	big := strings.Repeat("iVBORw0K", 1<<20)
	lines := strings.Repeat(strings.Repeat("iVBORw0K", 8)+"\\r\\n  ", 400)
	for _, tc := range []struct {
		raw  string // between the quotes
		want bool
	}{
		{big, false},
		{"a word " + big, true},
		{big + " a word", true},
		{big + "字", true},
		{big + " a word " + big, false}, // its middle isn't read
		{lines + "AA==", false},
		{lines + "AA==\\r\\n", false},
		{`iVBO\/Rw0K\u003d\r\n`, false},
		{"13800138000", false}, // nothing says it is words
		{"call 13800138000", true},
		{`A=1\nB=2`, true},
		{`a\tb`, true},
		{`a\u0020b`, true},
		{`C:\\ b`, true},
		{`\u4e2d`, true},
		{`\u00e9`, true},
		{" ", false},
		{"", false},
	} {
		var s string
		if err := json.Unmarshal([]byte(`"`+tc.raw+`"`), &s); err != nil {
			t.Fatal(err)
		}
		if raw, dec := wordsIn([]byte(tc.raw), true), wordsIn(s, false); raw != tc.want || dec != tc.want {
			t.Errorf("%.30q: %v as written, %v decoded, want %v", tc.raw, raw, dec, tc.want)
		}
	}
}
