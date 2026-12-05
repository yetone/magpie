package gateway

import (
	"net/http"
	"runtime"
	"strings"
)

// AgySaved is the model agy on this machine is set to start on, as its
// ~/.gemini/antigravity-cli/settings.json names it ("model", the name
// its /model picker shows), and the model the Antigravity app's
// ~/.gemini/config/config.json starts on (models.defaultModelId): "" for
// what can't be known, an agy started on a model of its own row
// (--model) too. The agent package reads them.
var AgySaved func() (alias, start string)

// agyFellBack is why a request from agy is turned away, "" for none: agy
// asked for the model it falls back to because the one it is set to is
// not in magpie's catalog.
//
// On a gateway (the app's config.json, which agy reads too), agy 1.5.24
// looks its saved model up by the exact displayName of the gateway's
// catalog, and one it doesn't find ("model alias %q resolved to %q")
// becomes the app's models.defaultModelId when that is listed, else the
// catalog's first entry: magpie's first is a routing group's weakest
// level. agy's own TUI says so once, in a warning at start; agy -p and
// the editors that run it over ACP say nothing, and a user set on Gemini
// was answered by Claude for days (Melvin on Discord). So that request
// is refused with a reply naming both, which agy shows, until a model is
// picked in its /model, which saves it.
func agyFellBack(r *http.Request, model string) string {
	if AgySaved == nil || !fromAgy(r) {
		return ""
	}
	alias, start := AgySaved()
	if alias == "" {
		return ""
	}
	list := antigravityList(r)
	if len(list) == 0 {
		return ""
	}
	target := list[0]
	for _, e := range list {
		if e["displayName"] == alias {
			return ""
		}
		if start != "" && e["modelId"] == start {
			target = e
		}
	}
	if target["modelId"] != model {
		return ""
	}
	name, _ := target["displayName"].(string)
	return `agy is set to the model "` + alias + `", which magpie doesn't serve, so agy asked for "` + name + `" in its place; magpie turned that away rather than answer with another model. Pick a model in agy's /model.`
}

// fromAgy reports whether r is agy's, on this machine: its User-Agent is
// "antigravity/cli/<version> (…; os_type=<os>; …)". agy in a WSL distro
// reads its own files, which AgySaved doesn't.
func fromAgy(r *http.Request) bool {
	ua := r.Header.Get("User-Agent")
	if !strings.HasPrefix(ua, "antigravity/cli/") {
		return false
	}
	if _, rest, ok := strings.Cut(ua, "os_type="); ok {
		os, _, _ := strings.Cut(rest, ";")
		os, _, _ = strings.Cut(os, ")")
		return strings.TrimSpace(os) == runtime.GOOS
	}
	return true
}
