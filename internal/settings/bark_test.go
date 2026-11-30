package settings

import (
	"strings"
	"testing"
)

func TestCheckBark(t *testing.T) {
	for _, c := range []struct {
		server, key, daily string
		ok                 bool
	}{
		{"", "", "", true},
		{"", "AbC123", "21:00", true},
		{"https://bark.example.com/", "k", "9:05", true},
		{"http://192.168.1.5:8080", "k", "", true},
		{"bark.example.com", "k", "", false},
		{"ftp://x.example.com", "k", "", false},
		{"https://user:pw@x.example.com", "k", "", false},
		{"https://x.example.com/?a=1", "k", "", false},
		{"", "https://api.day.app/AbC123", "", false},
		{"", "two words", "", false},
		{"", "k", "25:00", false},
		{"", "k", "evening", false},
	} {
		err := CheckBark(c.server, c.key, c.daily)
		if (err == nil) != c.ok {
			t.Errorf("%+v: %v", c, err)
		}
		if err != nil && c.key != "" && strings.Contains(err.Error(), c.key) && len(c.key) > 3 {
			t.Errorf("the error names the key: %v", err)
		}
	}
	s, k, d := normalBark(" https://bark.example.com/ ", " k ", "9:05")
	if s != "https://bark.example.com" || k != "k" || d != "09:05" {
		t.Errorf("normal: %q %q %q", s, k, d)
	}
}

// Pushover's API token and user key go together, each the 30 letters and
// digits pushover.net gives, and an error names neither (VersunPan on X).
func TestCheckPushover(t *testing.T) {
	const tok, user = "azGDORePK8gMaC0QOYAMyEEuzJnyUi", "uQiRzpo4DXghDmr9QzzfQu27cmVRsG"
	for _, c := range []struct {
		token, user string
		ok          bool
	}{
		{"", "", true},
		{tok, user, true},
		{" " + tok + " ", user, true},
		{tok, "", false},
		{"", user, false},
		{tok, user[:29], false},
		{tok, user + "x", false},
		{tok[:15] + " " + tok[16:], user, false},
		{tok, user[:29] + "-", false},
	} {
		err := CheckPushover(c.token, c.user)
		if (err == nil) != c.ok {
			t.Errorf("%q %q: %v", c.token, c.user, err)
		}
		if err != nil && (strings.Contains(err.Error(), tok[:10]) || strings.Contains(err.Error(), user[:10])) {
			t.Errorf("the error names a key: %v", err)
		}
	}
}
