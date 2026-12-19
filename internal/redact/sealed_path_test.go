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
