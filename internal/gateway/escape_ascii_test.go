package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A conversation in Chinese sent as \uXXXX escapes can't spell a type word
// with them, so the image and tool-pairing checks read it as written; an
// escape of an ASCII character still sends them the long way.
func TestMayEscapeASCII(t *testing.T) {
	for _, c := range []struct {
		in   string
		want bool
	}{
		{`{"text":"plain"}`, false},
		{`{"text":"\u4f60\u597d\uff0c\u4e16\u754c"}`, false},
		{`{"text":"\u001b[31mred\u001b[0m"}`, false}, // a terminal's colours
		{`{"text":"\ud83d\ude00"}`, false},
		{`{"type":"\u0069mage"}`, true},
		{`{"type":"tool\u005Fuse"}`, true},
		{`{"text":"\u4f60","type":"tool\u005fresult"}`, true},
		{`{"text":"C:\\u0041"}`, true}, // an escaped backslash: errs toward yes
		{`{"text":"\u00`, true},        // cut: can't tell
		{`{"text":"\u007f"}`, true},
	} {
		if got := mayEscapeASCII([]byte(c.in)); got != c.want {
			t.Errorf("mayEscapeASCII(%s) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestEscapedChineseStillFindsItsImage(t *testing.T) {
	zh := strings.Repeat(`\u4f60\u597d`, 50)
	with := []byte(`{"messages":[{"role":"user","content":[{"type":"text","text":"` + zh + `"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}}]}]}`)
	if !anyImageTurn(provider.Anthropic, with, "messages", "content") {
		t.Fatal("an image beside escaped Chinese was missed")
	}
	without := []byte(`{"messages":[{"role":"user","content":[{"type":"text","text":"` + zh + `"}]}]}`)
	if anyImageTurn(provider.Anthropic, without, "messages", "content") {
		t.Fatal("escaped Chinese read as an image")
	}
	escaped := []byte(`{"messages":[{"role":"user","content":[{"type":"text","text":"` + zh + `"},{"type":"\u0069mage","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}}]}]}`)
	if !anyImageTurn(provider.Anthropic, escaped, "messages", "content") {
		t.Fatal("an image whose type is escaped was missed")
	}
}
