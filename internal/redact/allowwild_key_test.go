package redact

import (
	"strings"
	"testing"
)

// A Never mask pattern lets a value go as written, never a key inside it:
// "deploy*" for the deploy names the local model finds let the GitHub key
// in deploy.ghp_… go, which with the pattern taken out is masked. A value
// written out in full on the list goes whole, as before, and the pattern
// still lets a value with no key in it go.
func TestAllowWildcardKeepsInnerKeysMasked(t *testing.T) {
	defer Forget()
	const gh = "ghp_Ab12Cd34Ef56Gh78Ij90Kl12Mn34Op56Qr78"
	const sk = "sk-proj-Al1oWq8Wm3Rt6YxN2vLpZk4Hs7Dc"
	const plain = "deploy-prod-7b0pfgcd"
	for _, key := range []string{gh, sk} {
		v := "deploy." + key
		s := "use " + v + " and " + plain + " here"
		f := &fakeModel{values: map[string]string{v: "secret", plain: "secret"}}

		Forget()
		out, _ := Mask(s, Options{Secrets: true, Personal: true, Model: f.find, Allow: []string{"deploy*"}})
		if strings.Contains(out, key) {
			t.Errorf("Never mask deploy* let the key in %q go: %q", v, out)
		}
		if !strings.Contains(out, "use deploy.{{API_KEY_") || !strings.Contains(out, plain) {
			t.Errorf("the pattern's values go as written, the key alone masked: %q", out)
		}

		Forget()
		out, _ = Mask(s, Options{Secrets: true, Personal: true, Model: f.find, Allow: []string{v}})
		if !strings.Contains(out, v) || strings.Contains(out, plain) {
			t.Errorf("a value written out in full on Never mask goes whole: %q", out)
		}
	}

	// a rule of the user's own inside a pattern's value is masked too
	Forget()
	const own = "tkt-9f8e7d6c5b4a"
	v := "deploy." + own
	f := &fakeModel{values: map[string]string{v: "secret"}}
	o := Options{Secrets: true, Personal: true, Model: f.find, Rules: []Rule{{Kind: "ticket", Regex: `tkt-[a-f0-9]{12}`}}, Allow: []string{"deploy*"}}
	if out, _ := Mask("use "+v+" here", o); strings.Contains(out, own) || !strings.Contains(out, "deploy.") {
		t.Errorf("a pattern let a value of the user's own rule go inside its value: %q", out)
	}
}
