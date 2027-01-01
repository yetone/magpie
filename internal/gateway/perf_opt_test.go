package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"hash/fnv"
	"math/rand/v2"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

func TestDecodeJSONMisfitMatchesStdlib(t *testing.T) {
	inputs := []string{"[]", "  []", "{}", "  {}", "123", "  true", `"hi"`}
	makers := []func() any{
		func() any { var s struct{ A int }; return &s },
		func() any { var s []int; return &s },
		func() any { var s string; return &s },
		func() any { var n int; return &n },
		func() any { var b bool; return &b },
		func() any { var p *string; return &p },
	}
	for _, in := range inputs {
		for _, mk := range makers {
			gotDst, wantDst := mk(), mk()
			gotErr := decodeJSON([]byte(in), gotDst)
			wantErr := json.Unmarshal([]byte(in), wantDst)
			if (gotErr == nil) != (wantErr == nil) {
				t.Fatalf("in=%s dst=%T: gotErr=%v wantErr=%v", in, gotDst, gotErr, wantErr)
			}
			if wantErr == nil {
				continue
			}
			var ge, we *json.UnmarshalTypeError
			if errors.As(wantErr, &we) {
				if !errors.As(gotErr, &ge) {
					t.Fatalf("in=%s dst=%T: got %T (%v), want *UnmarshalTypeError (%v)", in, gotDst, gotErr, gotErr, we)
				}
				if ge.Value != we.Value || ge.Type != we.Type || ge.Offset != we.Offset {
					t.Errorf("in=%s dst=%T: got {Value:%q Type:%v Offset:%d}, want {Value:%q Type:%v Offset:%d}",
						in, gotDst, ge.Value, ge.Type, ge.Offset, we.Value, we.Type, we.Offset)
				}
			}
		}
	}
}

func TestHeldBodyRewritePreservesSpans(t *testing.T) {
	pad := strings.Repeat("x", validMemoMin+512)
	orig := []byte(`{"model":"claude-old","messages":[{"role":"user","content":"` + pad + `"}],"stream":true}`)

	var scans, splits int
	sf := func([]byte) { scans++ }
	tf := func([]byte) { splits++ }
	validScanned.Store(&sf)
	topSplit.Store(&tf)
	t.Cleanup(func() {
		validScanned.Store(nil)
		topSplit.Store(nil)
	})

	defer holdBodyScoped(orig, nil)()
	if _, found, ok := topMember(orig, "model"); !ok || !found {
		t.Fatal("orig topMember failed")
	}
	scansAfterOrig, splitsAfterOrig := scans, splits

	rewritten, release1 := rewriteModelHeld(orig, "claude-much-longer-upstream-model")
	defer release1()
	if want := rewriteModel(orig, "claude-much-longer-upstream-model"); !bytes.Equal(rewritten, want) {
		t.Fatalf("rewriteModelHeld mismatch")
	}
	noThink, release2 := thinkingOffUnlessAskedHeld(rewritten)
	defer release2()
	if want := thinkingOffUnlessAsked(rewritten); !bytes.Equal(noThink, want) {
		t.Fatalf("thinkingOffUnlessAskedHeld mismatch")
	}

	// Reading members of both rewritten bodies should reuse shifted spans with no re-scan/re-split.
	for name, want := range map[string]string{
		"model":    `"claude-much-longer-upstream-model"`,
		"stream":   `true`,
		"thinking": `{"type":"disabled"}`,
	} {
		got, found, ok := topMember(noThink, name)
		if !ok || !found || string(got) != want {
			t.Fatalf("topMember(noThink, %q) = (%q, %v, %v), want %q", name, got, found, ok, want)
		}
	}
	if scans != scansAfterOrig || splits != splitsAfterOrig {
		t.Fatalf("rewritten held bodies triggered extra scan/split: scans %d->%d splits %d->%d",
			scansAfterOrig, scans, splitsAfterOrig, splits)
	}

	fused, release3 := rewriteModelAndThinkingOffHeld(orig, "claude-much-longer-upstream-model")
	defer release3()
	if !bytes.Equal(fused, noThink) {
		t.Fatalf("rewriteModelAndThinkingOffHeld mismatch")
	}
	for name, want := range map[string]string{
		"model":    `"claude-much-longer-upstream-model"`,
		"stream":   `true`,
		"thinking": `{"type":"disabled"}`,
	} {
		got, found, ok := topMember(fused, name)
		if !ok || !found || string(got) != want {
			t.Fatalf("topMember(fused, %q) = (%q, %v, %v), want %q", name, got, found, ok, want)
		}
	}
	if scans != scansAfterOrig || splits != splitsAfterOrig {
		t.Fatalf("fused held body triggered extra scan/split: scans %d->%d splits %d->%d",
			scansAfterOrig, scans, splitsAfterOrig, splits)
	}
}

