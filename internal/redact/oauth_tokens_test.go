package redact

import (
	"strings"
	"testing"
)

// Fake credentials in the shapes Google's OAuth 2.0 and AWS IAM Identity
// Center's OIDC (Builder ID, and the Kiro sign-in that uses it) issue,
// written bare as a CLI, an env file or a message prints them. None is a
// credential anyone issued.
const (
	googleAccess  = "ya29.a0AfH6SMBxkQ7vXm3ZpL9wRt2YbN5cHd8sJf6GaE1uVoTi4MxA"
	googleRefresh = "1//0gKq3vXm9ZpL2wRt7YbN4cHd8sJf6GaE1uVoTi5MxA9f3c1b7e"
	ssoAccess     = "aoaAAAAAGlzNLYjpYNy0tqnUlzWCVhrRYtzmTJVMV1hyiiIAQwtSBunBNzdZg"
	ssoRefresh    = "aorAAAAAGmQ4bXp2Lk9vRt3YcN7sHd1fJa5Ge8uWoTi6MxB0yq"
	ssoSecret     = "TESTSECRET0123456789abcdef"
)

// googleDottedAccess is a made-up access token in the shape Google's
// service accounts and federated identities get one in, with a dot inside
// it: ya29.c.<base64url>. None is a credential anyone issued.
var googleDottedAccess = "ya29.c." + strings.Repeat("Qm7xT2vR9pLk4sB8wN3zY6dF1hJa5cEu", 2)

func TestGoogleOAuthTokens(t *testing.T) {
	t.Cleanup(Forget)
	cases := []struct{ name, in, gone string }{
		{"access token bare", "the token is " + googleAccess + " for an hour", googleAccess},
		{"access token pasted", "paste " + googleAccess + " into the form", googleAccess},
		{"access token with a dot bare", "the token is " + googleDottedAccess + " for an hour", googleDottedAccess},
		{"access token with a dot at a sentence's end", "the token is " + googleDottedAccess + ".", googleDottedAccess},
		{"refresh token bare", "saved " + googleRefresh + " for later", googleRefresh},
		{"refresh token in a sentence", "the refresh token " + googleRefresh + " no longer works", googleRefresh},
		{"gcloud auth print-access-token", "$ gcloud auth print-access-token\n" + googleAccess + "\n$ ", googleAccess},
	}
	for _, c := range cases {
		Forget()
		out, n := Mask(c.in, Options{Secrets: true})
		if n == 0 || strings.Contains(unmarked(out), c.gone) {
			t.Errorf("%s: not masked (%d): %q", c.name, n, out)
		}
	}
	out, _ := Mask("token "+googleAccess, Options{Secrets: true})
	if !strings.Contains(out, "{{TOKEN_") {
		t.Errorf("an access token is not a TOKEN: %q", out)
	}
	out, _ = Mask("the token is "+googleDottedAccess+".", Options{Secrets: true})
	if strings.Contains(unmarked(out), googleDottedAccess) || !strings.HasSuffix(unmarked(out), ".") {
		t.Errorf("a dotted access token at a sentence's end: %q", out)
	}
}

func TestAWSSSOTokens(t *testing.T) {
	t.Cleanup(Forget)
	cases := []struct{ name, in, gone string }{
		{"access token bare", "sign-in printed " + ssoAccess + " and exited", ssoAccess},
		{"refresh token bare", "the cache holds " + ssoRefresh + ".", ssoRefresh},
		{"token pasted", "paste " + ssoAccess + " into the tool", ssoAccess},
		{"token and client secret", "token " + ssoAccess + ":" + ssoSecret, ssoAccess + ":" + ssoSecret},
		// ~/.aws/sso/cache/<hash>.json as the AWS CLI writes it, read by
		// an agent's tool: a JSON string in a request
		{"sso cache in a tool's result", `{"content":"{\"startUrl\": \"https://d-90670a1b2c.awsapps.com/start\", \"region\": \"us-east-1\", \"accessToken\": \"` + ssoAccess + `\", \"expiresAt\": \"2026-12-19T10:00:00Z\", \"refreshToken\": \"` + ssoRefresh + `\"}"}`, ssoRefresh},
	}
	for _, c := range cases {
		Forget()
		out, n := Mask(c.in, Options{Secrets: true})
		if n == 0 || strings.Contains(unmarked(out), c.gone) {
			t.Errorf("%s: not masked (%d): %q", c.name, n, out)
		}
	}
	out, _ := Mask("token "+ssoAccess, Options{Secrets: true})
	if !strings.Contains(out, "{{TOKEN_") {
		t.Errorf("an SSO access token is not a TOKEN: %q", out)
	}
}

func TestOAuthTokenLookalikesKept(t *testing.T) {
	t.Cleanup(Forget)
	for _, in := range []string{
		"a Google access token begins ya29., a refresh token 1//0",
		"ya29." + strings.Repeat("aB3", 4),
		"ya29.c." + strings.Repeat("aB3", 3),
		"1//0e" + strings.Repeat("aB3", 3),
		"https://cdn.example.com/1//0gH7jK9lM2nP4qR6sT8uV0wX2yZ4aB6cD8eF0gH/assets",
		"v1//0gH7jK9lM2nP4qR6sT8uV0wX2yZ4aB6cD8eF0gH7j",
		"an AWS SSO access token begins aoaAAAA and a refresh token aorAAAA",
		"aoaAAAA" + strings.Repeat("aB3", 8),
		"aorAAAA" + strings.Repeat("aB3", 8),
		"see https://ya29.example.com/docs and the 1//0 in 2026-1//0", // a host, a date's typo
		"base64 of zeros: AAAAAAAAaoaAAAA" + strings.Repeat("A", 48),  // inside a longer run
	} {
		Forget()
		out, n := Mask(in, Options{Secrets: true})
		if n != 0 || out != in {
			t.Errorf("masked a lookalike: %q -> %q", in, out)
		}
	}
}

// A share's management token (groupshare.Token), pasted into a chat, goes
// to no vendor; its head alone, or a share's id, is no secret.
func TestShareManagementTokenMasked(t *testing.T) {
	t.Cleanup(Forget)
	const token = "mgs_abcdefghijkl_gH7jK9lM2nP4qR6sT8uV0wX2yZ4aB6cD8eF0gH-_jKl"
	for _, in := range []string{token, "manage it with " + token + ", please", `{"content":"` + token + `\n"}`} {
		Forget()
		out, n := Mask(in, Options{Secrets: true})
		if n != 1 || strings.Contains(out, "gH7jK9") || !strings.Contains(out, "{{TOKEN_") {
			t.Errorf("not masked (%d): %q", n, out)
		}
	}
	for _, in := range []string{"a token begins mgs_", "mgs_abcdefghijkl_id", "usemagpie.ai/g/abcdefghijkl", "x" + token} {
		Forget()
		if out, n := Mask(in, Options{Secrets: true}); n != 0 || out != in {
			t.Errorf("masked a lookalike: %q -> %q", in, out)
		}
	}
}
