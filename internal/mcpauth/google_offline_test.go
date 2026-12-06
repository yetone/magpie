package mcpauth

import (
	"net/url"
	"testing"
)

// Google's Web OAuth clients issue a refresh token only when the
// authorization request asks for offline access. A repeat sign-in also
// needs consent even when the user already granted the scopes.
func TestAskGoogleForRefreshToken(t *testing.T) {
	for _, c := range []struct {
		name, endpoint, prompt, wantPrompt string
		wantOffline                        bool
	}{
		{
			name:        "Google",
			endpoint:    "https://accounts.google.com/o/oauth2/v2/auth",
			wantPrompt:  "consent",
			wantOffline: true,
		},
		{
			name:        "Google with another prompt",
			endpoint:    "https://accounts.google.com/o/oauth2/v2/auth",
			prompt:      "select_account",
			wantPrompt:  "select_account consent",
			wantOffline: true,
		},
		{
			name:        "Google already asked for consent",
			endpoint:    "https://accounts.google.com/o/oauth2/v2/auth",
			prompt:      "select_account consent",
			wantPrompt:  "select_account consent",
			wantOffline: true,
		},
		{
			name:        "Google prompt none",
			endpoint:    "https://accounts.google.com/o/oauth2/v2/auth",
			prompt:      "none",
			wantPrompt:  "consent",
			wantOffline: true,
		},
		{
			name:        "Google prompt none beside consent",
			endpoint:    "https://accounts.google.com/o/oauth2/v2/auth",
			prompt:      "none consent",
			wantPrompt:  "consent",
			wantOffline: true,
		},
		{
			name:        "Google prompt none beside account selection",
			endpoint:    "https://accounts.google.com/o/oauth2/v2/auth",
			prompt:      "none select_account",
			wantPrompt:  "select_account consent",
			wantOffline: true,
		},
		{
			name:       "another authorization server",
			endpoint:   "https://login.example.com/authorize",
			prompt:     "select_account",
			wantPrompt: "select_account",
		},
		{
			name:       "a Google-looking host",
			endpoint:   "https://accounts.google.com.example.test/authorize",
			prompt:     "select_account",
			wantPrompt: "select_account",
		},
		{
			name:       "Google over HTTP",
			endpoint:   "http://accounts.google.com/authorize",
			prompt:     "select_account",
			wantPrompt: "select_account",
		},
		{
			name:       "no prompt",
			endpoint:   "https://login.example.com/authorize",
			wantPrompt: "",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			endpoint, err := url.Parse(c.endpoint)
			if err != nil {
				t.Fatal(err)
			}
			q := url.Values{}
			if c.prompt != "" {
				q.Set("prompt", c.prompt)
			}
			askGoogleForRefreshToken(q, endpoint)
			if got := q.Get("access_type"); (got == "offline") != c.wantOffline {
				t.Fatalf("access_type = %q", got)
			}
			if got := q.Get("prompt"); got != c.wantPrompt {
				t.Fatalf("prompt = %q, want %q", got, c.wantPrompt)
			}
		})
	}
}
