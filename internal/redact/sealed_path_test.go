package redact

import (
	"strings"
	"testing"
)

// A key spelled like the path of a block the vendor sealed is not that
// block: what it holds is the agent's, masked like anything else, and an
// image in it is read like any other.
func TestKeySpelledLikeASealedPath(t *testing.T) {
	const email = "rina.k@acme-labs.io"
	const seal = `{"type":"thinking","thinking":"reply","signature":"Eqk1"}`
	const part = `{"text":"reply","thought":true,"thoughtSignature":"Cs4B"}`
	history := `"messages":[{"role":"assistant","content":[` + seal + `]}]`
	gemini := `"contents":[{"role":"model","parts":[` + part + `]}]`
	for _, body := range []string{
		`{"messages.0.content.0":"write to ` + email + `",` + history + `}`,
		`{` + history + `,"messages.0.content.0":"write to ` + email + `"}`,
		`{"messages.0.content.0":{"thinking":"write to ` + email + `"},` + history + `}`,
		`{"messages":{"0.content.0":"write to ` + email + `"},"messages.0":{"content":[` + seal + `]}}`,
		`{"contents.0.parts.0":"write to ` + email + `",` + gemini + `}`,
	} {
		out, n := MaskJSON([]byte(body), Options{Personal: true})
		if n != 1 || strings.Contains(string(out), email) {
			t.Errorf("a key spelled like a sealed path kept its value: %s", out)
		}
	}
	img := `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + pngHead + `"}}`
	if imgs := Images([]byte(`{"messages.0.content.0":` + img + `,` + history + `}`)); len(imgs) != 1 {
		t.Errorf("an image under a key spelled like a sealed path: %d found", len(imgs))
	}
	// the sealed block itself still goes as written
	sealed := `{"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"write to ` + email + `","signature":"Eqk1"}]}]}`
	if out, n := MaskJSON([]byte(sealed), Options{Personal: true}); n != 0 || string(out) != sealed {
		t.Errorf("sealed block masked: %s", out)
	}
}

// A block sealed under an empty key seals itself, not the request around
// it.
func TestSealUnderAnEmptyKey(t *testing.T) {
	const email = "rina.k@acme-labs.io"
	const seal = `{"type":"thinking","thinking":"reply","signature":"Eqk1"}`
	for _, body := range []string{
		`{"":` + seal + `,"messages":[{"role":"user","content":"write to ` + email + `"}]}`,
		`{"messages":[{"role":"user","content":"write to ` + email + `"}],"":` + seal + `}`,
	} {
		out, n := MaskJSON([]byte(body), Options{Personal: true})
		if n != 1 || strings.Contains(string(out), email) {
			t.Errorf("a block sealed under an empty key kept the request's words: %s", out)
		}
	}
}

// Of two values under one key each is judged by what it is: the one that
// isn't sealed is masked, the sealed one goes as written.
func TestSealIsOfOneValue(t *testing.T) {
	const email = "rina.k@acme-labs.io"
	const sealed = `{"thoughtSignature":"Cs4B","text":"mail alice@nightjar.io"}`
	for _, body := range []string{
		`{"input":` + sealed + `,"input":"write to ` + email + `"}`,
		`{"system":"write to ` + email + `","system":` + sealed + `}`,
	} {
		out, n := MaskJSON([]byte(body), Options{Personal: true})
		if n != 1 || strings.Contains(string(out), email) {
			t.Errorf("a value beside a sealed one of the same name goes unmasked: %s", out)
		}
		if !strings.Contains(string(out), sealed) {
			t.Errorf("the sealed value was changed: %s", out)
		}
	}
}
