package gateway

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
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
	may := map[string][]string{} // each model the key may use, and its levels
	for _, e := range keyListed(r, agent, shown, provider.ModelOff(agent)) {
		may[e.ID] = e.Efforts
	}
	held := !access.Caller(r.Context()).Efforts.Open()
	out := make([]OpenCodeModel, 0, len(list))
	for _, m := range list {
		levels, ok := may[m.ID]
		if !ok {
			continue
		}
		if held {
			m.Entry = openCodeAtLevels(m.Entry, levels)
		}
		out = append(out, m)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"models": out})
}

// openCodeAtLevels is entry without the variants of the levels its caller's
// key may not use (key_levels_routes.go): OpenCode 1 has them by name in an
// object, OpenCode 2 in a list of ids, and one that asks for priority
// processing too is a level's name with -fast after it. A variant named by no
// level stays.
func openCodeAtLevels(entry any, levels []string) any {
	b, err := json.Marshal(entry)
	if err != nil {
		return entry
	}
	vs := gjson.GetBytes(b, "variants")
	may := func(name string) bool {
		level := strings.TrimSuffix(name, "-fast")
		return !slices.Contains(catalog.EffortRank, level) || slices.Contains(levels, level)
	}
	var kept []string
	open, shut := "[", "]"
	switch {
	case vs.IsArray():
		for _, v := range vs.Array() {
			if may(v.Get("id").String()) {
				kept = append(kept, v.Raw)
			}
		}
	case vs.IsObject():
		open, shut = "{", "}"
		vs.ForEach(func(k, v gjson.Result) bool {
			if may(k.String()) {
				kept = append(kept, k.Raw+":"+v.Raw)
			}
			return true
		})
	default:
		return entry
	}
	return json.RawMessage(string(b[:vs.Index]) + open + strings.Join(kept, ",") + shut + string(b[vs.Index+len(vs.Raw):]))
}
