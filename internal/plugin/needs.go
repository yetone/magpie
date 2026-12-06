package plugin

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/update"
)

// MagpieVersion is this magpie's own version, set at start (cli.Main);
// "dev", a build from source, takes every plugin.
var MagpieVersion = "dev"

// needsOf is the lowest magpie a package.json's engines.magpie names:
// ">=0.1.5217" (the form the community's plugins write), "" for none or
// any other form, which nothing is held back for.
func needsOf(engine string) string {
	v, ok := strings.CutPrefix(strings.TrimSpace(engine), ">=")
	if !ok {
		return ""
	}
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if strings.ContainsAny(v, " <>|^~*") || !update.Released(v) {
		return ""
	}
	return v
}

// engineMagpie is engines.magpie of a package.json's engines, "" when it
// names none or isn't an object of strings.
func engineMagpie(raw json.RawMessage) string {
	var e struct {
		Magpie string `json:"magpie"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return ""
	}
	return e.Magpie
}

// tooNew is the magpie the version of pkg npm told last as its newest
// needs, when that is newer than this one; "" when it runs here or isn't
// known. Nothing is asked: npm's last answer (an update's look, Discover,
// newestOf) is read. A magpie isn't updated with its plugins everywhere
// (a Docker image, a server's `magpie serve`), so the hourly update
// brought a plugin that needs a newer magpie onto one that can't run it
// (earayu on X: agy-tui 0.1.11, needing 0.1.5217, on a server's older
// magpie, every request with tools refused).
func tooNew(pkg, version string) string {
	if !update.Released(MagpieVersion) {
		return ""
	}
	npmMu.Lock()
	e, ok := npmCached()[pkg]
	npmMu.Unlock()
	if !ok || e.Info.Version == "" || (version != "" && e.Info.Version != version) {
		return ""
	}
	return newerThanThis(e.Info.Needs)
}

// newerThanThis is needs when it is a magpie newer than this one, else "".
func newerThanThis(needs string) string {
	if needs == "" || !update.Released(MagpieVersion) || !update.Newer(needs, MagpieVersion) {
		return ""
	}
	return needs
}

// NeedsMagpieError is a plugin version refused for needing a newer
// magpie than this one.
type NeedsMagpieError struct {
	Package, Version, Needs, Have string
}

func (e *NeedsMagpieError) Error() string {
	v := e.Version
	if v == "" {
		v = "its newest version"
	}
	return fmt.Sprintf("%s %s needs magpie %s or newer, and this magpie is %s: update magpie first", e.Package, v, e.Needs, e.Have)
}

// refuseTooNew is the error for installing pkg at version ("" for its
// newest) when npm's newest is that version and needs a newer magpie.
func refuseTooNew(pkg, version string) error {
	if needs := tooNew(pkg, version); needs != "" {
		if version == "" {
			npmMu.Lock()
			version = npmCached()[pkg].Info.Version
			npmMu.Unlock()
		}
		return &NeedsMagpieError{Package: pkg, Version: version, Needs: needs, Have: MagpieVersion}
	}
	return nil
}

// refuseLatestTooNew is refuseTooNew for an npm spec that installs the
// newest version (name@latest); one naming a version or range is the
// user's choice and goes as it says.
func refuseLatestTooNew(spec string) error {
	if IsPath(spec) || IsGit(spec) {
		return nil
	}
	if v := strings.TrimPrefix(spec, Name(spec)); v != "" && v != "@latest" {
		return nil
	}
	return refuseTooNew(Name(spec), "")
}
