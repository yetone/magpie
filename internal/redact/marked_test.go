package redact

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// signedPasswords start with, or hold, what a variable, a template or a
// format starts with, and are none.
var signedPasswords = []string{
	"$k9#mPq2v1", "$Tr0ub4dor!", "$$k9mPq2v1", "$k9-mPq2v1", "$k9.mPq2v17", "$ecret123!", "$1k9mPq2v7!", "$uper-Man99",
	"%Tr0ub4dor", "%k9#mPq2v1", "%%k9mPq2v1", "%24k9%23mPq2v1", "%2Fk9mPq2v1",
	"*Lk2!pQ9x", "*hunter2pass", "**k9mPq2v1", "*k9*mPq2v1",
	"{k9#mPq2v1", "<k9#mPq2v1", "[k9#mPq2v1", "(k9#mPq2v1", "{k9#mPq2v1}", "<Tr0ub4dor!>", "[k9$mPq2v1]",
	"k9$mPq2v1x", "Pa$$word123", "k9#mPq2v1$", "k9$1mPq2v$2", "hunter2$pass", "Xk9%mPq$2v7",
	// a crypt hash is as good as its password to who guesses at it
	"$2b$12$R9h/cIPz0gi.URNNX3kh2OPST9/PgBkqquzi.Ss7KIUgO2t0jWMUW",
	"$6$rounds=5000$usesomesillystri$KqJWpanXZHKq2BOB43TSaYhEWsQ1Lr5QNyPCDH/Tp.6",
	"$1$O3JMY.Tw$AdLnLjQ/5jXF9.MTp3gHv/", "$apr1$Zx8q1v0D$7yW1n9kR3mQpT5bE2cX4j/",
	"$argon2id$v=19$m=65536,t=3,p=4$c29tZXNhbHQxMjM$RdescudvJCsgt3ub+b7dWRWJTmaaJObG",
	"pbkdf2_sha256$260000$k3Jd8Wq1Zx5v$9mQpT5bE2cX4jR7yW1n9kR3mQpT5bE2cX4jR7yW1n9k=",
}

// markedIn is what of s the secret rules find, as text.
func markedIn(s string) []string {
	var out []string
	for _, p := range Places(s, Options{Secrets: true}) {
		out = append(out, s[p.Start:p.End])
	}
	return out
}

// A password that starts with $, %, *, {, < or [, or has a $ in it, is
// masked after its name, all of it and nothing else. Password: $k9#mPq2v1
// went to the vendor as written, since a value was taken for a variable by
// its first character alone, and in a picture k9#mPq2v1$ kept its $.
func TestSignedPasswordMasked(t *testing.T) {
	for _, pw := range signedPasswords {
		for _, form := range []string{
			"Password: %s", "password=%s", "PASSWORD = %s", "DB_PASS=%s", "password:%s", "api_key: '%s'", `token = "%s"`,
			`{"password":"%s"}`, `{\"client_secret\": \"%s\"}`, "Host: 10.0.0.2\nUser: root\nPassword: %s\nPort: 22", "Password: %s Port: 22",
			"The password: %s.", "密码：%s", "密码是 %s，记得改", "パスワード: %s", "비밀번호: %s", "密钥为 %s", "token 是 %s",
		} {
			// a sentence's . is not told from one a hash ends with
			if strings.HasSuffix(form, ".") && strings.HasSuffix(pw, ".") {
				continue
			}
			in := strings.Replace(form, "%s", pw, 1)
			got := markedIn(in)
			want := pw
			if len(got) == 1 && got[0]+"." == pw {
				want = got[0] // the hash's last ., taken for the sentence's
			}
			if len(got) != 1 || got[0] != want {
				t.Errorf("%q: found %q, want %q", in, got, pw)
			}
		}
	}
	// in Markdown, whose stars are not the password's
	for in, want := range map[string]string{
		"password: **k9mPq2v17**":  "k9mPq2v17",
		"**Password: k9$mPq2v1x**": "k9$mPq2v1x",
		"**Token:**$k9#mPq2v1":     "$k9#mPq2v1",
		// in a URL and a form, up to the next field
		"https://x.dev/?token=$k9!mPq2v1&$top=100":        "$k9!mPq2v1",
		"grant=pw&client_secret=%24k9%23mPq2v1&scope=ab2": "%24k9%23mPq2v1",
		"password=$k9&x2=mPq2v1":                          "$k9&x2=mPq2v1",
		"password: `$k9#mPq2v1` 改了":                       "", // a ` is no quote of a value's, as before
	} {
		got := strings.Join(markedIn(in), "|")
		if got != want {
			t.Errorf("%q: found %q, want %q", in, got, want)
		}
	}
}

