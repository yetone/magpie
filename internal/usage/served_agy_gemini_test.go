package usage

import "testing"

// Antigravity lists Gemini Helium as gemini-4-helium; Google's Gemini API
// names it gemini-helium. NT51014991 on X (12-21): an Antigravity CLI
// request for gemini-helium-high was answered as gemini-4-helium, and
// Usage marked it another model. Either name, at any level, answered
// under the other is the model asked for. Another Gemini model, or
// another level answered under its own level's name, is still a swap.
func TestSwappedAntigravityGeminiName(t *testing.T) {
	for _, c := range [][2]string{
		{"gemini-helium-high", "gemini-4-helium"},
		{"gemini-helium", "gemini-4-helium"},
		{"gemini-4-helium-high", "gemini-helium"},
		{"gemini-4-helium", "gemini-helium"},
		{"agy/gemini-helium-low", "models/gemini-4-helium"},
		{"Gemini-Helium-High", "GEMINI-4-HELIUM"},
	} {
		if Swapped(c[0], c[1]) {
			t.Errorf("%s answered as %s is the model asked for", c[0], c[1])
		}
		if !VendorAlias(c[0], c[1]) {
			t.Errorf("VendorAlias(%s, %s) = false", c[0], c[1])
		}
	}
	for _, c := range [][2]string{
		{"gemini-helium-high", "gemini-4-neon"},
		{"gemini-4-neon-high", "gemini-helium"},
		{"gemini-helium-high", "gemini-4-helium-low"},
		{"gemini-4-hydrogen", "gemini-helium"},
		{"gpt-5", "gemini-helium"},
		{"gemini-helium", "gpt-5"},
	} {
		if !Swapped(c[0], c[1]) {
			t.Errorf("%s answered as %s is another model", c[0], c[1])
		}
	}
}

// A row kept marked swapped before the pair was known is read back as not
// swapped; a real swap stays one.
func TestKeptRowAntigravityGeminiNotSwapped(t *testing.T) {
	c := &rowChunk{}
	c.add(Row{Record: Record{Model: "gemini-helium-high", Served: "gemini-4-helium"}, Swapped: true}, "", 0, false)
	c.add(Row{Record: Record{Model: "gemini-helium-high", Served: "gemini-4-neon"}, Swapped: true}, "", 1, false)
	for _, chunk := range []*rowChunk{c, c.pack().unpack()} {
		if chunk.row(0).Swapped || !chunk.row(1).Swapped {
			t.Fatalf("alias %v, other model %v", chunk.row(0).Swapped, chunk.row(1).Swapped)
		}
	}
}
