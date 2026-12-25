package artifact

import (
	"encoding/json"
	"strings"
)

// serverNames are the names a capability finds its server code by when its
// entry names none: the endpoints' handler, the server's reducers. The first
// one there is run.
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
