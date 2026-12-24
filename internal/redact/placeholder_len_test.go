package redact

import (
	"math/rand"
	"strings"
	"testing"
)

// PlaceholderLen says of every place what placeholderRe does.
func TestPlaceholderLen(t *testing.T) {
	regex := func(s string) int {
		if at := placeholderRe.FindStringIndex(s); at != nil && at[0] == 0 {
			return at[1]
		}
		return 0
	}
	parts := []string{"{", "{{", "}", "}}", "}}}", "HOSTNAME", "A", "IP_ADDR", "_", "__", "9", "a", "abcdefgh", "a2b3c4d5", "abcdefg", "abcdefghi", "abcdefg1", "ABCDEFGH", "é", " ", "HOST_abcdefgh", "{{HOST_abcdefgh}}", "{{A_B_77777777}}"}
	r, found := rand.New(rand.NewSource(1)), 0
	for range 40000 {
		var b strings.Builder
		b.WriteString("{{")
		for range r.Intn(7) {
			b.WriteString(parts[r.Intn(len(parts))])
		}
		s := b.String()
		for i := range len(s) + 1 {
			got, want := PlaceholderLen(s[i:]), regex(s[i:])
			if got != want {
				t.Fatalf("%q: %d, want %d", s[i:], got, want)
			}
			if got > 0 {
				found++
			}
		}
	}
	if found < 1000 {
		t.Fatalf("only %d placeholders among them", found)
	}
	// every byte at the first and a later place of the name, and in the tag
	for c := range 256 {
		for _, shape := range []string{"{{#OST_a2b3c4d5}}", "{{HO#T_a2b3c4d5}}", "{{HOST#a2b3c4d5}}", "{{HOST_#2b3c4d5}}", "{{HOST_a2b3c4d#}}", "{{HOST_a2b3c4d5#}", "{{HOST_a2b3c4d5}#"} {
			s := strings.Replace(shape, "#", string([]byte{byte(c)}), 1)
			if got, want := PlaceholderLen(s), regex(s); got != want {
				t.Fatalf("%q: %d, want %d", s, got, want)
			}
		}
	}
	ph, _ := Mask("my key is sk-proj-abcdEFGH1234ijklMNOP5678qrst", Options{Secrets: true})
	if ph = strings.TrimPrefix(ph, "my key is "); PlaceholderLen(ph+" and more") != len(ph) {
		t.Fatalf("%q isn't read as a placeholder", ph)
	}
}