func TestPromptBuilderFastCallOfAndBlocks(t *testing.T) {
	c1 := callOf("Read", []byte(`{"path":"b.go","file_path":"a.go"}`))
	if len(c1.files) != 1 || c1.files[0] != "a.go" {
		t.Fatalf("callOf Read priority failed: %+v", c1)
	}
	c2 := callOf("Bash", []byte(`{"command":"cat foo.txt bar.txt"}`))
	if !reflect.DeepEqual(c2.files, []string{"foo.txt", "bar.txt"}) {
		t.Fatalf("callOf Bash failed: %+v", c2)
	}
	c3 := callOf("Bash", []byte(`{"command":["cat","baz.txt"]}`))
	if !reflect.DeepEqual(c3.files, []string{"baz.txt"}) {
		t.Fatalf("callOf Bash argv failed: %+v", c3)
	}
	c4 := callOf("exec", []byte(`text(await tools.exec_command({cmd:"cat js.txt"}))`))
	if c4.name != "exec_command" || !reflect.DeepEqual(c4.files, []string{"js.txt"}) {
		t.Fatalf("callOf JS fallback failed: %+v", c4)
	}

	body := []byte(`{"model":"claude-sonnet-4-5","tools":[{"name":"Read","input_schema":{}}],"messages":[
		{"role":"user","content":[{"type":"text","text":"hello"}]},
		{"role":"assistant","content":[{"type":"tool_use","id":"u1","name":"Read","input":{"file_path":"main.go"}}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"u1","content":[{"type":"text","text":"line1"},{"type":"text","text":"line2"}]}]}
	]}`)
	bSize := newPromptBuilder()
	bKeep := newPromptBuilder()
	bKeep.keep = true
	bKeep.pieces = map[string][]PromptPiece{}
	if !bSize.anthropic(body) || !bKeep.anthropic(body) {
		t.Fatal("anthropic prompt parse failed")
	}
	pSize, pKeep := bSize.prompt(), bKeep.prompt()
	if !reflect.DeepEqual(pSize, pKeep) {
		t.Fatalf("prompt mismatch keep=false vs keep=true:\n got=%+v\nwant=%+v", pSize, pKeep)
	}
}

func TestMessagesPairedFastAndUnicodeEscapes(t *testing.T) {
	paired := []byte(`{"messages":[
		{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"f","input":{}},{"type":"tool_use","id":"t1","name":"f","input":{}}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}
	]}`)
	if got := toolBlocksPaired(paired); !bytes.Equal(got, paired) {
		t.Fatalf("paired duplicate id changed: %s", got)
	}

	unpairedEsc := []byte(`{"messages":[
		{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"f","input":{}},{"type":"tool\u005fuse","id":"t2","name":"f","input":{}}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}
	]}`)
	ids := clientToolUseIDs(unpairedEsc)
	if !ids.has("t1") || !ids.has("t2") {
		t.Fatalf("clientToolUseIDs missed unicode-escaped tool_use: %+v", ids)
	}
	if got := toolBlocksPaired(unpairedEsc); bytes.Equal(got, unpairedEsc) {
		t.Fatalf("toolBlocksPaired missed unicode-escaped unpaired tool_use")
	}

	orphanEscResult := []byte(`{"messages":[
		{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"f","input":{}}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]},
		{"role":"user","content":[{"type":"tool\u005fresult","tool_use_id":"orphan","content":"oops"}]}
	]}`)
	if got := toolBlocksPaired(orphanEscResult); bytes.Equal(got, orphanEscResult) {
		t.Fatalf("toolBlocksPaired missed unicode-escaped orphan tool_result")
	}

	misordered := []byte(`{"messages":[
		{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"f","input":{}},{"type":"text","text":"after"}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}
	]}`)
	if got := toolBlocksPaired(misordered); bytes.Equal(got, misordered) {
		t.Fatalf("toolBlocksPaired missed callsLast text after tool_use")
	}
}

