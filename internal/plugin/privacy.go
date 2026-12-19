package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/filememo"
)

// PrivacyLauncher is the command a plugin declares in magpie.privacyModels.
// Its model's local path is appended to Args. Only a plugin's package may
// declare the launcher; saved Options supply model versions and paths.
type PrivacyLauncher struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Version string   `json:"-"`
}

// PrivacyRuleCategory is one switch a privacyRules plugin adds under
// Settings › Privacy & Security: its id in the plugin's list, what it is called, the
// label its launcher writes spans with, and the placeholder kind.
type PrivacyRuleCategory struct {
	ID      string    `json:"id"`
	Name    Localized `json:"name"`
	Summary Localized `json:"summary"`
	Label   string    `json:"label"`
	On      bool      `json:"on"`
}

// PrivacyRules is the rule pack a plugin declares in magpie.privacyRules:
// a launcher whose spans go under switches of its own, beside magpie's
// own categories. Its launcher reads no model files.
type PrivacyRulePack struct {
	Command    string                `json:"command"`
	Args       []string              `json:"args"`
	Name       Localized             `json:"name"`
	Summary    Localized             `json:"summary"`
	Categories []PrivacyRuleCategory `json:"categories"`
	Version    string                `json:"-"`
}

// Localized is a name written once or per language: "Silence", or
// {"en": "Silence", "zh": "静音"}. Pick takes the language's, then its
// base language's, then English, then the first in key order.
type Localized struct {
	Text map[string]string
}

func (l *Localized) UnmarshalJSON(b []byte) error {
	var text string
	if err := json.Unmarshal(b, &text); err == nil {
		l.Text = map[string]string{"en": text}
		return nil
	}
	return json.Unmarshal(b, &l.Text)
}

func (l Localized) Pick(lang string) string {
	if v := l.Text[lang]; v != "" {
		return v
	}
	if i := strings.IndexByte(lang, '-'); i > 0 {
		if v := l.Text[lang[:i]]; v != "" {
			return v
		}
	}
	if v := l.Text["en"]; v != "" {
		return v
	}
	keys := slices.Sorted(maps.Keys(l.Text))
	for _, k := range keys {
		if l.Text[k] != "" {
			return l.Text[k]
		}
	}
	return ""
}

// privacyManifest is the package.json fields privacy plugins declare.
type privacyManifest struct {
	Name    string          `json:"name"`
	Main    string          `json:"main"`
	Exports json.RawMessage `json:"exports"`
	Version string          `json:"version"`
	Magpie  struct {
		Privacy *PrivacyLauncher `json:"privacyModels"`
		Rules   *PrivacyRulePack `json:"privacyRules"`
	} `json:"magpie"`
	// declaredModels and declaredRules record the fields' presence even
	// when their values fail to unmarshal, so an invalid privacy package is
	// still kept out of the host's module loader.
	declaredModels bool
	declaredRules  bool
	parseErr       error
}

// PrivacyInfo is what a plugin's package.json declares for masking.
type PrivacyInfo struct {
	Package        string
	Version        string
	Models         *PrivacyLauncher
	Rules          *PrivacyRulePack
	DeclaredModels bool
	DeclaredRules  bool
	// Only is whether the plugin has no host module of its own (main,
	// exports).
	Only bool
}

// ReadPrivacyInfo reads target's package.json once for both privacyModels
// and privacyRules.
func ReadPrivacyInfo(target string) (PrivacyInfo, error) {
	pkg, err := readPrivacyManifest(target, "privacy")
	return privacyInfoOf(pkg, err)
}

// ReadPrivacyInfoFresh reads the manifest without filememo's size/time
// shortcut, for the rule-pack loader's before/after consistency check: a
// manifest rewritten with the same size and restored modification time
// must not be taken for the version the check began with.
func ReadPrivacyInfoFresh(target string) (PrivacyInfo, error) {
	data, err := OnPathFresh(target, func() ([]byte, error) {
		return os.ReadFile(filepath.Join(target, "package.json"))
	})
	if err != nil {
		return privacyInfoOf(privacyManifest{}, err)
	}
	pkg, err := parsePrivacyManifest(data)
	return privacyInfoOf(pkg, err)
}

func privacyInfoOf(pkg privacyManifest, err error) (PrivacyInfo, error) {
	info := PrivacyInfo{
		Package:        pkg.Name,
		Version:        pkg.Version,
		Models:         pkg.Magpie.Privacy,
		Rules:          pkg.Magpie.Rules,
		DeclaredModels: pkg.declaredModels || pkg.Magpie.Privacy != nil,
		DeclaredRules:  pkg.declaredRules || pkg.Magpie.Rules != nil,
		Only:           privacyOnly(pkg.Main, pkg.Exports),
	}
	if err == nil {
		err = pkg.parseErr
	}
	return info, err
}

