package redact

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// Gmail's app passwords and QQ Mail's and 163's codes for SMTP are sixteen
// small letters, and a key drawn from letters and digits has no digit now and
// then. Each of these went to the vendor as written.
func TestKeysOfLettersOnly(t *testing.T) {
	values := []string{
		"kqzjwxvbnrtplhgd", "kemubcrdlsbqgbcn", "sjqpkxojtcdqnfyk", "epnbvcyrszkkwltp", // sixteen small ones
		"SZOCCIPWVCBXWJUS", "RNYKOSOLJHZFWYHC", // in capitals
		"RCsTyQwbDwkNhFdnXsiVpz", "oQoaFLlqsajAIxNKuiSGNP", "hvMdgaKjIgxNbenNyjOqwM", // a token's
		"vVqESkHbnHxjS", "IbWHtPfSqHxkw", // thirteen: a password's
	}
	for _, form := range []string{
		"SMTP_PASS=%", "SMTP_PASSWORD=%\nX=1", "EMAIL_HOST_PASSWORD = \"%\"", "MAIL_PASSWORD='%'",
		`{"password": "%"}`, "password: %", `auth: { user: "a", pass: "%" }`, "spring.mail.password=%",
		"my password is %", "app password: %", "the app password % works", "密码：%", "授权码：%", "smtp://me:%@smtp.example.com:465",
		"API_KEY=%", `{"apiKey": "%"}`, `{"token":"%"}`, "SECRET_KEY=%", "client_secret: %", "DB_PASS=%",
		"Authorization: Bearer %", `-H "Authorization: Bearer %"`, "x-api-key: %",
		"tool --password %", "tool --token %", "mysql -u root -p% db", "curl -u me:% https://example.com",
		"| name | value |\n| --- | --- |\n| password | % |", "<password>%</password>",
	} {
		for _, v := range values {
			if len(v) < 16 && (strings.Contains(form, "Bearer") || strings.Contains(form, "授权码")) {
				continue // a token and a code are no shorter than sixteen
			}
			Forget()
			s := strings.ReplaceAll(form, "%", v)
			if out, _ := Mask(s, Options{Secrets: true, Route: "t"}); strings.Contains(out, v) || !strings.Contains(out, "{{") {
				t.Errorf("%q went as %q", s, out)
			}
		}
	}
}

// A vendor's own key, with no name before it.
func TestVendorKeysOfLettersOnly(t *testing.T) {
	for _, head := range []string{"sk-", "fw_", "m0-"} {
		for _, v := range []string{"RCsTyQwbDwkNhFdnXsiVpzKu", "oQoaFLlqsajAIxNKuiSGNPwx"} {
			Forget()
			if out, _ := Mask("use "+head+v+" here", Options{Secrets: true, Route: "t"}); strings.Contains(out, v) {
				t.Errorf("went as %q", out)
			}
		}
	}
}

// Google shows an app password in four groups of four, and its page is copied
// with no-break spaces between them.
func TestAppPasswordInItsGroups(t *testing.T) {
	for _, form := range []string{
		"SMTP_PASS=\"%\"", "EMAIL_HOST_PASSWORD = '%'", "GMAIL_APP_PASSWORD=%\nX=1", "GMAIL_PASS2=%", "SMTP_PASSWORD_PROD=%", "smtp_pass_mail_2: %", `{"pass":"%"}`,
		"My gmail app password is %, set it up", "app password: % please use it", "App password:\n%\n",
		"gmail 应用专用密码 % 帮我配一下", "授权码：%", "密码是 %",
	} {
		for _, v := range []string{"kqzj wxvb nrtp lhgd", "kemu bcrd lsbq gbcn", "epnb\u00a0vcyr\u00a0szkk\u00a0wltp"} {
			Forget()
			s := strings.ReplaceAll(form, "%", v)
			out, _ := Mask(s, Options{Secrets: true, Route: "t"})
			for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ' ' || r == '\u00a0' }) {
				if strings.Contains(out, part) {
					t.Errorf("%q went as %q", s, out)
					break
				}
			}
			if back := Restore(out, false); back != s {
				t.Errorf("%q came back as %q", s, back)
			}
		}
	}
	for _, s := range []string{
		"password: this must have been", "the password must have been sent over", "pass: each test that runs",
		"password: kqzj wxvb nrtp lhgdmq", "passkey: kqzjwxvb nrtp lhgd", "see kqzj wxvb nrtp lhgd",
	} {
		Forget()
		if out, _ := Mask(s, Options{Secrets: true, Route: "t"}); out != s {
			t.Errorf("%q went as %q", s, out)
		}
	}
}