func TestLeanImagesAndFactsEquivalence(t *testing.T) {
	b64 := "iVBORw0KGgo" + strings.Repeat("A", leanMin+64)
	body := []byte(`{"a":"` + b64 + `","b":"data:image/png;base64,` + b64 + `","c":"` + b64[:100] + `","d":"` + b64 + `\n"}`)
	lean, kept := leanImages(body, false)
	if len(kept) != 0 {
		t.Fatalf("unexpected kept ids: %v", kept)
	}
	if bytes.Contains(lean, []byte(`"a":"iVBOR`)) || !bytes.Contains(lean, []byte(`"a":"`+imageRef+`"`)) {
		t.Fatalf("bare PNG not swapped: %s", lean)
	}
	if !bytes.Contains(lean, []byte(`"b":"data:image/png;base64,`+imageRef+`"`)) {
		t.Fatalf("data URI PNG not swapped: %s", lean)
	}
	if !bytes.Contains(lean, []byte(`"c":"`+b64[:100]+`"`)) || !bytes.Contains(lean, []byte(`\n"`)) {
		t.Fatalf("short or escaped string unexpectedly swapped")
	}

	// Verify readFacts matches full parseIn(..., false) on rich multimodal inputs.
	cases := []struct {
		name  string
		proto provider.Protocol
		body  string
	}{
		{
			name:  "chat-multimodal",
			proto: provider.Chat,
			body: `{"model":"m","messages":[
				{"role":"user","content":[
					{"type":"text","text":"Working directory: /tmp/proj"},
					{"type":"image_url","image_url":{"url":"data:image/png;base64,` + b64 + `"}},
					{"type":"file","file":{"file_data":"data:application/pdf;base64,"}},
					{"type":"file","file":{"file_data":"data:application/pdf;base64,` + b64 + `"}},
					{"type":"video_url","video_url":{"url":"https://example.com/a.mp4"}},
					{"type":"input_audio","input_audio":{"data":"AAAA","format":"wav"}}
				]},
				{"role":"assistant","content":"ok"},
				{"role":"user","content":[{"Type":"image_url","image_url":{"url":"data:image/png;base64,` + b64 + `"}}]}
			]}`,
		},
		{
			name:  "responses-multimodal",
			proto: provider.Responses,
			body: `{"model":"m","input":[
				{"type":"message","role":"user","content":[
					{"type":"input_text","text":"hello"},
					{"type":"input_image","image_url":"data:image/png;base64,` + b64 + `"},
					{"type":"input_file","file_id":"file_1","filename":"clip.mp4"},
					{"type":"input_file","file_id":"file_2","filename":"doc.pdf"}
				]},
				{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]},
				{"type":"message","role":"user","content":[{"type":"input_image","image_url":""}]}
			]}`,
		},
		{
			name:  "anthropic-multimodal",
			proto: provider.Anthropic,
			body: `{"model":"m","messages":[
				{"role":"user","content":[
					{"type":"text","text":"hello"},
					{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + b64 + `"}},
					{"type":"document","source":{"type":"text","media_type":"text/plain","data":"doc words"}},
					{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"` + b64 + `"}},
					{"type":"video","source":{"type":"url","url":"https://example.com/v.mp4"}}
				]},
				{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"f","input":{}}]},
				{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"big"}]}
			]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.body)
			got := readFacts(tc.proto, raw)
			full, err := parseIn(tc.proto, raw, false)
			if err != nil {
				t.Fatalf("parseIn full failed: %v", err)
			}
			var want bodyFacts
			want.turn, want.within = turnIn(full)
			want.dir, want.git = workPlace(full)
			want.compact = compacting(full)
			want.asked, want.wordy = askedKept(gatewayQuery(full))
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("readFacts = %+v, want %+v", got, want)
			}
		})
	}

	// Invalid block field type in Anthropic still fails in facts mode.
	badAnth := []byte(`{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":123}]}]}`)
	if _, err := parseIn(provider.Anthropic, badAnth, true); err == nil {
		t.Fatal("expected error on numeric Anthropic text block in facts mode")
	}
}

