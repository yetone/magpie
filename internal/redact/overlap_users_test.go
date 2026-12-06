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

// LisonFan again, after v0.1.5813 (xMopf7RF on X): the Privacy preview
// still showed the domain masked and the token as written, with one hit.
// With no rule the token was masked as a known value, one masked before
// that starts in the domain ("cn/…": the model's, as it read the link in
// another text). With the rule the domain was known too, from the rule's
// earlier hits (a domain of 8 bytes or more, minKnown), and knownSpans
// went on from the end of the first known value it met, so the one
// starting inside it was never found; taking the rule out left the domain
// known, hiding the token still.
func TestKnownValueStartingInsideAnother(t *testing.T) {
	domain := Rule{Kind: "DOMAIN", Regex: lisonDomains}
	for _, c := range []struct{ host, head string }{
		{"aaa.com.cn", "cn/"},
		{"api.bbb.net", "net/"},
	} {
		link := "https://" + c.host + "/" + lisonToken + "/"
		t.Run(c.host, func(t *testing.T) {
			Forget()
			t.Cleanup(Forget)
			// before the rule: the model took the token in from the
			// domain's last part, and it was masked so
			model := (&fakeModel{values: map[string]string{c.head + lisonToken: "secret"}}).find
			if out, _ := Mask("打开 "+link+" 看看", Options{Secrets: true, Personal: true, Model: model}); strings.Contains(out, lisonToken) {
				t.Fatalf("the model's token went as written: %q", out)
			}
			// then the rule, which masked the domain in other text
			if out, _ := Mask("deploy to "+c.host+" today", Options{Secrets: true, Personal: true, Rules: []Rule{domain}}); strings.Contains(out, c.host) {
				t.Fatalf("the rule's domain went as written: %q", out)
			}
			for _, o := range []struct {
				name string
				o    Options
			}{
				{"rule", Options{Secrets: true, Personal: true, Rules: []Rule{domain}}},
				{"no rule", Options{Secrets: true, Personal: true}},
			} {
				var hits []string
				o.o.Seen = func(h Hit) { hits = append(hits, h.Kind) }
				out := Preview(link, o.o)
				if strings.Contains(out, lisonToken) || strings.Contains(out, c.host) {
					t.Errorf("%s: preview %q, hits %v", o.name, out, hits)
				}
				hits = nil
				masked, _ := Mask("see "+link, o.o)
				if strings.Contains(masked, lisonToken) || strings.Contains(masked, c.host) {
					t.Errorf("%s: masked %q, hits %v", o.name, masked, hits)
				}
				if back := Restore(masked, false); back != "see "+link {
					t.Errorf("%s: restored %q", o.name, back)
				}
			}
		})
	}
}

// The reporter's literal link, as the local models read it on mote
// (12-06): Privacy Filter gave the whole link as a secret at 0.823, which
// modelFits let go as a link, so the token went as written with the
// user's rule for the domain and without it. Other spans it gave for the
// same token: from the host on in a sentence, and the token with its
// slash after curl, which modelFits let go as a piece of base64. For the
// .cn link it said private_url, as AstrLink Guard does for every link.
func TestModelLinkKeyMasked(t *testing.T) {
	const domains = `(?i)\b(?:[a-z0-9-]+\.)*(?:aaa\.com|aaa\.com\.cn|bbb\.net|ccc\.com)\b`
	domain := Rule{Kind: "DOMAIN", Regex: domains}
	link := "https://aaa.com/" + lisonToken + "/"
	cases := []struct {
		name, s, span string
		keep          []string // what goes as written
	}{
		{"whole link", link, link, []string{"https://", "/"}},
		{"from the host", "打开 " + link + " 看看", "aaa.com/" + lisonToken + "/", []string{"打开 https://", "/ 看看"}},
		{"token after curl", "curl " + link + " -o out.json", lisonToken + "/", []string{"curl https://", "/ -o out.json"}},
		{"path before it", "https://aaa.com/v1/" + lisonToken + "/", "https://aaa.com/v1/" + lisonToken + "/", []string{"/v1/"}},
		{"cn", lisonLink, lisonLink, []string{"https://"}},
		// a span that runs on past the link, into words
		{"past the link", "curl " + link + " -o out.json", link + " -o out", []string{"curl https://", "/ -o out.json"}},
	}
	label := "secret"
	run := func(c struct {
		name, s, span string
		keep          []string
	}) {
		t.Run(label+" "+c.name, func(t *testing.T) {
			model := (&fakeModel{values: map[string]string{c.span: label}}).find
			for _, rule := range []bool{false, true} {
				Forget()
				o := Options{Secrets: true, Personal: true, Model: model}
				if rule {
					o.Rules = []Rule{domain}
				}
				out := Preview(c.s, o)
				if strings.Contains(out, lisonToken) {
					t.Errorf("rule %v: preview %q", rule, out)
				}
				masked, _ := Mask(c.s, o)
				if strings.Contains(masked, lisonToken) {
					t.Errorf("rule %v: masked %q", rule, masked)
				}
				for _, k := range c.keep {
					if !strings.Contains(masked, k) {
						t.Errorf("rule %v: %q not kept in %q", rule, k, masked)
					}
				}
				if rule == strings.Contains(masked, "aaa.com") {
					t.Errorf("rule %v: domain in %q", rule, masked)
				}
				if back := Restore(masked, false); back != c.s {
					t.Errorf("rule %v: restored %q", rule, back)
				}
			}
		})
	}
	for _, c := range cases {
		run(c)
	}
	// Privacy Filter called the .cn link private_url, and AstrLink Guard
	// calls every link that
	label = "private_url"
	for _, c := range cases {
		run(c)
	}
	Forget()

	// what a link the model takes for a secret has that no key is written
	// as goes as it was
	for _, s := range []string{
		"https://www.cnbc.com/2026/10/23/sk-hynix-third-quarter-profit.html",
		"https://github.com/yetone/magpie/commit/9f13800138000abc9f13800138000abc9f138001",
		"https://github.com/yetone/magpie/blob/main/internal/redact/PaymentClientHandler.go",
		"https://example.com/sessions/550e8400-e29b-41d4-a716-446655440000/view",
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://api.acme.io/v1/requests/req_011CSxkQ9pLmZnBv3Rt8Wq2y",
	} {
		for _, label := range []string{"secret", "private_url"} {
			model := (&fakeModel{values: map[string]string{s: label}}).find
			if out, n := Mask(s, Options{Secrets: true, Model: model}); out != s {
				t.Errorf("%s: %q went as %q (%d masked)", label, s, out, n)
			}
		}
	}
	Forget()
}
