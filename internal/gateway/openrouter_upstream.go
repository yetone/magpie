package gateway

import (
	"context"
	"encoding/json"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// openRouterUpstream is body with OpenRouter's provider routing field
// naming the upstream the user picked for the model ctx asks (its Model
// settings' Upstream, provider.ModelUpstream; weir2009 on X), when the
// request goes to openrouter.ai: that provider alone, {order: [slug],
// allow_fallbacks: false}. Every API OpenRouter takes the field on (Chat,
// Responses, Messages) and every route to them goes through forwardOnce,
// so relayed, translated and a group's member alike. A body naming
// provider already — the client's own, or clinePin's — goes as it came,
// as does a request that only counts tokens, and one to any other host.
func openRouterUpstream(ctx context.Context, p provider.Provider, to provider.Protocol, path string, body []byte) []byte {
	if countsTokens(path) {
		return body
	}
	up := p.UpstreamOf(ctx, to)
	if up == "" || gjson.GetBytes(body, "provider").Exists() {
		return body
	}
	val, _ := json.Marshal(struct {
		Order          []string `json:"order"`
		AllowFallbacks bool     `json:"allow_fallbacks"`
	}{[]string{up}, false})
	return withLastField(body, "provider", val)
}
