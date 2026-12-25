package termsafe

import (
	"strings"
	"testing"
)

func TestTextDropsControls(t *testing.T) {
	for in, want := range map[string]string{
		"plain 中文 ok":                    "plain 中文 ok",
		"a\nb\tc":                        "a\nb\tc",
		"captcha \x1b]52;c;aGk=\x07 now": "captcha ]52;c;aGk= now",
		"\x1b[2J\x1b[Hgone\r":            "[2J[Hgone",
		"c1 \u009b31m csi":               "c1 31m csi",
		"title \x1b]0;pwned\x1b\\ \x7f":  "title ]0;pwned\\ ",
		"nbsp and é stay":                "nbsp and é stay",
		"\x1b[31mred\x1b[0m":             "[31mred[0m",
	} {
		if got := Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFrameKeepsOnlyStyle(t *testing.T) {
	in := "\x1b[1;38;2;10;20;30mbold\x1b[0m · \x1b]52;c;aGk=\x07 \x1b[2J \x1b[31 \u009b0m\r\n"
	got := Frame(in)
	want := "\x1b[1;38;2;10;20;30mbold\x1b[0m · ]52;c;aGk= [2J [31 0m\n"
	if got != want {
		t.Fatalf("Frame = %q, want %q", got, want)
	}
	if strings.Count(got, "\x1b") != 2 {
		t.Fatalf("a non-style ESC is left: %q", got)
	}
}

func TestLineIsOneLine(t *testing.T) {
	for in, want := range map[string]string{
		" My  Relay ":                       "My  Relay",
		"Relay\n  chat  https://x.example":  "Relay chat https://x.example",
		"a\tb\r\nc":                         "a b c",
		"\x1b]8;;https://x\x1b\\name\u009b": "]8;;https://x\\name",
		"\x01\x1b":                          "",
	} {
		if got := Line(in); got != want {
			t.Errorf("Line(%q) = %q, want %q", in, got, want)
		}
	}
}
