package redact

import "testing"

// A text kept in lower case is known to hold what Mask would find in it as
// it was written: a vendor's key, personal data, the user's words and
// rules, whole words or not; and one that holds none isn't.
func TestHoldsAnyCase(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	o := Options{
		Words: []string{"Nightjar", "Łódź"}, WordsWhole: true,
		Rules: []Rule{{Kind: "ticket", Regex: `PROJ-\d+`}, {Kind: "gw", Prefix: "XK-Live."}, {Kind: "bad", Regex: `(`}, {Kind: "all", Regex: `x*`}},
	}
	holds := HoldsAnyCase(o)
	for _, c := range []struct {
		text string
		want bool
	}{
		{"deploys go out on fridays", false},
		{"prefers tabs over spaces", false},
		{"用户希望所有回答都使用中文并保持简洁", false},
		{"the server listens on port 9090", false},
		{"uses claude-opus-5-6 for reviews", false},
		{"a_very_long_function_name_without_numbers", false},
		{"", false},
		{"the codename is nightjar", true},
		{"the nightjars team reviews", true},
		{"lives in łódź", true},
		{"this is proj-1234", true},
		{"the gateway key is xk-live.abcdefgh", true},
		{"the deploy key is akiaiosfodnn7example", true},
		{"the token is qx7mfp2zkd81vnwe", true},
		{"write to li.ming@qq.com", true},
		{"手机号是 13927594631", true},
		{"the db password is hunter2fish", true},
	} {
		if got := holds(c.text); got != c.want {
			t.Errorf("HoldsAnyCase(%q) = %v", c.text, got)
		}
	}
	// with nothing of the user's: secrets and personal data all the same
	holds = HoldsAnyCase(Options{})
	if holds("the codename is nightjar") || !holds("write to li.ming@qq.com") {
		t.Error("no words: nightjar held, or a mail address not")
	}
	// nothing is remembered: a value found here isn't masked later
	holds("the db password is zebrafinch88")
	if out, n := Mask("zebrafinch88", Options{Secrets: true}); n != 0 {
		t.Errorf("remembered: %q", out)
	}
}