// Words, names put together of words, pinyin, and rows and repeats of letters
// stay as they are under a name of a secret.
func TestWordsAreNoKeys(t *testing.T) {
	for _, v := range []string{
		"someVeryLongIdentifierName", "internationalization", "uncharacteristically", "getElementsByClassName",
		"TestMCPProxy", "application_default_credentials", "your_api_key_here", "REPLACE_WITH_YOUR_TOKEN", "changemechangeme",
		"correcthorsebatterystaple", "ApplicationController", "sharedPreferences", "process.env.SMTP_PASSWORD", "XMLHttpRequest",
		"abcdefghijklmnop", "ABCDEFGHIJKLMNOPQRSTUVWXYZ", "xxxxxxxxxxxxxxxxxxxx", "XXXXXXXXXXXXXXXX", "abababababababababab", "asdfghasdfghasdfghasdfgh", "qwertyqwertyqwertyqwerty",
		"zhongguorenminyinhang", "woaibeijingtiananmen", "nihaoshijiezaijian", "chongqingshuangliujichang",
	} {
		if drawnLetters(v) {
			t.Errorf("%s is taken for drawn letters", v)
		}
		for _, form := range []string{"token = %", "api_key: %", "password = %", "tool --token %"} {
			Forget()
			s := strings.ReplaceAll(form, "%", v)
			if out, _ := Mask(s, Options{Secrets: true, Route: "t"}); out != s && !strings.Contains(form, "password") {
				t.Errorf("%q went as %q", s, out)
			}
		}
	}
	for _, v := range []string{"", "kqzjwxvb", "kqzjwxvbnrt", "kqzj wxvb nrtp lhgd", "kqzj.wxvb.nrtp.lhgd", "k-q-z-j-w-x-v-b-n-r-t-p-l-h-g-d", "jqxzqjzxxjzqqzjx", strings.Repeat("eyJrIjoi/", 1000)} {
		if drawnLetters(v) {
			t.Errorf("%.40q is taken for drawn letters", v)
		}
	}
}

// A value with a sign in it is judged run by run.
func TestScatteredLetters(t *testing.T) {
	for v, want := range map[string]bool{
		"kqzjwxvbnrtplhgd": true, "see.kqzjwxvbnrtplhgd": true, "$kqzjwxvbnrtplhgd": true, "$kqzjwxvbnrtplhgd.length": true,
		"some.long.path.of.names": false, "$applicationPassword": false, "ABCDEFGHIJKLMNOP": false,
	} {
		if got := scattered(v); got != want {
			t.Errorf("%s: %v, want %v", v, got, want)
		}
	}
}

// Of letters that are drawn nearly all are told from words, in any case and at
// any length a key has.
func TestDrawnLettersAreTold(t *testing.T) {
	if len(letterPairs) != 26*26 {
		t.Fatalf("%d pairs", len(letterPairs))
	}
	const small = "abcdefghijklmnopqrstuvwxyz"
	rnd := rand.New(rand.NewPCG(3, 9))
	for _, c := range []struct{ n, atLeast int }{{12, 870}, {16, 950}, {20, 960}, {32, 980}, {64, 990}, {maxDrawn, 990}} {
		for _, from := range []string{small, strings.ToUpper(small), small + strings.ToUpper(small)} {
			told := 0
			for range 1000 {
				b := make([]byte, c.n)
				for i := range b {
					b[i] = from[rnd.IntN(len(from))]
				}
				if drawnLetters(string(b)) {
					told++
				}
			}
			if told < c.atLeast {
				t.Errorf("%d letters of %.3s…: %d of 1000 told, want %d", c.n, from, told, c.atLeast)
			}
			// a text's own run, read from each place in it that a key could start at
			b := make([]byte, maxDrawn+1)
			for i := range b {
				b[i] = from[rnd.IntN(len(from))]
			}
			if drawnLetters(string(b)) {
				t.Errorf("%d letters of %.3s… are taken for a key", len(b), from)
			}
		}
	}
}
