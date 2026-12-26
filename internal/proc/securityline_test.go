package proc

import (
	"strings"
	"testing"
)

// SecurityLine puts every byte security's reader would take apart behind a
// backslash, and gives up (ok false) on what the line can't carry.
func TestSecurityLine(t *testing.T) {
	got, ok := SecurityLine("add-generic-password", "-s", "Claude Code-credentials", "-w", `{"a":"b c"} $(id) \`)
	want := `add-generic-password -s Claude\ Code-credentials -w \{\"a\":\"b\ c\"\}\ \$\(id\)\ \\` + "\n"
	if !ok || got != want {
		t.Fatalf("got %q %v, want %q", got, ok, want)
	}
	for _, args := range [][]string{
		{"-w", ""},
		{"-w", "a\nb"},
		{"-w", "a\tb"},
		{"-w", "a\x7fb"},
		{"-w", strings.Repeat("x", 4095)},
	} {
		if line, ok := SecurityLine(args...); ok {
			t.Fatalf("%q: carried as %q", args, line)
		}
	}
	if line, ok := SecurityLine("-T", "/张/Zed.app"); !ok || line != "-T /\\\xe5\\\xbc\\\xa0/Zed.app\n" {
		t.Fatalf("a non-ASCII path: %q %v", line, ok)
	}
	// the longest line security reads whole, its newline included
	if line, ok := SecurityLine("-w", strings.Repeat("x", 4091)); !ok || len(line) != 4095 {
		t.Fatalf("a 4095-byte line: %d %v", len(line), ok)
	}
}
