package redact

import (
	"bytes"
	"encoding/json"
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
