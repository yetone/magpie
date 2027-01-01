package artifact

import (
	"encoding/json"
	"slices"
	"strings"
)

// serverNames are the names a capability finds its server code by when its
// entry names none: the endpoints' handler, the server's reducers. The first
// one there is run. usemagpie.ai has the same ones (site/servercode.js).
var serverNames = map[string][]string{
	"endpoints": {"_endpoints.js", "endpoints.js", "server/endpoints.js", "api/endpoints.js"},
	"server":    {"_server.js", "server.js"},
}

// serverEntry is the file caps[capability] names as its code, "" for none.
func serverEntry(caps Capabilities, capability string) string {
	var c struct {
		Entry string `json:"entry"`
	}
	if json.Unmarshal(caps[capability], &c) != nil {
		return ""
	}
	name, err := CleanPath(c.Entry)
	if err != nil {
		return ""
	}
	return name
}

// serverCode is whether file name of a version with caps is code magpie runs
// for the page. Nobody who opens the page is given it: the page has no use
// for it. A name of serverNames is that when the version declares the
// capability, as a page without it may load an endpoints.js of its own; one
// that starts with _ always is.
func serverCode(caps Capabilities, name string) bool {
	for capability, names := range serverNames {
		_, declared := caps[capability]
		if e := serverEntry(caps, capability); e != "" && strings.EqualFold(e, name) {
			return true
		}
		for _, n := range names {
			if strings.EqualFold(n, name) && (declared || n[0] == '_') {
				return true
			}
		}
	}
	return false
}

// mayRun is whether magpie runs file name for a version with caps, or would
// if the version declared endpoints: that code is given the artifact's
// secrets.
func mayRun(caps Capabilities, name string) bool {
	return serverCode(caps, name) || slices.ContainsFunc(serverNames["endpoints"], func(n string) bool { return strings.EqualFold(n, name) })
}

// MayRun is mayRun, for a publisher that may not change such a file.
func MayRun(caps Capabilities, name string) bool { return mayRun(caps, name) }

// nameLeft has each capability of a shared copy, as SharedRuntime made them,
// name the file it ran, one of left, so that a copy without the file still
// says there was one.
func nameLeft(caps map[string]any, left []string) {
	for capability, names := range serverNames {
		decl, ok := caps[capability].(map[string]any)
		if !ok {
			continue
		}
		raw, _ := json.Marshal(decl)
		for _, n := range append([]string{serverEntry(Capabilities{capability: raw}, capability)}, names...) {
			if i := slices.IndexFunc(left, func(f string) bool { return strings.EqualFold(f, n) }); i >= 0 {
				decl["entry"] = left[i]
				break
			}
		}
	}
}

// CodeStayed is whether v names server code it doesn't have: it was imported
// from a link, and the code stays with the page's author.
func CodeStayed(v *Version) bool {
	for capability := range serverNames {
		e := serverEntry(v.Capabilities, capability)
		if e != "" && !slices.ContainsFunc(v.Files, func(f string) bool { return strings.EqualFold(f, e) }) {
			return true
		}
	}
	return false
}

// CodeStays says so, where an import says what it made.
const CodeStays = "Its server code stays with its author."
