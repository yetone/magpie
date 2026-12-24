package plugin

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/filememo"
)

// RiskNoteMax is the most a plugin's own risk note may say, in
// characters: a sentence or two for a sign-in step, not a page. A longer
// one is cut there, with an ellipsis.
const RiskNoteMax = 300

// ProviderRisk is what the installed plugin spec's package.json says of
// provider id's vendor in magpie.providers.<id>.risk (#9171): that the
// vendor may suspend or ban an account it sees used through magpie, which
// the plugin's author is the one to find out (TeleAgent, Floatboat). true
// says so in magpie's own words (note ""); a string says it in the
// plugin's, as one line of plain text of at most RiskNoteMax characters.
// A note with control or format characters (a bidi override would make it
// read as other text) still says there is a risk, in magpie's words.
// Anything else, false, "" and a package.json that can't be read among
// them, says nothing: it can only add a warning, never take away the one
// magpie gives a subscription of its own.
func ProviderRisk(spec, id string) (risk bool, note string) {
	note, risk = installedRisks(spec)[id]
	return risk, note
}

// PackageRisk is the risk the installed plugin spec declares, as a card
// not installed says it (BanRisk).
func PackageRisk(spec string) BanRisk { return firstRisk(installedRisks(spec)) }

// installedRisks is what the installed plugin spec's package.json declares
// (parseRisks), kept until the file changes; none when it can't be read.
func installedRisks(spec string) map[string]string {
	root := Target(spec)
	target := root
	if st, err := statAt(root, target); err == nil && !st.IsDir() {
		target = filepath.Dir(target)
	}
	risks, err := onPath(root, "provider-risk", func() (map[string]string, error) {
		return filememo.Read("plugin-provider-risk", filepath.Join(target, "package.json"), parseRisks)
	})
	if err != nil {
		return nil
	}
	return risks
}

// BanRisk is the risk a package.json declares for a provider of its own
// (ProviderRisk), of a package that needn't be installed: npm's copy of it
// (NPM, npmKinds) or a tagged repository's (Tagged). RiskOf is the
// provider's id: for one magpie warns about itself, magpie's words are
// said, whatever RiskNote says (pluginRisk in riskmark.js).
type BanRisk struct {
	Risk     bool   `json:"risk,omitempty"`
	RiskNote string `json:"riskNote,omitempty"`
	RiskOf   string `json:"riskOf,omitempty"`
}

// banRisk is the risk a package's magpie.providers declares.
func banRisk(providers json.RawMessage) BanRisk { return firstRisk(risksOf(providers)) }

// firstRisk is the one said of a package with several: the first by
// provider id with a note of its own, else the first.
func firstRisk(risks map[string]string) BanRisk {
	var out BanRisk
	for _, id := range slices.Sorted(maps.Keys(risks)) {
		if !out.Risk || out.RiskNote == "" && risks[id] != "" {
			out = BanRisk{Risk: true, RiskNote: risks[id], RiskOf: id}
		}
	}
	return out
}

// parseRisks is each provider package.json's magpie.providers declares a
// risk for, with its note ("" for magpie's own).
func parseRisks(b []byte) (map[string]string, error) {
	var pkg struct {
		Magpie json.RawMessage `json:"magpie"`
	}
	if err := json.Unmarshal(b, &pkg); err != nil {
		return nil, err
	}
	// a magpie block of another shape declares nothing, never a failed
	// read of the package
	var own struct {
		Providers json.RawMessage `json:"providers"`
	}
	_ = json.Unmarshal(pkg.Magpie, &own)
	return risksOf(own.Providers), nil
}

// risksOf is parseRisks of a magpie.providers read already; one that
// isn't an object declares nothing.
func risksOf(providers json.RawMessage) map[string]string {
	var ps map[string]json.RawMessage
	_ = json.Unmarshal(providers, &ps)
	out := map[string]string{}
	for id, raw := range ps {
		var p struct {
			Risk json.RawMessage `json:"risk"`
		}
		if json.Unmarshal(raw, &p) != nil {
			continue
		}
		if note, ok := riskSaid(p.Risk); ok {
			out[id] = note
		}
	}
	return out
}

// riskSaid is a risk field as ProviderRisk takes it.
func riskSaid(raw json.RawMessage) (note string, ok bool) {
	var on bool
	if json.Unmarshal(raw, &on) == nil {
		return "", on
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "", false
	}
	if !utf8.ValidString(s) {
		return "", true
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return "", true
		}
	}
	if utf8.RuneCountInString(s) > RiskNoteMax {
		rs := []rune(s)
		s = strings.TrimSpace(string(rs[:RiskNoteMax-1])) + "…"
	}
	return s, true
}
