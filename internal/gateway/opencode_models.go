package gateway

import (
	"net/http"

	"github.com/yetone/magpie/internal/provider"
)

// The /v1/models formats OpenCode's magpie plugin reads (the agent
// package's opencode_models.js): each of magpie's models for OpenCode as
// opencode.json would list it under magpie's provider, in OpenCode 1's
// words (OpenCodeFormat) or OpenCode 2's (OpenCode2Format). The plugin
// fills magpie's provider with them as OpenCode starts, so OpenCode
// follows magpie's models without a list of them in its config
// (chawyehsu on X).
const (
	OpenCodeFormat  = "opencode"
	OpenCode2Format = "opencode2"
)

// OpenCodeModel is one model of OpenCode's list: its id and its entry as
// the config would have it.
type OpenCodeModel struct {
	ID    string `json:"id"`
	Entry any    `json:"entry"`
}

// OpenCodeModels is magpie's models for OpenCode, in OpenCode 2's words
// when two, their variants for the protocol api (the provider's in
// OpenCode's config, "" for Chat Completions), for the OpenCode the app
// client started ("" when the plugin doesn't say): OpenChamber runs one on
// OpenCode's config, and is listed the models picked for it (plugins#2239).
// agent is the agent whose models they are. Set by the agent package,
// which writes OpenCode's config.
var OpenCodeModels func(client string, two bool, api string) (agent string, models []OpenCodeModel)

// openCodeModels answers /v1/models?format=opencode and =opencode2:
// {"models": [{"id", "entry"}]}, a list so the order stays magpie's (a
// JSON object's integer-like keys come first in JavaScript). Only the
// models of OpenCode's catalog the key asking may use (keyListed). api
// is the protocol the plugin's provider is on, its variants in that
// protocol's words; client the app that started the OpenCode asking
// (OpenChamber's is "openchamber"), whose models they are where the agent
// package says so, kept to that agent's catalog.
func openCodeModels(w http.ResponseWriter, r *http.Request, two bool) {
	agent, list := "opencode", []OpenCodeModel{}
	if OpenCodeModels != nil {
		q := r.URL.Query()
		var a string
		if a, list = OpenCodeModels(q.Get("client"), two, q.Get("api")); a != "" {
			agent = a
		}
	}
	shown, _ := provider.CatalogFor(agent)
	may := map[string]bool{}
	for _, e := range keyListed(r, shown, provider.ModelOff(agent)) {
		may[e.ID] = true
	}
	out := make([]OpenCodeModel, 0, len(list))
	for _, m := range list {
		if may[m.ID] {
			out = append(out, m)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"models": out})
}