func readPrivacyManifest(target, key string) (privacyManifest, error) {
	return onPath(target, key, func() (privacyManifest, error) {
		return filememo.Read(key, filepath.Join(target, "package.json"), parsePrivacyManifest)
	})
}

// parsePrivacyManifest reads the fields independently so a malformed
// privacyRules value still leaves the package's host entry and declaration
// presence known. The first field error is returned.
func parsePrivacyManifest(data []byte) (privacyManifest, error) {
	var m privacyManifest
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil || top == nil {
		if err == nil {
			err = errors.New("package.json is not a JSON object")
		}
		m.parseErr = err
		return m, nil
	}
	var first error
	keep := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	for _, field := range []struct {
		key string
		dst *string
	}{
		{"name", &m.Name},
		{"main", &m.Main},
		{"version", &m.Version},
	} {
		if raw, ok := top[field.key]; ok {
			keep(json.Unmarshal(raw, field.dst))
		}
	}
	if raw, ok := top["exports"]; ok {
		m.Exports = bytes.Clone(raw)
	}
	if raw, ok := top["magpie"]; ok && !jsonNull(raw) {
		var magpie map[string]json.RawMessage
		if err := json.Unmarshal(raw, &magpie); err != nil {
			keep(err)
		} else {
			if raw, ok := magpie["privacyModels"]; ok && !jsonNull(raw) {
				m.declaredModels = true
				var launcher PrivacyLauncher
				if err := json.Unmarshal(raw, &launcher); err != nil {
					keep(err)
				} else {
					m.Magpie.Privacy = &launcher
				}
			}
			if raw, ok := magpie["privacyRules"]; ok && !jsonNull(raw) {
				m.declaredRules = true
				var rules PrivacyRulePack
				if err := json.Unmarshal(raw, &rules); err != nil {
					keep(err)
				} else {
					m.Magpie.Rules = &rules
				}
			}
		}
	}
	m.parseErr = first
	return m, nil
}

func jsonNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// PrivacyModels reads a plugin's launcher and whether it has no host entry.
// A plugin that declares privacyRules is a rule pack, not a model: its
// launcher is started for its categories, not shown in the model menu.
func PrivacyModels(target string) (*PrivacyLauncher, bool) {
	info, err := ReadPrivacyInfo(target)
	if err != nil || info.Models == nil || info.Rules != nil || strings.TrimSpace(info.Models.Command) == "" {
		return nil, false
	}
	launcher := *info.Models
	launcher.Command = strings.TrimSpace(launcher.Command)
	launcher.Version = info.Version
	return &launcher, info.Only
}

// PrivacyRules reads the rule pack a plugin declares and whether it has no
// host entry.
func PrivacyRules(target string) (*PrivacyRulePack, bool) {
	info, err := ReadPrivacyInfo(target)
	if err != nil || !privacyRulesPresent(info.Rules) {
		return nil, false
	}
	rules := *info.Rules
	rules.Command = strings.TrimSpace(rules.Command)
	rules.Version = info.Version
	return &rules, info.Only
}

func privacyOnly(main string, exports json.RawMessage) bool {
	return !hasHostEntry(main, exports)
}

func hasHostEntry(main string, exports json.RawMessage) bool {
	exports = bytes.TrimSpace(exports)
	return strings.TrimSpace(main) != "" || len(exports) > 0 && string(exports) != "null"
}

// PrivacyDeclared says whether target declares magpie.privacyModels or
// magpie.privacyRules at all, and whether it has no host module of its own.
// A declared but invalid rule pack stays in magpie and is reported by the
// rule-pack loader, instead of being handed to the host.
func PrivacyDeclared(target string) (declared, only bool) {
	info, _ := ReadPrivacyInfo(target)
	return info.DeclaredModels || info.DeclaredRules || info.Models != nil || info.Rules != nil, info.Only
}

func privacyModelsPresent(models *PrivacyLauncher, rules *PrivacyRulePack) bool {
	return models != nil && strings.TrimSpace(models.Command) != "" && rules == nil
}

func privacyRulesPresent(rules *PrivacyRulePack) bool {
	return rules != nil && strings.TrimSpace(rules.Command) != "" && len(rules.Categories) > 0
}
