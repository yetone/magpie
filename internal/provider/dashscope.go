package provider

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// DashScopeRoot is the host's root DashScope's native API is under: the
// base given with its compatible-mode, Anthropic or native path cut off.
func (p *Provider) DashScopeRoot() string {
	base := strings.TrimRight(p.Base(Chat), "/")
	if base == "" {
		base = strings.TrimRight(p.Base(Anthropic), "/")
	}
	for _, cut := range []string{"/compatible-mode/", "/apps/", "/api/v1"} {
		if i := strings.Index(base, cut); i >= 0 {
			return base[:i]
		}
	}
	return base
}

// DashScopeEmbedPath is DashScope's multimodal embedding API, under
// DashScopeRoot.
const DashScopeEmbedPath = "/api/v1/services/embeddings/multimodal-embedding/multimodal-embedding"

// DashScopeEmbeds is whether model embeds on DashScope's own multimodal
// API alone: Alibaba's docs say those models take its SDK or HTTP API and
// "不支持 OpenAI 兼容接口" (qwen3-vl-embedding, qwen2.5-vl-embedding,
// tongyi-embedding-vision-plus and -flash with their dated ones,
// multimodal-embedding-v1). Its text models (text-embedding-v4,
// qwen3.7-text-embedding) are OpenAI-compatible and asked there. A plugin
// and another magpie put the request in its vendor's shape themselves.
func (p *Provider) DashScopeEmbeds(model string) bool {
	if !p.DashScope() || p.IsPlugin() || p.IsRemoteMagpie() || p.Account != nil {
		return false
	}
	m := strings.ToLower(model)
	return strings.HasSuffix(m, "-vl-embedding") || strings.Contains(m, "-vl-embedding-") ||
		strings.HasPrefix(m, "tongyi-embedding-vision") || strings.HasPrefix(m, "multimodal-embedding")
}

// withDashScopeEmbedders adds the embedding models DashScope's own list has
// and its OpenAI-compatible one, ms, leaves out (catalog.DashScopeEmbedders).
// A Token Plan has no such list. One that can't be read says nothing about
// what is served, so the embedding models it gave last time are kept.
func (p *Provider) withDashScopeEmbedders(ctx context.Context, ms []catalog.Model) []catalog.Model {
	if !p.DashScope() || p.IsPlugin() || p.IsRemoteMagpie() || p.Account != nil || p.Key == "" ||
		strings.HasSuffix(p.VendorPreset(), "token-plan") || strings.HasPrefix(p.VendorHost(), "token-plan.") {
		return ms
	}
	root := p.DashScopeRoot()
	if root == "" {
		return ms
	}
	more, err := catalog.DashScopeEmbedders(ctx, root, p.Key, p.listHeadersAt(root))
	if err != nil {
		if errors.Is(err, catalog.ErrNoDashScopeList) {
			return ms
		}
		log.Printf("%s: DashScope's own model list wasn't read, its embedding models are kept as they were: %v", p.ID, err)
		id := keyID(p.Key)
		for _, m := range catalog.LiveServing(p.ID, catalog.ServesEmbedding) {
			if len(m.Keys) == 0 || slices.Contains(m.Keys, id) {
				more = append(more, m)
			}
		}
	}
	return catalog.WithDrawers(ms, more)
}

// tinyDashScopeEmbed is the smallest request for a model of DashScope's
// multimodal embedding API.
func (p *Provider) tinyDashScopeEmbed(model string) (url, body string) {
	return p.DashScopeRoot() + DashScopeEmbedPath, fmt.Sprintf(`{"model":%q,"input":{"contents":[{"text":"hi"}]}}`, model)
}