func TestTokensAndLenJSONStringMatchesUnquote(t *testing.T) {
	cases := [][]byte{
		[]byte(`""`),
		[]byte(`"short"`),
		[]byte(`"0123456789abcdef0123456789abcdef"`),
		[]byte(`"line1\nline2\t\"quoted\"\\slash\/end\b\f\r"`),
		[]byte(`"ascii prefix 0123456789 中文 emoji 🚀 and \u0041 \u4e2d \uD83D\uDE80"`),
		[]byte(`"lone surrogate \uD800 then pair \uD800\uDC00"`),
		[]byte("\"invalid utf8 \xff\xfe\\n tail\""),
		[]byte(`"\u123"`),
		[]byte("\"raw\nctrl\""),
	}
	for _, raw := range cases {
		wantStr, wantOK := unquoteJSON(raw)
		tk, bl, ok := tokensAndLenJSONString(raw)
		if ok != wantOK {
			t.Errorf("tokensAndLenJSONString(%q): ok=%v, want %v", raw, ok, wantOK)
			continue
		}
		if ok {
			if wantTK := tokensOf(wantStr); tk != wantTK || bl != len(wantStr) {
				t.Errorf("tokensAndLenJSONString(%q) = (%d,%d), want (%d,%d)", raw, tk, bl, wantTK, len(wantStr))
			}
		}
	}
	big := []byte(`"` + strings.Repeat("func foo() { return 42 }\\n", 200) + `"`)
	if allocs := testenv.AllocsPerRun(50, func() {
		if _, _, ok := tokensAndLenJSONString(big); !ok {
			t.Fatal("failed")
		}
	}); allocs != 0 {
		t.Errorf("tokensAndLenJSONString allocated %.1f times, want 0", allocs)
	}
}

func TestGetInMatchesGJSON(t *testing.T) {
	pad := strings.Repeat("x", validMemoMin+512)
	body := []byte("  {\"model\":\"claude-sonnet-4-5\",\"pad\":\"" + pad + "\",\"thinking\":{\"display\":\"omitted\"},\"dup\":1,\"dup\":2,\"arr\":[{\"k\":\"v\"},{\"k\":\"w\"}]}")
	if done := holdBodyScoped(body, nil); done != nil {
		defer done()
	}
	for _, path := range []string{"model", "model.", "thinking", "thinking.display", "thinking.@this", "dup", "arr.0.k", "arr.#.k", "missing", "missing|@keys"} {
		got := getIn(body, path)
		want := gjson.GetBytes(body, path)
		if got.Type != want.Type || got.Raw != want.Raw || got.Index != want.Index || !slices.Equal(got.Indexes, want.Indexes) {
			t.Errorf("getIn(%q) = {Type:%v Raw:%q Index:%d Indexes:%v}, want {Type:%v Raw:%q Index:%d Indexes:%v}",
				path, got.Type, got.Raw, got.Index, got.Indexes, want.Type, want.Raw, want.Index, want.Indexes)
		}
	}
	// Escaped top-level key falls back to gjson cleanly.
	esc := []byte("{\"m\\u006fdel\":\"esc-ok\",\"pad\":\"" + pad + "\"}")
	if done := holdBodyScoped(esc, nil); done != nil {
		defer done()
	}
	if got, want := getIn(esc, "model"), gjson.GetBytes(esc, "model"); got.Type != want.Type || got.Raw != want.Raw || got.Index != want.Index {
		t.Errorf("getIn(escaped, model) = %+v, want %+v", got, want)
	}
}

func TestAnthropicPromptFastMatchesKeep(t *testing.T) {
	body := []byte(`{
		"model":"claude-sonnet-4-5",
		"system":[{"type":"text","text":"be concise"}],
		"messages":[
			{"role":"user","content":"hello world"},
			{"role":"assistant","content":[
				{"type":"thinking","thinking":"plan step 1\nstep 2 中文"},
				{"type":"redacted_thinking","data":"abcdef0123456789"},
				{"type":"text","text":"calling tool\nnow 🚀"},
				{"type":"tool_use","id":"tu_1","name":"Read","input":{"file_path":"/tmp/a.go"}}
			]},
			{"role":"user","content":[
				{"type":"tool_result","tool_use_id":"tu_1","content":"line1\nline2\nline3"},
				{"type":"tool_result","tool_use_id":"tu_2","content":[{"type":"text","text":"part a"},{"type":"text","text":"part b\n中文"}]}
			]},
			{"role":"assistant","content":"plain reply\nwith escape"}
		]
	}`)
	if done := holdBodyScoped(body, nil); done != nil {
		defer done()
	}
	fast, kept := newPromptBuilder(), newPromptBuilder()
	kept.keep = true
	kept.pieces = map[string][]PromptPiece{}
	if !fast.anthropic(body) || !kept.anthropic(body) {
		t.Fatal("anthropic prompt parse failed")
	}
	pf, pk := fast.prompt(), kept.prompt()
	if !reflect.DeepEqual(pf, pk) {
		t.Fatalf("fast prompt != kept prompt:\nfast: %+v\nkept: %+v", pf, pk)
	}
}

