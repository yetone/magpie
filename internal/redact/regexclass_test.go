package redact

import (
	"strings"
	"testing"
)

// The line EiffelKefka on X (12-21) had masked: a JWT matcher in their
// own redaction code, where every A-Za-z0-9_- inside the brackets went
// out as {{SECRET_…}}, while the lines beside it went as written.
const jwtMatcherLine = ".replace(/eyJ[A-Za-z0-9_-]{8,}\\.[A-Za-z0-9_-]{8,}\\.[A-Za-z0-9_-]*/gu, '[REDACTED_JWT]')"

const redactionCode = "function redact(text) {\n" +
	"  return text\n" +
	"    .replace(/(api[_-]?key|token|secret|password)([\"'\\s:=]+)[A-Za-z0-9._-]{16,}/giu, '$1$2[REDACTED]')\n" +
	"    .replace(/Bearer\\s+[A-Za-z0-9._~+/]+=*/gu, 'Bearer [REDACTED]')\n" +
	"    " + jwtMatcherLine + "\n" +
	"}\n"

// A regexp's character class is no secret, whichever finder took it: the
// local model (the reporter's case), the SECRET rules after a secret's
// name, a tool call's field named for one, or a value known from before.
func TestRegexpClassIsNoSecret(t *testing.T) {
	// the local model calls each class a secret: with brackets, without,
	// and with the quantifier after it
	for _, v := range []string{"A-Za-z0-9_-", "[A-Za-z0-9_-]", "[A-Za-z0-9_-]{8,}", "A-Za-z0-9._-", "A-Za-z0-9._~+/",
		"eyJ[A-Za-z0-9_-]{8,}", "[A-Za-z0-9._-]{16,}", "[A-Za-z0-9._~+/]+=*"} {
		for _, label := range []string{"secret", "account_number"} {
			Forget()
			f := &fakeModel{values: map[string]string{v: label}}
			for _, in := range []string{jwtMatcherLine, redactionCode} {
				if got, n := Mask(in, Options{Secrets: true, Personal: true, Model: f.find}); n != 0 || got != in {
					t.Errorf("model %s on %q: %d masked: %q", label, v, n, got)
				}
			}
		}
	}
	// the local model on a scanner's patterns and an alphabet in code
	for _, v := range []string{"sk-[A-Za-z0-9]{48}", "ghp_[A-Za-z0-9]{36}", `\bAKIA[0-9A-Z]{16}\b`, "xox[baprs]-[0-9a-zA-Z-]{10,48}",
		"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/", "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"} {
		in := "const patterns = [/" + v + "/g];\nconst ALPHABET = '" + v + "';"
		Forget()
		f := &fakeModel{values: map[string]string{v: "secret"}}
		if got, n := Mask(in, Options{Secrets: true, Personal: true, Model: f.find}); n != 0 || got != in {
			t.Errorf("model on %q: %d masked: %q", v, n, got)
		}
	}
	// the SECRET rules after a secret's name, in English and Chinese
	for _, in := range []string{
		"const TOKEN_CHARS = 'A-Za-z0-9_-'",
		"token: A-Za-z0-9_-",
		"secret=a-zA-Z0-9_-",
		`api_key: "A-Za-z0-9+/="`,
		"SESSION_KEY = '0-9a-fA-F'",
		`TOKEN_CLASS = "[\w\d_-]{8,}"`,
		`"key": "A-Z0-9a-z_\-.~+/="`,
		`password_chars = "\p{L}\p{N}_-"`,
		"令牌是 A-Za-z0-9_-",
		"token 是 a-z0-9-_",
		// the patterns of the keys a scanner looks for
		"API_KEY_RE = /sk-[A-Za-z0-9]{48}/",
		"TOKEN_PATTERN = `ghp_[A-Za-z0-9]{36}`",
		`secret_re := regexp.MustCompile("\bAKIA[0-9A-Z]{16}\b")`,
		`token: xox[baprs]-[0-9a-zA-Z-]{10,48}`,
		`SECRET_RE = r"(?i)[a-z0-9]{32}"`,
		`token_re = "[[:alnum:]_-]{20,}"`,
		// an encoding's alphabet written out
		"const TOKEN_CHARS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/'",
		"token_alphabet: ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_",
		`SECRET_ALPHABET = "0123456789abcdef"`,
		`secret_chars = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"`,
		`TOKEN_BASE58 = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"`,
		`token_base32 = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"`,
	} {
		Forget()
		if got, n := Mask(in, Options{Secrets: true, Personal: true}); n != 0 {
			t.Errorf("%q: %d masked: %q", in, n, got)
		}
	}
	// a tool call's field named for a secret (namedSecret)
	Forget()
	body := []byte(`{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"edit","input":{"token_chars":"A-Za-z0-9_-","secret_pattern":"[A-Za-z0-9_-]{8,}","access_token":"z9x8c7v6b5n4m3k2"}}]}]}`)
	out, n := MaskJSON(body, Options{Secrets: true, Personal: true})
	if n != 1 || !strings.Contains(string(out), `"A-Za-z0-9_-"`) || !strings.Contains(string(out), `"[A-Za-z0-9_-]{8,}"`) ||
		strings.Contains(unmarked(string(out)), "z9x8c7v6b5n4m3k2") {
		t.Errorf("MaskJSON class in tool args: n=%d out=%s", n, out)
	}
	// a class an older magpie masked is known still (redact-sent, the
	// known values): it goes as written in the next request
	Forget()
	t.Cleanup(Forget)
	placeholder("SECRET", "A-Za-z0-9_-")
	if got, n := Mask(jwtMatcherLine, Options{Secrets: true}); n != 0 {
		t.Errorf("known class: %d masked: %q", n, got)
	}
}

