package redact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestWriteJSONEscapedMatchesEncoder(t *testing.T) {
	var allCtrl strings.Builder
	for i := range 0x20 {
		allCtrl.WriteByte(byte(i))
	}
	cases := []string{
		"",
		"plain ascii 123",
		`quote " and backslash \ and slash /`,
		allCtrl.String(),
		"<script>a & b > c</script>",
		"line\u2028sep\u2029para",
		"中文 emoji 🚀",
		"bad utf8 \xff\xfe\x80 end",
		"partial utf8 \xe2\x82 end",
	}
	for _, s := range cases {
		var encBuf bytes.Buffer
		enc := json.NewEncoder(&encBuf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(s); err != nil {
			t.Fatalf("encode %q: %v", s, err)
		}
		want := strings.TrimSuffix(encBuf.String(), "\n")
		want = want[1 : len(want)-1]
		if got := jsonEscape(s); got != want {
			t.Errorf("jsonEscape(%q) = %q, want %q", s, got, want)
		}
	}
}

func TestMaskJSONFastScannerEdgeCases(t *testing.T) {
	secret := "alice@acme-corp.io"
	opts := Options{Personal: true, Words: []string{"mysecretword"}}

	// 1. Duplicate signature key overwritten to empty is NOT sealed.
	dupEmpty := []byte(`{"messages":[{"role":"assistant","content":[{"type":"thinking","signature":"sig123","signature":"","thinking":"contact alice@acme-corp.io"}]}]}`)
	out, n := MaskJSON(dupEmpty, opts)
	if n == 0 || bytes.Contains(out, []byte(secret)) {
		t.Fatalf("overwritten empty signature stayed sealed: n=%d out=%s", n, out)
	}

	// 1b. Distinct thoughtSignature and thought_signature keys do not clobber each other.
	distinctThought := []byte(`{"candidates":[{"content":{"parts":[{"thoughtSignature":"sig123","thought_signature":"","text":"contact alice@acme-corp.io"}]}}]}`)
	out, _ = MaskJSON(distinctThought, opts)
	if !bytes.Contains(out, []byte(secret)) {
		t.Fatalf("empty thought_signature clobbered non-empty thoughtSignature: out=%s", out)
	}

	// 2. Escaped key name "sign\u0061ture" IS recognized as sealed on thinking block.
	escSig := []byte(`{"messages":[{"role":"assistant","content":[{"type":"thinking","sign\u0061ture":"sig123","thinking":"contact alice@acme-corp.io"}]}]}`)
	out, _ = MaskJSON(escSig, opts)
	if !bytes.Contains(out, []byte(secret)) {
		t.Fatalf("escaped signature failed to protect thinking block: out=%s", out)
	}

	// 3. Privacy invariant: tool_use input containing "signature" MUST still be masked.
	toolArg := []byte(`{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"send","input":{"type":"thinking","signature":"sig","note":"alice@acme-corp.io mysecretword"}}]}]}`)
	out, n = MaskJSON(toolArg, opts)
	if n == 0 || bytes.Contains(out, []byte(secret)) || bytes.Contains(out, []byte("mysecretword")) {
		t.Fatalf("tool_use input with signature was not masked: n=%d out=%s", n, out)
	}

	// 4. defs: description is masked, schema/grammar rule name is kept; text as string is NOT a def.
	defsBody := []byte(`{"tools":[{"name":"mysecretword","description":"ask alice@acme-corp.io","input_schema":{"properties":{"mysecretword":{"type":"string"}}}}],"text":"hello mysecretword"}`)
	out, _ = MaskJSON(defsBody, opts)
	if bytes.Contains(out, []byte(secret)) {
		t.Fatalf("tool description was not masked: %s", out)
	}
	if !bytes.Contains(out, []byte(`"name":"mysecretword"`)) {
		t.Fatalf("tool name was unexpectedly masked: %s", out)
	}
	if bytes.Contains(out, []byte(`"text":"hello mysecretword"`)) {
		t.Fatalf("string top-level text was treated as def: %s", out)
	}

	// 5. Malformed JSON falls back to plain Mask.
	bad := []byte(`{"text":"contact alice@acme-corp.io"`)
	out, n = MaskJSON(bad, opts)
	if n == 0 || bytes.Contains(out, []byte(secret)) {
		t.Fatalf("malformed JSON fallback failed: n=%d out=%s", n, out)
	}
}

func TestUnquoteJSONStringMatchesStdlib(t *testing.T) {
	cases := [][]byte{
		[]byte(`""`),
		[]byte(`"plain ascii"`),
		[]byte(`"a\nb\rc\td\be\ff\"g\\h\/i"`),
		[]byte(`"\u0041\u00e9\u4e2d\u0000\u001f"`),
		[]byte(`"\uD83D\uDE80"`),
		[]byte(`"\uD800"`),
		[]byte(`"\uDC00"`),
		[]byte(`"\uD800\uD800\uDC00"`),
		[]byte(`"\uD800x"`),
		[]byte(`"\u123"`),
		[]byte(`"\u123g"`),
		[]byte(`"\'bad"`),
		[]byte(`"\x41"`),
		[]byte("\"raw\nctrl\""),
		[]byte("\"raw\x00ctrl\""),
		[]byte("\"raw\x1fctrl\""),
		[]byte("\"ok \xe4\xb8\xad \xf0\x9f\x9a\x80\""),
		[]byte("\"bad \xff\xfe\x80 \\n end\""),
		[]byte("\"partial \xe2\x82 \\t end\""),
		[]byte(`"trailing\`),
		[]byte(`unquoted`),
	}
	for _, raw := range cases {
		var want string
		wantErr := json.Unmarshal(raw, &want)
		got, gotOK := unquoteJSONString(raw)
		if gotOK != (wantErr == nil) {
			t.Errorf("unquoteJSONString(%q): ok=%v, stdlib err=%v", raw, gotOK, wantErr)
			continue
		}
		if gotOK && got != want {
			t.Errorf("unquoteJSONString(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestSentSpansHeaderMatchesFmt(t *testing.T) {
	opts := []Options{
		{Route: "anthropic/claude", Secrets: true, Personal: true},
		{Route: "quote\"and\nline", Secrets: true, Personal: false, NamesByModel: true, MinScore: 0.725, ModelGeneration: "g2", Kinds: map[string]bool{"EMAIL": true, "PHONE": false, "API_KEY": true}},
		{Route: "", Secrets: false, Personal: true, MinScore: 1e-7, ModelGeneration: "v1\t0"},
	}
	for _, what := range []byte{sentKnown, sentModel} {
		for _, o := range opts {
			var want bytes.Buffer
			fmt.Fprintf(&want, "%d\x00%q\x00%t\x00%t\x00", what, o.Route, o.Secrets, o.Personal)
			if what == sentModel {
				fmt.Fprintf(&want, "%t\x00%t\x00%g\x00%q\x00", o.Model != nil, o.NamesByModel, o.MinScore, o.ModelGeneration)
			}
			kinds := make([]string, 0, len(o.Kinds))
			for k, on := range o.Kinds {
				kinds = append(kinds, fmt.Sprintf("%s=%t", k, on))
			}
			slices.Sort(kinds)
			fmt.Fprintf(&want, "%s\x00", strings.Join(kinds, ","))
			got := appendSentHeader(nil, what, o)
			if !bytes.Equal(got, want.Bytes()) {
				t.Errorf("what=%d opts=%+v:\n got  %q\n want %q", what, o, got, want.Bytes())
			}
		}
	}
}

func BenchmarkRestoreShapes(b *testing.B) {
	mu.Lock()
	oldShapes, oldValues := shapes, values
	shapes = make(map[string]string, 100)
	values = make(map[string]string, 100)
	var sb strings.Builder
	pad := strings.Repeat("The gateway streamed output chunk with ordinary prose and JSON fields. ", 18)
	for i := range 50 {
		k := fmt.Sprintf("sk_fake_key_%04d_xxxxxxxxxxxx", i)
		shapes[k] = "API_KEY"
		values[k] = fmt.Sprintf("sk_real_key_%04d_yyyyyyyyyyyy", i)
		sb.WriteString(pad)
		sb.WriteString(k)
		sb.WriteByte('\n')
	}
	for i := range 50 {
		u := fmt.Sprintf("userfake%02d", i)
		shapes[u] = "USERNAME"
		values[u] = fmt.Sprintf("alice_%02d", i)
	}
	sb.WriteString("Hello Userfake07 and userfake42.\n")
	mu.Unlock()
	b.Cleanup(func() {
		mu.Lock()
		shapes, values = oldShapes, oldValues
		mu.Unlock()
	})
	input := sb.String()
	b.SetBytes(int64(len(input)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		put := map[string]int{}
		mu.RLock()
		out := restoreShapes(input, put)
		mu.RUnlock()
		if len(out) == 0 || put["userfake07"] != 1 || put["sk_fake_key_0000_xxxxxxxxxxxx"] != 1 {
			b.Fatalf("unexpected restore: len=%d put=%v", len(out), put)
		}
	}
}
