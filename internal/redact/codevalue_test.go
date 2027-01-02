package redact

import (
	"strings"
	"testing"
	"time"
)

// A text in quotes that code gives a name with a secret's word in it is masked
// however the code writes it. Only name = "text" and name: "text" were; after
// :=, =>, a type, an index or a comma the password went to the vendor as
// written.
func TestAssignedTextMasked(t *testing.T) {
	for _, form := range []string{
		`password := "%s"`, `password:="%s"`, "password := `%s`", `password := '%s'`, "\tdbPassword\t:=\t\"%s\"", `if password := "%s"; ok {`, `{{ $password := "%s" }}`, `API_KEY ::= "%s"`, `API_KEY ?= '%s'`,
		`'password' => '%s',`, `"password"   => "%s"`, `:password => "%s"`, `password => '%s'`, `['user' => 'root', 'password' => '%s', 'port' => 3306]`, `'密码' => '%s'`,
		`const password: string = "%s"`, `let password: String = "%s".into();`, `let password: &str = "%s";`, `const API_KEY: &'static str = "%s";`, `val password: String = "%s"`, `password: str = "%s"`,
		`password: Optional[str] = "%s"`, `password: str | None = "%s"`, `let password: string | undefined = '%s'`, `var refreshToken: String? = "%s"`, `private password?: string = '%s';`,
		`var password string = "%s"`, `const apiKey string = "%s"`, `DECLARE @password NVARCHAR(50) = '%s'`, `DECLARE @password varchar(max) = '%s'`,
		`char password[] = "%s";`, `static char password[64] = "%s";`,
		`config["password"] = "%s"`, `$cfg['Servers'][$i]['password'] = '%s';`, `ENV["DB_PASSWORD"] = "%s"`, `cfg["password"] := "%s"`,
		`if password == "%s" {`, `if (req.body.password === '%s')`, `password != "%s"`, `password !== "%s"`,
		`password ||= "%s"`, `password ??= "%s"`, `process.env.DB_PASSWORD || "%s"`, `process.env.DB_PASSWORD ?? '%s'`, `env("DB_PASSWORD") ?? "%s"`, `getenv('DB_PASSWORD') ?: '%s'`, `password ?: "%s"`,
		`define('DB_PASSWORD', '%s');`, `define( 'DB_PASSWORD', '%s' );`, `os.getenv("DB_PASSWORD", "%s")`, `cfg.Set("password", "%s")`, `localStorage.setItem("api_key","%s")`,
	} {
		for _, pw := range []string{"hunter2pass9", "k9#mPq2v17"} {
			for _, esc := range []string{"", `\`, `\\\`} { // code in a string, and in a string in that
				Forget() // a value masked once is masked after any label
				in := strings.NewReplacer(`'static`, `'static`, `"`, esc+`"`, `'`, esc+`'`, "`", esc+"`").Replace(form)
				in = "x\n" + strings.Replace(in, "%s", pw, 1) + "\ny"
				if got := markedIn(in); len(got) != 1 || got[0] != pw {
					t.Errorf("%q: found %q, want %q", in, got, pw)
				}
				if esc != "" {
					continue
				}
				Forget()
				if raw, n := MaskJSON([]byte(`{"messages":[{"role":"user","content":`+quoteJSON(in)+`}]}`), Options{Secrets: true}); n != 1 || strings.Contains(string(raw), pw) {
					t.Errorf("%q in JSON: %d masked in %s", in, n, raw)
				}
			}
		}
	}
	// two on a line are each their own, and a quote in the value isn't its end
	Forget()
	if got := strings.Join(markedIn(`['password' => 'k9mPq2v17', 'api_key' => 'k3Xq9vB2mZ7r']`), "|"); got != "k9mPq2v17|k3Xq9vB2mZ7r" {
		t.Errorf("two on a line: found %q", got)
	}
	Forget()
	if got := strings.Join(markedIn(`password := "k9mPq2v17\"Zt4" + x`), "|"); got != `k9mPq2v17\"Zt4` {
		t.Errorf("with a quote in it: found %q", got)
	}
	// a text cut off, and a string with the code in it that is
	for _, in := range []string{`password := "k9mPq2v17`, `{"cmd":"password := \"k9mPq2v17"}`, `{"cmd":"password := \"k9mPq2v17","x":"\""}`} {
		Forget()
		if got := strings.Join(markedIn(in), "|"); got != "k9mPq2v17" {
			t.Errorf("%q: found %q", in, got)
		}
	}
}

// What is judged is what the rules find after an equals sign: a value that is
// no secret there is none in the other forms either.
func TestAssignedTextJudgedAsAfterEquals(t *testing.T) {
	for _, name := range []string{"password", "db_password", "token", "secretKey", "sort_key", "public_key", "MINIO_CREDENTIALS_FILE", "keyboard", "user"} {
		for _, v := range []string{"hunter2pass9", "password", "Bearer", "${DB_PASS1}", "<password1>", "********", "testdata/s3.json", "/run/secrets/db1", "abc12", "getPassword2", "created_at_2024", "v1.2.3", "ab1", "a1", "hunter2 pass9", "see the 2nd page of the docs", "correct horse battery 9", "must be 8 chars", "密码hunter2pass", "пароль12", "k9\x7fmPq2v17", strings.Repeat("k9mPq2v1", 60)} {
			Forget()
			want := strings.Join(markedIn(name+` = "`+v+`"`), "|")
			for _, form := range []string{`%n := "%v"`, `"%n" => "%v"`, `%n: string = "%v"`, `c["%n"] = "%v"`, `%n == "%v"`, `f("%n", "%v")`} {
				Forget()
				in := strings.NewReplacer("%n", name, "%v", v).Replace(form)
				if got := strings.Join(markedIn(in), "|"); got != want {
					t.Errorf("%q: found %q, after an equals sign %q", in, got, want)
				}
			}
		}
	}
}

// Code after a name is no value, nor is a text that belongs to another name.
func TestAssignedCodeLeft(t *testing.T) {
	for _, in := range []string{
		`password := getPassword()`, `token := r.Header.Get("X-Token2-Name")`, `password := cfg.Passwords["db1primary"]`, `password := prefix1 + suffix2`, `API_KEY := $(shell cat key2.txt)`,
		`password := "`, `password := "k9mPq2v17 is the one in the docs"`, "password := \"hunter2pass9\n\"", `password := ""`,
		`password, user := "first1name", x`, `user := "hunter2pass9"`, `user => "hunter2pass9", password => $p`, `passwords[i], name := "first1name", 2`,
		`["password", "first1name"]`, `{"password", "first1name", 2}`, "the names (`SECRET_A`, `first1name`) are left", `f(password, "first1name")`, `f(password("x"), "first1name")`,
		`tokenizer_pre == "llama-v3"`, `tokenizer?: "claude-v3"`, `password?: "first1name" | "last1name"`, `config["user"] = "hunter2pass9"`, `passwords["user"] = "hunter2pass9"`,
		`password + "first1name"`, `password > "first1name"`, `password <= "first1name"`, `password ? "first1name" : "last1name"`, `password && "first1name"`, `the password, "first1name"`,
		`var password hash = "first1name"`,
	} {
		Forget()
		if got := markedIn(in); len(got) != 0 {
			t.Errorf("%q: found %q", in, got)
		}
	}
}

// A long text of nothing but such code is read in a time that grows with it.
func TestAssignedTextLong(t *testing.T) {
	for _, line := range []string{"password := \"hunter2pass9\"\n", `password=>`, `password := "`, `("password",`, `]="`, `password:a[= "`, "\\\"=\\\\\""} {
		s := strings.Repeat(line, longText/len(line))
		start := time.Now()
		var words textWords
		words.read(s)
		codeValueSpans(s, &words)
		if took := time.Since(start); took > 20*time.Second {
			t.Errorf("%d bytes of %q took %v", len(s), line, took)
		} else {
			t.Logf("%d bytes of %q: %v", len(s), line, took)
		}
	}
}
