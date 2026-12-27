package agent

// Codex reads a model_context_window or model_auto_compact_token_limit in
// its config.toml before the window and threshold magpie's catalog gives
// each model (codexcat: context_window, auto_compact_token_limit, from
// Long conversations): the first becomes every model's window, and Codex
// compacts at 90% of it; the second is where it compacts, whatever the
// catalog says (codex-rs models-manager with_config_overrides). A guide
// for a third-party model that puts model_context_window = 128000 there
// kept every Codex conversation compacting near 128K while Long
// conversations said 544K (zgjfjfl on Discord, 10-31). The value is the
// user's, so magpie never takes it out on its own: Long conversations
// names it, and takes it out when the user asks (DropCodexCompactHolds).

import (
	"cmp"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/edit"
)

// codexCompactKeys are the config keys Codex reads before the catalog's
// window and threshold.
var codexCompactKeys = []string{"model_context_window", "model_auto_compact_token_limit"}

// CodexCompactHold is one such key in a Codex config: at the top level, or
// in the profile the config picks ([profiles.<Profile>]).
type CodexCompactHold struct {
	Path    string `json:"path"`
	Key     string `json:"key"`
	Profile string `json:"profile,omitempty"`
	Value   string `json:"value"`
}

// CodexCompactHeld is the keys this machine's Codex config (home "" is the
// user's) has that come before Long conversations.
func CodexCompactHeld(home string) []CodexCompactHold {
	path := filepath.Join(here(tuneHome(home)).codexHome(), "config.toml")
	var out []CodexCompactHold
	for _, k := range codexCompactKeys {
		if v, ok := edit.GetTOMLTop(path, k); ok {
			out = append(out, CodexCompactHold{Path: path, Key: k, Value: compactValue(v)})
		}
	}
	if p, _ := edit.GetTOMLTop(path, "profile"); p != "" {
		t, _ := edit.GetTOMLTable(path, "profiles."+tomlQuoted(p))
		for _, k := range codexCompactKeys {
			if v, ok := t[k]; ok {
				out = append(out, CodexCompactHold{Path: path, Key: k, Profile: p, Value: compactValue(v)})
			}
		}
	}
	return out
}

// CodexCompactKeysText names those keys as Long conversations shows them,
// each with its profile and value: "[profiles.p] key = value, ...". The
// app's row and the CLI say the same (#9079).
func CodexCompactKeysText(hs []CodexCompactHold) string {
	var b []string
	for _, h := range hs {
		k := h.Key + " = " + h.Value
		if h.Profile != "" {
			k = "[profiles." + h.Profile + "] " + k
		}
		b = append(b, k)
	}
	return strings.Join(b, ", ")
}

// DropCodexCompactHolds takes those keys out of the config, so Codex
// compacts where Long conversations says.
func DropCodexCompactHolds(home string) error {
	for _, h := range CodexCompactHeld(home) {
		var err error
		if h.Profile == "" {
			err = edit.DelTOMLTop(h.Path, h.Key)
		} else {
			err = edit.DelTOMLKey(h.Path, "profiles."+tomlQuoted(h.Profile), h.Key)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// CodexModel is the magpie model this machine's Codex config runs (home ""
// is the user's): the profile's the config picks, else the top-level one,
// as Codex reads them; "" when Codex runs a model of its own provider.
// Long conversations can't compact past that model's own window: Codex
// compacts at 90% of it (zgjfjfl on Discord, 10-31: a relay's gpt-6-A).
func CodexModel(home string) string {
	m, p := codexRuns(filepath.Join(here(tuneHome(home)).codexHome(), "config.toml"))
	if p != magpieID {
		return ""
	}
	return m
}

// codexRuns is the model the Codex config at path runs and the provider it
// runs it on, "" where it names none.
func codexRuns(path string) (model, provider string) {
	return codexSet(path, "model"), codexSet(path, "model_provider")
}

// codexSet is key as the Codex config at path has it: the profile's the
// config picks, else the top-level one; "" where neither has it.
func codexSet(path, key string) string {
	v, _ := edit.GetTOMLTop(path, key)
	if name, _ := edit.GetTOMLTop(path, "profile"); name != "" {
		t, _ := edit.GetTOMLTable(path, "profiles."+tomlQuoted(name))
		return cmp.Or(t[key], v)
	}
	return v
}

// compactValue is a size as written (128_000 too), or the text as it is.
func compactValue(v string) string {
	v = strings.TrimSpace(v)
	if n, err := strconv.Atoi(strings.ReplaceAll(v, "_", "")); err == nil {
		return strconv.Itoa(n)
	}
	return v
}

// tomlQuoted is a table name part, quoted when it isn't a bare key.
func tomlQuoted(s string) string {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return strconv.Quote(s)
		}
	}
	return s
}
