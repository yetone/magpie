package gui

import (
	"net/http"

	"github.com/yetone/magpie/internal/provider"
)

// openRouterUpstreamRoutes serves the providers OpenRouter serves a model
// from, for its Model settings' Upstream menu: GET
// /api/openrouter/endpoints?provider=<id>&model=<magpie's model id>, read
// from OpenRouter's public list when the menu opens
// (provider.OpenRouterEndpoints).
func openRouterUpstreamRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/openrouter/endpoints", func(rw http.ResponseWriter, r *http.Request) {
		p, err := provider.Find(r.URL.Query().Get("provider"))
		if err != nil {
			fail(rw, err)
			return
		}
		list, err := p.OpenRouterEndpoints(r.Context(), r.URL.Query().Get("model"))
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, list)
	})
}
