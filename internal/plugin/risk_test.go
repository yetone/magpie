package plugin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/testenv"
)

// A plugin's package.json declares that its provider's vendor may ban an
// account used through magpie in magpie.providers.<id>.risk (#9171): true
// says so in magpie's words, a string in the plugin's own, as one line of
// plain text of at most RiskNoteMax characters. Anything else says
// nothing, and a note that could read as other text still says the risk.
func TestProviderRiskFromPackage(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	long := strings.Repeat("ban ", 200)
	for _, c := range []struct {
		name, magpie, id string
		risk             bool
		note             string
	}{
		{"true", `{"providers":{"teleagent":{"risk":true}}}`, "teleagent", true, ""},
		{"note", `{"providers":{"teleagent":{"risk":"TeleAgent banned an account\nused through a relay."}}}`, "teleagent", true, "TeleAgent banned an account used through a relay."},
		{"markup stays text", `{"providers":{"fb":{"risk":"<img src=x onerror=alert(1)> may ban"}}}`, "fb", true, "<img src=x onerror=alert(1)> may ban"},
		{"bidi override", `{"providers":{"fb":{"risk":"safe ‮ nab yam"}}}`, "fb", true, ""},
		{"control character", `{"providers":{"fb":{"risk":"may ban\u0007"}}}`, "fb", true, ""},
		{"another provider's", `{"providers":{"teleagent":{"risk":true}}}`, "other", false, ""},
		{"false", `{"providers":{"fb":{"risk":false}}}`, "fb", false, ""},
		{"empty", `{"providers":{"fb":{"risk":"   "}}}`, "fb", false, ""},
		{"a number", `{"providers":{"fb":{"risk":1}}}`, "fb", false, ""},
		{"an object", `{"providers":{"fb":{"risk":{"en":"may ban"}}}}`, "fb", false, ""},
		{"not said", `{"providers":{"fb":{}}}`, "fb", false, ""},
		{"providers a list", `{"providers":["fb"]}`, "fb", false, ""},
		{"no magpie block", ``, "fb", false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			pkg := `{"name":"fixture","version":"1.0.0"` + map[bool]string{true: `,"magpie":` + c.magpie, false: ""}[c.magpie != ""] + `}`
			if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkg), 0o600); err != nil {
				t.Fatal(err)
			}
			risk, note := ProviderRisk(dir, c.id)
			if risk != c.risk || note != c.note {
				t.Fatalf("%s gave (%v, %q), want (%v, %q)", pkg, risk, note, c.risk, c.note)
			}
		})
	}

	t.Run("long note is cut", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"magpie":{"providers":{"fb":{"risk":"`+long+`"}}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		risk, note := ProviderRisk(dir, "fb")
		if !risk || utf8.RuneCountInString(note) > RiskNoteMax || !strings.HasSuffix(note, "…") || !strings.HasPrefix(note, "ban ban") {
			t.Fatalf("a %d-character note gave (%v, %d characters %q)", len(long), risk, utf8.RuneCountInString(note), note)
		}
	})

	// a plugin that is one file, as a path: its folder's package.json
	t.Run("one file", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"magpie":{"providers":{"fb":{"risk":"Floatboat bans accounts it sees used outside its desktop app."}}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "index.js")
		if err := os.WriteFile(file, []byte("export default {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if risk, note := ProviderRisk(file, "fb"); !risk || note != "Floatboat bans accounts it sees used outside its desktop app." {
			t.Fatalf("got (%v, %q)", risk, note)
		}
	})

	t.Run("no package.json", func(t *testing.T) {
		if risk, note := ProviderRisk(t.TempDir(), "fb"); risk || note != "" {
			t.Fatalf("got (%v, %q)", risk, note)
		}
	})
}
