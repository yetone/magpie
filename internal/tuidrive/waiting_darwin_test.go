package tuidrive

import "testing"

func TestArgumentsIn(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"the arguments alone", "\x03\x00\x00\x00/usr/bin/security\x00\x00\x00\x00security\x00-s\x00Claude Code-credentials\x00TOKEN=x\x00", "security -s Claude Code-credentials"},
		{"one that is empty", "\x03\x00\x00\x00/bin/x\x00x\x00\x00y\x00HOME=/\x00", "x  y"},
		{"cut short", "\x05\x00\x00\x00/bin/x\x00x\x00y", "x y"},
		{"none", "\x00\x00\x00\x00/bin/x\x00\x00HOME=/\x00", ""},
		{"no path", "\x01\x00\x00\x00", ""},
		{"nothing", "", ""},
	} {
		if got := argumentsIn([]byte(c.in)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
