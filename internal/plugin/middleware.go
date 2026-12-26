package plugin

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// Middleware is the gateway module a plugin at target has: the file its
// package.json's magpie.middleware (or magpie.gateway, the same) names, or
// the file itself for a path to a *.middleware.js or *.gateway.js (or
// .mjs). only is whether it is nothing else: no OpenCode plugin for the
// host to load (no main, no exports).
func Middleware(target string) (file string, only bool) {
	st, err := statAt(target, target)
	if err != nil {
		return "", false
	}
	if !st.IsDir() {
		base := strings.ToLower(filepath.Base(target))
		for _, ext := range []string{".middleware.js", ".middleware.mjs", ".gateway.js", ".gateway.mjs"} {
			if strings.HasSuffix(base, ext) {
				return target, true
			}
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
			Middleware string `json:"middleware"`
			Gateway    string `json:"gateway"`
		} `json:"magpie"`
	}
	if json.Unmarshal(b, &pkg) != nil {
		return "", false
	}
	name := strings.TrimSpace(pkg.Magpie.Middleware)
	if name == "" {
		name = strings.TrimSpace(pkg.Magpie.Gateway)
	}
	if name == "" {
		return "", false
	}
	file = filepath.Join(target, filepath.FromSlash(name))
	return file, !hasHostEntry(pkg.Main, pkg.Exports)
}

// ListStamp changes when plugins.json does.
func ListStamp() string { return listStampHeld() }

// SeenStamp changes when plugins.json, what is installed, or a plugin added
// by its path does. A request looks once: SeenStampNow is for what compares
// it from before a step with after.
func SeenStamp() string { return seenStampHeld() }

// SeenStampNow is SeenStamp looked at now, whatever the request holds.
func SeenStampNow() string { return seenStamp() }

// OptionsExample is the options a plugin at target suggests, from its
// package.json's magpie.options: what its options editor starts from
// before any are set.
func OptionsExample(target string) map[string]any {
	b, err := readAt(target, filepath.Join(target, "package.json"))
	if err != nil {
		return nil
	}
	return optionsIn(b)
}

// optionsIn is the options b suggests, a package's package.json.
func optionsIn(b []byte) map[string]any {
	var pkg struct {
		Magpie struct {
			Options map[string]any `json:"options"`
		} `json:"magpie"`
	}
	if json.Unmarshal(b, &pkg) != nil {
		return nil
	}
	return pkg.Magpie.Options
}