// What stands for a secret stays readable: a variable, a template, a
// format, a price, stars. Masked, a script or a config the agent reads no
// longer says where its password comes from.
func TestStandInLeft(t *testing.T) {
	for _, v := range []string{
		// shells
		"$HOME", "$DB_PASS_2", "$1", "$1$2", "$@", "$?", "$db_pass2",
		// could be a password: letters, digits and _ and nothing more
		"$Passw0rd123", "$k9mPq2v1", "${DB_PASS}", "${DB_PASS2:-hunter2}", "$(cat ~/.token2)",
		"$(openssl rand -hex 32)", "$HOME/.ssh/id_ed25519", "$HOME/.config/app2/token.json", "$AWS_PROFILE-2", "${A1}${B2}", "${A1}-$B2",
		"`$(cat k2)`", "$TOKEN2,", "$TOKEN2;", "$TOKEN2)",
		// a Makefile, a compose file, GitHub Actions, Terraform
		"$$DB_PASS2", "$$token2", "$$(cat k2)", "$${DB_PASS2}", "$(TOKEN2)", "${{ secrets.TOKEN2 }}", "${var.db_password2}", "$(TOKEN2)$$X2",
		// Swift, SQL, a URL's query
		"$0.password2", "$viewModel.password2", "$store.user2.token", "$TOKEN2&x=1", "%s&user=%s",
		// PowerShell, cmd, PHP, Perl
		"$env:NAME2", "$env:DB_PASSWORD2", "$script:token2", "%USERPROFILE%", "%DB_PASS2%", "%%DB_PASS2%%", "%~dp0key2.txt", "%APPDATA%\\app2",
		"$row['token2']", "$row->token2", "$this->token2", "$config['db2']['pass']", "$request.headers.token2", "$response.data.token2",
		"$.data.token2", "$.items[0].token2", "$[0].token2", "$ref2",
		// Symfony, CMake, Perl, Grafana, i18next, API Gateway, a batch file
		"%app.token2%", "%oauth2.client_secret%", "%env(DB_PASS2)%", "%env(resolve:DB_PASS2)%", "%env(json:file:DB_PASS2)%", "%TOKEN2:~0,8%", "%TOKEN2:a=b%",
		"$ENV{DB_PASS2}", "$ENV{'token2'}", "$__file{/run/secrets/db2}", "$__env{DB_PASS2}", "$t(common.password2)", "$input.params('token2')", "$context.authorizer.claims['token2'].x2",
		// Svelte, TypeScript, C++, PHP: a value in the language's own brackets
		"{$token2}", "[$token2]", "{token2!}", "{session2!.token}", "{user2?.token!}", "{!!token2}", "[&token2]", "[*tokens2]", "[$request->token2]", "[$t2, $u2]",
		// a test's template, a format that goes on, what a URL has encoded
		"%b64[user2:pass]b64%", "%hex[%01-junk]hex%", "%repeat[3998 x z]%",
		"%.*s4-HMAC-SHA256", "%24TOKEN2", "%5BREDACTED2%5D", "%7Bsecret2%7D", "%3Cyour%20token2%3E", "%7B%7Btoken2%7D%7D",
		// templates
		"{{ x2 }}", "{{x2}}", "{{ secrets.DB_PASS2 }}", "{% env 'x2' %}", "{password2}", "{user2.password}", "<password2>", "<your-token-2>", "<YOUR_API_KEY_2>",
		"[redacted2]", "[REDACTED]", "[your token2]", "<%= token2 %>", "{0}", "{token2:?}", "<hidden 12 chars>",
		// formats
		"%s", "%d", "%s%d", "%02x%02x", "%-10s", "%1$s-%2$s", "%[1]s", "%(password2)s", "%{password2}", "%s_token_v2", "%v", "%Y%m%d", "%.2[1]f", "%[2]*.[1]*[3]f", "%[1]d-%[2]s",
		// stars, globs, pointers, aliases
		"****", "********", "***ab12", "****1234", "*", "*.key2", "**/*.pem2", "*v1.Secret2", "*token_2", "*Token",
		// prices
		"$20", "$0.25/1M", "$3.00/$15.00", "$1.50/MTok", "$200K", "$20/mo", "$3-$15",
	} {
		for _, form := range []string{
			"password: %s", "password=%s", "DB_PASS=%s", `token: "%s"`, `api_key = '%s'`, `{"password": "%s"}`, "密码：%s", "token 是 %s", "密钥为 %s",
			"Authorization: Bearer %s", `curl -H "Authorization: Bearer %s" https://x.dev`, "Cookie: %s", "Set-Cookie: sid=%s; Path=/",
			"redis://app:%s@cache:6379", "api_token := %s", "secret => %s",
		} {
			in := strings.Replace(form, "%s", v, 1)
			if strings.HasPrefix(form, "redis") && strings.ContainsAny(v, "/?#\"'<> ") {
				continue // no URL
			}
			if got := markedIn(in); len(got) != 0 {
				t.Errorf("%q: found %q", in, got)
			}
		}
		if in := v; len(markedIn(in)) != 0 {
			t.Errorf("%q alone: found %q", in, markedIn(in))
		}
		if v[0] != '`' { // a field's value with other characters is masked, as before
			leftInFields(t, v)
		}
	}
	// a field's text, which has spaces, or no digit
	for _, v := range []string{
		"%.2[1]f miles traveled (%[1]f)", "%[1]d items#%[2]d", "$5 off your 2nd order!", "$20! only today", "%d of %d tokens", "%s's password2", "* required!", "*Required 2FA code",
		"<b>Enter 2 codes & go</b>", "{count, plural, one {# token} other {# tokens}}", "[object Object]", `{"a": 1}`, "$ npm run token2", "%password%", "$t(common.password)",
		"%kernel.secret%", "{auth.password}", "[[password]]", "<password/>", "%{user}@%{host}", "${user}:${pass}\n", "****************",
	} {
		leftInFields(t, v)
	}
	// key alone is code's: a pattern, a path, a message
	for _, v := range []string{"*:user2#*", "{user2}:#{id}", "$.items[?(@.id==2)]", "<leader>w2!", "%d{user2}!"} {
		if out, n := MaskJSON([]byte(toolCall("key", v)), Options{Secrets: true}); n != 0 {
			t.Errorf("key %q: masked in %s", v, out)
		}
	}
}