func BenchmarkSSEEventWordsAndTiming(b *testing.B) {
	events := []struct {
		name string
		raw  []byte
	}{
		{"anthropic_text", []byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hello world, streaming token!\"}}")},
		{"anthropic_think", []byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"Let me analyze the problem step by step.\"}}")},
		{"responses_text", []byte("event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"item_id\":\"msg_1\",\"delta\":\"Streaming response chunk\"}")},
		{"chat_text", []byte("data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hello from OpenAI chat\"}}]}")},
		{"chat_think", []byte("data: {\"id\":\"chatcmpl-1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"reasoning_content\":\"Thinking about edge cases\"}}]}")},
		{"gemini_text", []byte("data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"Gemini reply token\"}]}}]}")},
	}
	for _, tc := range events {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				th, tx := eventWords(tc.raw)
				c, t, r, h, s := timingParts(tc.raw)
				if (th == "" && tx == "") || (!c && !t && !r && !h && s == 0) {
					b.Fatal("unexpected empty event")
				}
			}
		})
	}
}

func BenchmarkRefusesHistoryToolsMiss(b *testing.B) {
	names := make([]string, 50)
	for i := range names {
		names[i] = "mcp__server__tool_action_" + string(rune('a'+i%26)) + string(rune('0'+i/26))
	}
	errBody := []byte(`{"type":"error","error":{"type":"invalid_request_error","message":"messages.4.content.0: max_tokens exceeds model context window limit"}}`)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if refusesHistoryTools(errBody, names, false) {
			b.Fatal("unexpected match")
		}
	}
}

