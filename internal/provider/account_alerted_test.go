package provider

import (
	"strings"
	"testing"
)

// A notification can go to an outside service, so a phone number that is an
// account's name isn't in one whole.
func TestShortPhone(t *testing.T) {
	for _, c := range []struct {
		name   string
		others []string
		want   string
	}{
		{"13800138000", nil, "138…00"},
		{" 13800138000 ", nil, "138…00"},
		{"+86 138 0013 8000", nil, "138…00"},
		{"008613800138000", nil, "138…00"},
		{"138-0013-8000", nil, "138…00"},
		{"13800138000 · Team", nil, "138…00 · Team"},
		{"13800138000 (2)", []string{"13800138000"}, "138…00 (2)"},
		{"+1 (415) 555-1234", nil, "141…34"},
		{"+44 20 7946 0958 (2)", nil, "442…58 (2)"},
		{"(415) 555-1234", nil, "415…34"},
		// told apart: by the last digits, else by the first ones
		{"13800138000", []string{"13912345678", "ann", "a@b.c"}, "138…00"},
		{"13800138000", []string{"13800145600"}, "138…000"},
		{"13800138000", []string{"13810138000"}, "1380…00"},
		{"13800138000", []string{"13800138100", "13810138000"}, "1380…000"},
		// the same number, which no digits tell apart
		{"13800138000", []string{"13800138000", "+86 13800138000"}, "138…00"},
		{"13800138000", []string{"+86 13800138000", "13800145600"}, "138…000"},
		// no phone number
		{"ann", nil, "ann"},
		{"", nil, ""},
		{"13800138000@example.com", nil, "13800138000@example.com"},
		{"31****36@qq.com", nil, "31****36@qq.com"},
		{"138****5678", nil, "138****5678"},
		{"100012345678", nil, "100012345678"},
		{"2087654321098765", nil, "2087654321098765"},
		{"user 13800138000", nil, "user 13800138000"},
		{"2026-12-26 10:00", nil, "2026-12-26 10:00"},
	} {
		if got := shortPhone(c.name, c.others); got != c.want {
			t.Errorf("%q beside %q: %q, want %q", c.name, c.others, got, c.want)
		}
	}
	// whichever digit two numbers differ by, they read apart and neither whole
	const a = "13800138000"
	for i := 1; i < len(a); i++ {
		b := a[:i] + string('0'+(a[i]-'0'+1)%10) + a[i+1:]
		x, y := shortPhone(a, []string{b}), shortPhone(b, []string{a})
		if x == y {
			t.Errorf("%s and %s both read %s", a, b, x)
		}
		for _, s := range []string{x, y} {
			if n := len(strings.Replace(s, "…", "", 1)); n >= len(a) || !strings.Contains(s, "…") {
				t.Errorf("%s and %s: %s shows %d digits", a, b, s, n)
			}
		}
	}
}

// Only a phone number that names an account the user gave no name is cut:
// the user's own names, a key's, and what a page shows are as they were.
func TestAccountAlerted(t *testing.T) {
	claudeHome(t)
	writeFile(t, Path(), map[string]any{"providers": []map[string]any{
		{"id": "claude", "accountNames": map[string]string{"13800138000": "13900139000 (work)"}},
		{"id": "acme", "name": "Acme", "chat": "http://127.0.0.1:1/v1", "key": "k"},
	}})
	Changed()
	if p := lookIn(sharedAll(), "acme"); p == nil || p.Account != nil {
		t.Fatalf("acme: %+v", p)
	}
	for _, c := range []struct{ id, user, want string }{
		{"claude", "13800138000", "13900139000 (work)"},
		{"claude", "13812345678", "138…78"},
		{"plugin:claude", "13812345678", "138…78"},
		{"claude", "ann@example.com", "ann@example.com"},
		{"gone", "13812345678", "138…78"},
		{"acme", "13812345678", "13812345678"}, // a key the user named so
	} {
		if got := AccountAlerted(c.id, c.user); got != c.want {
			t.Errorf("%s of %s: %q, want %q", c.user, c.id, got, c.want)
		}
	}
	if got := AccountShownOf("claude", "13812345678"); got != "13812345678" {
		t.Errorf("shown on a page as %q", got)
	}
}
