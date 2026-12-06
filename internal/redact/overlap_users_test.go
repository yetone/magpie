package redact

import (
	"strings"
	"testing"
)

// LisonFan's case (#8552): a rule of the user's for their domains, and a
// link whose path is a token. Masked with no rule for the domain, the
// token went as a placeholder; with the rule, the domain did and the
// token went as written, since another finder had it from "cn/" on and
// the first value to start won the overlap whole. The user's rule adds
// to what is masked and never stops another finder from masking.
const (
	lisonDomains = `(?i)\b(?:[a-z0-9-]+\.)*(?:aaa\.com\.cn|bbb\.net|ccc\.com)\b`
	lisonToken   = "2dP9e7S2PYqvJkBIJUPZZKbHk0nDN7oKp5Nn9l6HSrr7uTR3NGboz8Hd1WIzsvud"
	lisonLink    = "https://aaa.com.cn/" + lisonToken + "/"
)

func TestUsersRuleLeavesTheRestMasked(t *testing.T) {
	domain := Rule{Kind: "DOMAIN", Regex: lisonDomains}
	cases := []struct {
		name string
		s    string
		o    Options
		gone []string // values none of which may be left in the masked text
	}{{
		// the local model takes the token in from the domain's last part
		name: "model",
		s:    lisonLink,
		o:    Options{Secrets: true, Personal: true, Rules: []Rule{domain}, Model: (&fakeModel{values: map[string]string{"cn/" + lisonToken: "secret"}}).find},
		gone: []string{"aaa.com.cn", lisonToken},
	}, {
		// a second rule of the user's, for the token, that starts in the
		// domain
		name: "two rules",
		s:    lisonLink,
		o:    Options{Secrets: true, Rules: []Rule{domain, {Kind: "TOKEN", Regex: `\w+/[A-Za-z0-9]{40,}`}}},
		gone: []string{"aaa.com.cn", lisonToken},
	}, {
		// the domain as one of the user's words, not a rule
		name: "word",
		s:    lisonLink,
		o:    Options{Secrets: true, Personal: true, Words: []string{"aaa.com.cn"}, Model: (&fakeModel{values: map[string]string{"cn/" + lisonToken: "secret"}}).find},
		gone: []string{"aaa.com.cn", lisonToken},
	}, {
		// the other way round: magpie's value starts first and the
		// user's runs on past it
		name: "user's runs past",
		s:    "deploy key Zq7Wx9Kp3Lm2Rt8VbN4c.ACME-PROJ-7731 now",
		o: Options{Secrets: true, Rules: []Rule{{Kind: "TICKET", Regex: `ACME-PROJ-\d{4}`}},
			Model: (&fakeModel{values: map[string]string{"Zq7Wx9Kp3Lm2Rt8VbN4c.ACME": "secret"}}).find},
		gone: []string{"Zq7Wx9Kp3Lm2Rt8VbN4c", "PROJ-7731"},
	}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, n := Mask(c.s, c.o)
			for _, v := range c.gone {
				if strings.Contains(out, v) {
					t.Errorf("%q left in %q (%d masked)", v, out, n)
				}
			}
			if back := Restore(out, false); back != c.s {
				t.Errorf("restored %q, want %q", back, c.s)
			}
		})
	}

	// the same in a request's body, as a message's text and as a tool
	// call's arguments
	o := cases[1].o
	for _, body := range [][]byte{
		[]byte(`{"messages":[{"role":"user","content":"打开 ` + lisonLink + ` 看看"}]}`),
		chatWithCall(`{"url":"` + lisonLink + `"}`),
	} {
		out, _ := MaskJSON(body, o)
		for _, v := range []string{"aaa.com.cn", lisonToken} {
			if strings.Contains(string(out), v) {
				t.Errorf("%q left in %s", v, out)
			}
		}
		if back := RestoreJSON(out); string(back) != string(body) {
			t.Errorf("restored %s, want %s", back, body)
		}
	}
}