func BenchmarkRunOnWordsAdversarial(b *testing.B) {
	// Near-periodic 4096-byte unit (unitMost): naive O(N^2) period scan checks ~1024*4096 bytes.
	s := strings.Repeat("a", unitMost-1) + "b"
	b.SetBytes(int64(len(s)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, ok := runOnWords(s); ok {
			b.Fatal("unexpected loop")
		}
	}
}

func TestMinBytePeriodMatchesBruteForce(t *testing.T) {
	brute := func(s string) int {
		for p := 1; 4*p <= len(s); p++ {
			i := p
			for i < len(s) && s[i] == s[i-p] {
				i++
			}
			if i == len(s) {
				return p
			}
		}
		return 0
	}
	fixed := []string{
		"", "a", "aa", "aaa", "aaaa", "aaaab", "abababab", "ababababa",
		"abcabcabcab", "abcabcabcabc", strings.Repeat("中文", 4),
		strings.Repeat("a", unitMost-1) + "b",
		strings.Repeat("xyz12", 900), // exceeds stack [unitMost+8]
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 400 {
		n := rng.IntN(64) + 1
		alpha := rng.IntN(3) + 1
		b := make([]byte, n)
		for i := range b {
			b[i] = byte('a' + rng.IntN(alpha))
		}
		fixed = append(fixed, string(b))
	}
	for _, s := range fixed {
		want := brute(s)
		got := 0
		if len(s) >= 4 {
			if p := minBytePeriod(s); 4*p <= len(s) {
				got = p
			}
		}
		if got != want {
			t.Fatalf("len=%d %q: got period %d, want %d", len(s), s[:min(len(s), 32)], got, want)
		}
	}
}

func TestUnitKeyHashBytesMatchesUnitKey(t *testing.T) {
	cases := []string{
		"", "   ", "12345", "0xdeadbeef", "v2", "Hello, World!..",
		"  Now...  ", "Writing: ", "好。", "Hello 世界!", "a_b_c",
		"a1_b2", "a1_b2 word", strings.Repeat("AbC", 120) + "!!!",
		strings.Repeat("世", 120) + "。", "\u00a0Test\u00a0",
	}
	for _, s := range cases {
		wantKey, wantOK := unitKey(s)
		var wantSum uint64
		if wantOK {
			h := fnv.New64a()
			h.Write([]byte(wantKey))
			wantSum = h.Sum64()
		}
		gotSum, gotOK := unitKeyHashBytes([]byte(s))
		if gotOK != wantOK || (wantOK && gotSum != wantSum) {
			t.Errorf("%q: got (%#x, %v), want (%#x, %v)", s[:min(len(s), 32)], gotSum, gotOK, wantSum, wantOK)
		}
	}
}

func TestTitlePromptDigestFastMatchesGJSON(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	titleTestKey(t)
	cases := [][]byte{
		[]byte(`{}`),
		[]byte(`{"input":null}`),
		[]byte(`{"input":"not-array"}`),
		[]byte(`{"input":[]}`),
		[]byte(`{"input":[{"role":"developer","content":"sys"},{"role":"user","content":"<environment_context>x</environment_context>"},{"role":"user","content":"  hello world \n"}]}`),
		[]byte(`{"input":[{"content":"content-before-role","role":"user"}]}`),
		[]byte(`{"input":[{"role":"assistant","content":"hi"},{"role":"user","content":"late"}]}`),
		[]byte(`{"input":[{"role":"user","content":[{"type":"input_text","text":"part1 "},{"type":"input_text","text":"part2"}]}]}`),
		[]byte(`{"input":[{"role":"user","content":[{"type":"input_text","text":"escaped \"quote\"\nline"}]}]}`),
		[]byte(`{"input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,abc"}]}]}`),
		[]byte(`{"\u0069nput":[{"role":"user","content":"escaped top key"}]}`),
		[]byte(`{"input":[{"role":"user","content":"first"},{"role":"user","content":"second"}],"input":[{"role":"user","content":"dup"}]}`),
		[]byte(`{"input":[123,null,{"role":"user","content":42}]}`),
		imageLinkBody("explain this screenshot", 1),
		imageLinkBody("two images", 2),
		[]byte(`{"input":[{"role":"user","content":"You are a helpful assistant. You will be presented with a user prompt, write a title.\n\nUser prompt:\n  my prompt  "}]}`),
		[]byte(`{"input":[{"role":"user","content":"incomplete`),
	}
	for i, body := range cases {
		for _, title := range []bool{false, true} {
			got := titlePromptDigest(body, title)
			want := titlePromptDigestGJSON(body, title)
			if got != want {
				t.Errorf("case %d (title=%v): got %q, want %q for %s", i, title, got, want, string(body[:min(len(body), 80)]))
			}
		}
	}
}

// A short body's model and thinking rewrites, done in one copy, give
// byte for byte what the two did in turn, for every shape of body.
func TestShortModelAndThinkingOffAsInTurn(t *testing.T) {
	bodies := []string{
		`{"model":"glm","messages":[{"role":"user","content":"hi"}]}`,
		`{"messages":[{"role":"user","content":"hi"}],"model":"glm"}`,
		"{\"model\":\"glm\",\"stream\":true}\n \t",
		`{ "model" : "glm" , "max_tokens": 10 }`,
		`{"model":"g\u006cm","messages":[]}`,
		`{"model":"same","messages":[]}`,
		`{"model":"glm","thinking":{"type":"enabled","budget_tokens":1024}}`,
		`{"model":"glm","messages":[{"role":"user","content":[{"type":"thinking","thinking":"x"}]}]}`,
		`{"model":"glm","model":"other","messages":[]}`,
		`{"model":7,"messages":[]}`,
		`{"messages":[]}`,
		`{"model":"glm","messages":[`,
		`{"model":"glm"}`,
		`[{"model":"glm"}]`,
		`{"metadata":{"model":"inner"},"model":"glm"}`,
	}
	for _, b := range bodies {
		for _, model := range []string{"same", "deepseek-v4-much-longer", `a"b<c>`} {
			want := thinkingOffUnlessAsked(rewriteModel([]byte(b), model))
			got, release := rewriteModelAndThinkingOffHeld([]byte(b), model)
			got = thinkingOffUnlessAsked(got) // as passthrough does after it
			if release != nil {
				release()
			}
			if !bytes.Equal(got, want) {
				t.Errorf("%s to %q:\n got %s\nwant %s", b, model, got, want)
			}
		}
	}
	// and one copy of the body, not two
	body := []byte(`{"model":"glm","messages":[{"role":"user","content":"` + strings.Repeat("x", 8000) + `"}]}`)
	perRun := func(f func()) uint64 {
		var a, b runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&a)
		for range 20 {
			f()
		}
		runtime.ReadMemStats(&b)
		return (b.TotalAlloc - a.TotalAlloc) / 20
	}
	inTurn := perRun(func() { thinkingOffUnlessAsked(rewriteModel(body, "deepseek-v4")) })
	once := perRun(func() {
		if out, _ := rewriteModelAndThinkingOffShort(body, "deepseek-v4"); out == nil {
			t.Fatal("not rewritten")
		}
	})
	if once*2 > uint64(len(body))*3 || once >= inTurn {
		t.Errorf("%d bytes a rewrite of %d (in turn: %d), want one copy", once, len(body), inTurn)
	}
}