func toolCall(name, v string) string {
	return fmt.Sprintf(`{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"t","name":"x","input":{%q:%s}}]}]}`, name, quoteJSON(v))
}

// leftInFields fails t when v is masked as a tool call's argument or a
// header of a HAR that is named for a secret, whose value needs no letter
// and digit to be one.
func leftInFields(t *testing.T, v string) {
	t.Helper()
	for _, name := range []string{"password", "api_key", "access_token", "key"} {
		if out, n := MaskJSON([]byte(toolCall(name, v)), Options{Secrets: true}); n != 0 {
			t.Errorf("field %s %q: masked in %s", name, v, out)
		}
	}
	in := `{"log":{"entries":[{"request":{"headers":[{"name": "x-api-key", "value": ` + quoteJSON(v) + `}]}}]}}`
	if got := markedIn(in); len(got) != 0 {
		t.Errorf("%q: found %q", in, got)
	}
}

// Without a secret's name before it nothing is told by a sign: a price, a
// percentage, emphasis, code and a shell's prompt stay as written.
func TestSignsAloneLeft(t *testing.T) {
	for _, in := range []string{
		// casts, and Ruby's #{} in a hash made for a test
		"tokenId = (UInt64)stats.AuthenticationId;", "secret = (uint8_t*)key2;", `password_digest: "$2a$4$#{"x" * 22}#{"y" * 31}"`,
		"https://x.dev/lists?$skiptoken=abc&$top=100", "https://x.dev/cb?a=b&access_token=%5BREDACTED%5D&flag2", "https://x.dev/?token=$TOKEN2&n2=$k9#m",
		"it costs $20 and 50% less, *bold2* and **k9mPq2v17**", "$k9#mPq2v1", "x = $k9#mPq2v1", "user: $k9#mPq2v1", "total: $1,299.00",
		"$ npm install left-pad2", "for (const [k, v] of Object.entries(o2)) $x2 = v", "sort_key: $k9mPq2v1#", "a[%d2] = *p2 + {b2}",
		"max_tokens: $20", "The token costs: $5a", "tokens used: 50%", "token: *", "passwords: {", "secret: <", "password: %",
		"key: $k9#mPq2v1", // key alone is code's: a longer value only, as before
		"type Token = {id2: string}", "token: [a2, b2, c2]", "tokens = {k1: v1, k2: v2}", "credentials: {user1, user2}",
	} {
		if got := markedIn(in); len(got) != 0 {
			t.Errorf("%q: found %q", in, got)
		}
	}
}

