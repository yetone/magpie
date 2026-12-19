package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// llamaCppTemplate puts the fitted Chat effort where llama-server's
// template reads it. Remove the top-level field: b13030 processes that
// last and can erase the template's "off" (tools/server/server-common.cpp).
func llamaCppTemplate(ctx context.Context, p provider.Provider, body []byte) []byte {
	enabled, off := p.LlamaCppTemplate(ctx)
	if !enabled {
		return body
	}
	level := strings.ToLower(strings.TrimSpace(bodyEffort(provider.Chat, body)))
	if !slices.Contains(provider.Levels, level) {
		return body
	}
	thinking := level != "none"
	if !thinking && off {
		level = "off"
	}
	const field = "chat_template_kwargs"
	kw := obj{}
	arg := topGet(body, field)
	if arg.Exists() && (!arg.IsObject() || json.Unmarshal([]byte(arg.Raw), &kw) != nil) {
		return body
	}
	// A client already speaking the template's language has the last word.
	// A matching enable_thinking alone still needs the level beside it.
	body = withoutTopMember(body, "reasoning_effort")
	if kw["reasoning_effort"] != nil || kw["enable_thinking"] != nil && !bytes.Equal(kw["enable_thinking"], raw(thinking)) {
		return body
	}
	kw["enable_thinking"], kw["reasoning_effort"] = raw(thinking), raw(level)
	val := raw(kw)
	if arg.Exists() {
		return rewriteTopMember(body, field, func([]byte) ([]byte, bool) { return val, true })
	}
	return withLastField(body, field, val)
}
