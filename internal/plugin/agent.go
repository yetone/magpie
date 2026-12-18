package plugin

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// Agent is the agent a plugin at target adds magpie's wiring for: the
// file its package.json's magpie.agent names, or the file itself for a
// path to a *.agent.js (or .mjs). only is whether it is nothing else: no
// OpenCode plugin for the host to load (no main, no exports).
func Agent(target string) (file string, only bool) {
	st, err := statAt(target, target)
	if err != nil {
		return "", false
	}
	if !st.IsDir() {
		base := strings.ToLower(filepath.Base(target))
		if strings.HasSuffix(base, ".agent.js") || strings.HasSuffix(base, ".agent.mjs") {
			return target, true
		}
		return "", false
	}
	b, err := readAt(target, filepath.Join(target, "package.json"))
	if err != nil {
		return "", false
	}
	var pkg struct {
		Main    string          `json:"main"`
		Exports json.RawMessage `json:"exports"`
		Magpie  struct {
			Agent string `json:"agent"`
		} `json:"magpie"`
	}
	if json.Unmarshal(b, &pkg) != nil || strings.TrimSpace(pkg.Magpie.Agent) == "" {
		return "", false
	}
	file = filepath.Join(target, filepath.FromSlash(strings.TrimSpace(pkg.Magpie.Agent)))
	return file, !hasHostEntry(pkg.Main, pkg.Exports)
}

// PackageAbout reads optional website (homepage or repository) and summary
// metadata from a plugin directory's package.json, used as a fallback for
// agent plugins that don't declare website/description on their agent export.
func PackageAbout(target string) (website, description string, descriptions map[string]string) {
	st, err := statAt(target, target)
	if err != nil || !st.IsDir() {
		return "", "", nil
	}
	b, err := readAt(target, filepath.Join(target, "package.json"))
	if err != nil {
		return "", "", nil
	}
	var pkg struct {
		Description string `json:"description"`
		Homepage    string `json:"homepage"`
		Repository  any    `json:"repository"`
		Magpie      struct {
			Summary json.RawMessage `json:"summary"`
		} `json:"magpie"`
	}
	if json.Unmarshal(b, &pkg) != nil {
		return "", "", nil
	}
	if h := strings.TrimSpace(pkg.Homepage); strings.HasPrefix(h, "https://") || strings.HasPrefix(h, "http://") {
		website = h
	} else {
		website = repoURL(pkg.Repository)
	}
	descriptions = ownSummary(pkg.Magpie.Summary)
	if en := descriptions["en"]; en != "" {
		description = en
	} else {
		description = strings.TrimSpace(pkg.Description)
	}
	return website, description, descriptions
}

// InMagpieOnly is whether everything a plugin at target has runs in
// magpie's own process, its gateway middleware, its agent and what it adds
// to the window, or a privacy model or rule launcher, so the host has
// nothing of it to load.
func InMagpieOnly(target string) bool {
	if Gateway(target) != "" {
		return false
	}
	mw, mwOnly := Middleware(target)
	ag, agOnly := Agent(target)
	pg, pgOnly := Window(target)
	declared, declaredOnly := PrivacyDeclared(target)
	if mw == "" && ag == "" && pg == nil && !declared {
		return false
	}
	return (mw == "" || mwOnly) && (ag == "" || agOnly) && (pg == nil || pgOnly) && (!declared || declaredOnly)
}