// What the user chose is theirs: a word or a rule of theirs that is a
// character class is masked.
func TestRegexpClassTheUserChoseIsMasked(t *testing.T) {
	Forget()
	t.Cleanup(Forget)
	if got, n := Mask(jwtMatcherLine, Options{Secrets: true, Words: []string{"A-Za-z0-9_-"}}); n != 3 || strings.Contains(got, "A-Za-z0-9_-") {
		t.Errorf("the user's word: %d masked: %q", n, got)
	}
	Forget()
	if got, n := Mask("CHARS=A-Za-z0-9_-", Options{Secrets: true, Rules: []Rule{{Kind: "SECRET", Regex: `CHARS=(\S+)`}}}); n != 1 {
		t.Errorf("the user's rule: %d masked: %q", n, got)
	}
}

// Secrets of the same alphabet are masked still: a base64url token with
// - and _, a key with a dash, hex, base64, a JWT, and a token that has a
// class's text in it beside letters and digits of its own.
func TestSecretsShapedLikeAClassAreMasked(t *testing.T) {
	for in, v := range map[string]string{
		`token: "Zx9q-W7mP_2kR4vN8bL1cY6"`:                 "Zx9q-W7mP_2kR4vN8bL1cY6",
		`api_key: "sk-proj-A1b2C3d4E5f6G7h8"`:              "sk-proj-A1b2C3d4E5f6G7h8",
		"secret = 9f2c4e6a8b0d1f3e5a7c9e1b3d5f7a9c":        "9f2c4e6a8b0d1f3e5a7c9e1b3d5f7a9c",
		`password: "dGhpc2lzYXNlY3JldA=="`:                 "dGhpc2lzYXNlY3JldA==",
		"token=A-Za-z0-9_-x7Kq":                            "A-Za-z0-9_-x7Kq",
		"token=a-b3-9X_-Qz7":                               "a-b3-9X_-Qz7",
		"Authorization: Bearer A-Z0-9.eyJ0eXAi.a-z_Kq81Lm": "A-Z0-9.eyJ0eXAi.a-z_Kq81Lm",
		"令牌是 x-Z9a-Q3_-b7Kd":                               "x-Z9a-Q3_-b7Kd",
	} {
		Forget()
		if got, n := Mask(in, Options{Secrets: true}); n == 0 || strings.Contains(unmarked(got), v) {
			t.Errorf("%q should stay masked: n=%d got=%q", in, n, got)
		}
	}
	// a key beside the pattern that finds it, on a line or in a sentence
	for in, v := range map[string]string{
		"const SECRET = 'Zx9q-W7mP_2kR4vN8bL1cY6'; const RE = /sk-[A-Za-z0-9]{48}/": "Zx9q-W7mP_2kR4vN8bL1cY6",
		`api_key = "sk-proj-A1b2C3d4E5f6G7h8" # matches sk-[A-Za-z0-9-]{20,}`:       "sk-proj-A1b2C3d4E5f6G7h8",
		"password = abcdefZx9qW7mP2kR4":                                             "abcdefZx9qW7mP2kR4",
	} {
		Forget()
		if got, n := Mask(in, Options{Secrets: true}); n == 0 || strings.Contains(unmarked(got), v) {
			t.Errorf("%q should stay masked: n=%d got=%q", in, n, got)
		}
	}
	for _, v := range []string{"Zx9qW7mP2kR4vN8 matches [A-Za-z0-9]{15}", "Zx9q[W7mP]2kR4vN8bL1cY6", "abcdefZx9qW7mP2kR4"} {
		Forget()
		f := &fakeModel{values: map[string]string{v: "secret"}}
		if got, n := Mask("the key is "+v+" for prod", Options{Secrets: true, Model: f.find}); n != 1 || strings.Contains(got, v) {
			t.Errorf("model secret %q: n=%d got=%q", v, n, got)
		}
	}
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	Forget()
	if got, n := Mask("const t = '"+jwt+"' // "+jwtMatcherLine, Options{Secrets: true}); n != 1 || strings.Contains(got, jwt) || !strings.Contains(got, jwtMatcherLine) {
		t.Errorf("a JWT beside its matcher: n=%d got=%q", n, got)
	}
	// the model's secret with dashes and underscores
	for _, v := range []string{"a-Zb9-xY7_q3Lm-Pp", "Zx9q-W7mP_2kR4vN8bL1cY6"} {
		Forget()
		f := &fakeModel{values: map[string]string{v: "secret"}}
		if got, n := Mask("the key is "+v+" for prod", Options{Secrets: true, Model: f.find}); n != 1 || strings.Contains(got, v) {
			t.Errorf("model secret %q: n=%d got=%q", v, n, got)
		}
	}
	Forget()
}