// A value is masked the same wherever it goes, a tool call's arguments, a
// tool's result, a header, a URL, a HAR, and the reply that names it reads
// as written again, its $ and % too: nothing in it is taken for a pattern's
// group or a format's verb.
func TestSignedPasswordRoundTrip(t *testing.T) {
	pws := append([]string{"$1k9mPq2v7#${1}$&", "%s%d%v%!#k9x", "k9$0\\1$`$'#", "%24%25#k9mPq$"}, signedPasswords...)
	for i, pw := range pws {
		q, _ := json.Marshal(pw)
		text, _ := json.Marshal("ssh card\nPassword: " + pw + "\nPort: 22")
		if strings.ContainsAny(pw, "\\`'&") {
			text = []byte(`"no text"`) // a \, a ' and a ` end a value written in text, as before
		}
		body := fmt.Sprintf(`{"messages":[{"role":"user","content":%s},{"role":"assistant","content":[{"type":"tool_use","id":"t%d","name":"login","input":{"user":"root","password":%s}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t%d","content":%s}]}]}`, text, i, q, i, text)
		out, n := MaskJSON([]byte(body), Options{Secrets: true})
		if n == 0 || strings.Contains(string(out), strings.Trim(string(q), `"`)) {
			t.Errorf("%q: %d masked in %s", pw, n, out)
			continue
		}
		var before, after any
		if json.Unmarshal([]byte(body), &before) != nil || json.Unmarshal(RestoreJSON(out), &after) != nil || fmt.Sprint(before) != fmt.Sprint(after) {
			t.Errorf("%q: %s came back as %s", pw, body, RestoreJSON(out))
		}
		ph := placeholderRe.FindString(string(out))
		if ph == "" {
			t.Errorf("%q: no placeholder in %s", pw, out)
			continue
		}
		reply := "run: sshpass -p '" + ph + "' ssh root@h # " + ph + " 100% $1"
		want := strings.ReplaceAll(reply, ph, pw)
		if got := Restore(reply, false); got != want {
			t.Errorf("%q: %q came back as %q", pw, reply, got)
		}
		// streamed, with the placeholder cut across events
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "text/event-stream")
		w := NewWriter(rec)
		at := strings.Index(reply, ph) + 5
		for _, part := range []string{reply[:at], reply[at : at+9], reply[at+9:]} {
			p, _ := json.Marshal(part)
			fmt.Fprintf(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":%s}}\n\n", p)
		}
		w.Finish()
		streamed := ""
		for _, l := range strings.Split(rec.Body.String(), "\n") {
			var ev struct{ Delta struct{ Text string } }
			if d, ok := strings.CutPrefix(l, "data: "); ok && json.Unmarshal([]byte(d), &ev) == nil {
				streamed += ev.Delta.Text
			}
		}
		if streamed != want {
			t.Errorf("%q: streamed, %q came back as %q", pw, reply, streamed)
		}
	}
	for _, pw := range []string{"$k9#mPq2v1", "%Tr0ub4dor", "*Lk2!pQ9x"} {
		for _, form := range []string{
			"Authorization: Bearer %s", "Cookie: sid=%s", "Set-Cookie: sid=%s; Path=/", `{"name": "authorization", "value": "%s"}`,
		} {
			in := strings.Replace(form, "%s", pw, 1)
			if strings.HasPrefix(in, "{") {
				in = `{"log":{"entries":[{"request":{"headers":[` + in + `]}}]}}`
			}
			if got := strings.Join(markedIn(in), "|"); !strings.Contains(got, pw) {
				t.Errorf("%q: found %q", in, got)
			}
		}
	}
	for _, pw := range []string{"$k9mPq2v1!", "%Tr0ub4dor", "*Lk2!pQ9x", "%24k9%23mPq2v1"} {
		in := "postgres://app:" + pw + "@db.acme-corp.cn:5432/x"
		if got := markedIn(in); len(got) != 1 || got[0] != pw {
			t.Errorf("%q: found %q", in, got)
		}
	}
}

// TestSignedPasswordLongInput: every request takes this path, so a long run
// of labels or of signs is read through a few times at most, and not again
// from each of them. token={token={… of 1 MB took 45s when each looked for
// the end of its line over the whole of the rest; read once it takes some
// hundredths of a second. Under -race that is some fifty times slower, and
// 2 MB took 18 to 21 of the 20 seconds (#11324), so 512 KB is read there.
func TestSignedPasswordLongInput(t *testing.T) {
	size := 1 << 21
	if raceOn {
		size = 1 << 19
	}
	fields := func(v string) string { return rep("token="+rep(v, 500)+" ", size) }
	for name, s := range map[string]string{
		"token={ in one run":   rep("token={", size),
		"token=$a& in one run": rep("token=$a&", size),
		"signs in one run":     "token=" + rep("$", size),
		"fields of {":          fields("{"),
		"fields of ${":         fields("${"),
		"fields of $":          fields("$"),
		"fields of %":          fields("%"),
		"fields of <a":         fields("<a"),
		"fields closed":        rep("token="+rep("{", 250)+rep("}", 250)+"1 ", size),
	} {
		Forget()
		start := time.Now()
		Mask(s, Options{Secrets: true})
		if d := time.Since(start); d > 20*time.Second {
			t.Errorf("%s: %d bytes took %v", name, len(s), d)
		}
	}
	Forget()
}
