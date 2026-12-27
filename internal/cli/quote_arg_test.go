package cli

import "testing"

// A command magpie prints to be copied takes a name back as it is, in the
// shell of the system it is on.
func TestQuoteArg(t *testing.T) {
	for _, c := range []struct{ s, goos, want string }{
		{"acme-kit", "darwin", "acme-kit"},
		{"acme-kit", "windows", "acme-kit"},
		{"", "linux", "''"},
		{"", "windows", "''"},
		{"it's a", "linux", `'it'\''s a'`},
		{`a\'; ls #`, "linux", `'a'\\''\''; ls #'`},
		{"a\x03b", "darwin", `'a'"$(printf '\003')"'b'`},
		{"@acme/kit", "linux", "@acme/kit"},
		{"@acme/kit", "windows", `"@acme/kit"`},
		{`C:\my dir\it's`, "windows", `"C:\my dir\it's"`},
		{`C:\my dir\`, "windows", `'C:\my dir\'`},
		{"a'; calc #", "windows", `"a'; calc #"`},
		{"a’; calc #‘", "windows", `"a’; calc #‘"`},
		{"a$(calc)’; calc #", "windows", "'a$(calc)’’; calc #'"},
		{"a”; calc #", "windows", "'a”; calc #'"},
		{"a`$x'", "windows", "'a`$x'''"},
	} {
		if got := quoteArgFor(c.s, c.goos); got != c.want {
			t.Errorf("%q on %s: %s, want %s", c.s, c.goos, got, c.want)
		}
	}
}