func TestCharClassValue(t *testing.T) {
	for _, v := range []string{
		"A-Za-z0-9_-", "[A-Za-z0-9_-]", "[A-Za-z0-9_-]{8,}", "[^A-Za-z0-9_-]+", "a-zA-Z0-9", "A-Za-z0-9+/=",
		"0-9a-fA-F", `[\w\d_-]`, `\p{L}\p{N}_-`, "A-Z_a-z0-9-", "A-Za-z0-9._~+/", "[a-z0-9]{2,4}",
		"[a-zA-Z0-9+/=]", "[a-zA-Z0-9+/=]{16,}", `[\w-]{8,}`, `[\w.-]+`, "[[:alnum:]_-]+", "^[A-Za-z0-9_-]+$",
		"sk-[A-Za-z0-9]{48}", "ghp_[A-Za-z0-9]{36}", `\bAKIA[0-9A-Z]{16}\b`, "xox[baprs]-[0-9a-zA-Z-]{10,48}", "(?i)[a-z0-9]{32}",
		"eyJ[A-Za-z0-9_-]{8,}\\.[A-Za-z0-9_-]{8,}\\.[A-Za-z0-9_-]*",
		"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/",
		"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_=",
		"0123456789abcdef", "0123456789ABCDEF", "0123456789ABCDEFGHJKMNPQRSTVWXYZ", "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567",
		"123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz", "abcdefghijklmnopqrstuvwxyz0123456789",
	} {
		if !charClassValue(v) {
			t.Errorf("charClassValue(%q) = false, want true", v)
		}
	}
	for _, v := range []string{
		"", "a-z", "0-9", "0-9-1-5", "1-5,7-9", "A-Za-z0-9_-x7Kq", "Zx9q-W7mP_2kR4vN8bL1cY6", "sk-proj-A1b2C3d4",
		"z-a0-9", "Z-a0-9", "a-Z0-9", "0-Z", "9f2c4e6a8b0d", "a-z A-Z and 0-9", "A-Z{8,x}", `\x41-Z`, "A-Za-z0-9\n",
		// a key's characters beside a class: a bracket with no range, a
		// class with no quantifier, a sentence, a word in a class
		"Zx9q[W7mP]2kR4vN8bL1cY6", "Zx9qW7mP2kR4[a-z]", "Zx9qW7mP2kR4vN8 matches [A-Za-z0-9]{15}", "Zx9q[a-z]{3", "sk-[A-Za-z0-9{48}",
		// letters and digits in no order, or too few in order
		"dGhpc2lzYXNlY3JldA==", "abcdef123456", "abcdefZx9qW7mP2kR4", "0123456789abcdef9f2c", "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789abcdefx",
		"3456789ABCDEFGHJ", "abcdefghijklmnop", "abcdefgh12345678", "0123456789abcdefgh", "BCDEFGHIJKLMNOPQ", "ABCDEFGHIJKLMNOPQRSTUVWXYZ!",
	} {
		if charClassValue(v) {
			t.Errorf("charClassValue(%q) = true, want false", v)
		}
	}
}
