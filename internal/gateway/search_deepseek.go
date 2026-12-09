package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// DeepSeek's own Anthropic API runs Anthropic's standard web_search_20250305
// as a plain search that never opens a page. When Settings › Models › Web
// search › Advanced › Fetch pages in search turns (settings.SearchFetch) is
// on, eligible deepseek-flash search turns swap web_search* for DeepSeek's
// own web tools (deepseek_web_search and deepseek_read_url), which search,
// open pages, and read pasted links on DeepSeek's side. Both are declared
// together matching DeepSeek's official Messages example (type + name), and
// never alongside web_search_20250305 or other server tools (DeepSeek rejects
// mixing them with 400).
//
// When tools are swapped, top-level output_config.effort is stripped (and
// output_config removed if left empty): live testing on deepseek-flash with
// thinking enabled and one client tool showed explicit output_config.effort
// breaks DeepSeek's native web tools (omitted: 27/27 tool use; high: 7/18;
// low: 9/9; max: 7/9; on failure the model claims it has no web tool, whereas
// standard web_search_20250305 worked 6/6 at high). DeepSeek's docs state the
// default effort is already high and its official web_tools Messages example
// sends thinking enabled with no output_config. Unswapped turns keep effort
// byte-for-byte unchanged.
//
// See https://api-docs.deepseek.com/guides/web_tools/ and
// https://api-docs.deepseek.com/guides/anthropic_api/.

var (
	deepseekWebSearchTool = json.RawMessage(`{"type":"deepseek_web_search","name":"deepseek_web_search"}`)
	deepseekReadURLTool   = json.RawMessage(`{"type":"deepseek_read_url","name":"deepseek_read_url"}`)
)

// isDeepSeekOwnAnthropic reports whether p targets DeepSeek's own Anthropic
// API directly (not an account sign-in, not a plugin, host == api.deepseek.com).
func isDeepSeekOwnAnthropic(p provider.Provider, to provider.Protocol) bool {
	return to == provider.Anthropic && p.Account == nil && !p.IsPlugin() && provider.HostOf(p.Base(to)) == deepseekHost
}

// deepseekWebToolsModel reports whether p serves model on DeepSeek's own
// Anthropic API with DeepSeek's native web tools (deepseek_web_search and
// deepseek_read_url). Only deepseek-flash and deepseek-v4.1-flash* support
// them; deepseek-v4-pro returns 400:
// "The server-side tool calls (deepseek_web_search, deepseek_read_url) and
// the title generation feature are unavailable for model deepseek-v4-pro.
// Please use deepseek-flash instead."
func deepseekWebToolsModel(p provider.Provider, to provider.Protocol, model string) bool {
	if !isDeepSeekOwnAnthropic(p, to) {
		return false
	}
	base := strings.ToLower(model[strings.LastIndexByte(model, '/')+1:])
	return base == "deepseek-flash" || strings.HasPrefix(base, "deepseek-v4.1-flash")
}

// deepseekWebToolsRefused is the unfit key remembering a provider+model whose
// upstream rejected deepseek_web_search / deepseek_read_url with 400 so later
// turns stay on web_search_20250305.
func deepseekWebToolsRefused(model string) string { return "deepseek_web_tools\x00" + model }

// deepseekWebToolsRefusal reports whether a 400 error body from DeepSeek
// refused the swapped native web tools by naming deepseek_web_search or
// deepseek_read_url. Generic "tools:" errors without those names (such as a
// broken client tool schema) do not match, avoiding unnecessary retries or
// false markUnfit.
func deepseekWebToolsRefusal(status int, errBody []byte) bool {
	return status == http.StatusBadRequest &&
		(bodyHas(errBody, "deepseek_web_search") || bodyHas(errBody, "deepseek_read_url"))
}

// withDeepSeekWebTools swaps Anthropic's web_search* server tool in an
// Anthropic Messages body for DeepSeek's deepseek_web_search and
// deepseek_read_url when all conditions hold, also dropping output_config.effort
// (and output_config if empty) on swapped turns. Only the changed top-level
// fields ("tools" and, if present, "output_config") are spliced so every other
// byte of body stays untouched. Returns (body, false) byte-for-byte unchanged
// when no swap applies. Called after magpie's thinking adjustments on both
// passthrough and translated (buildAnthropic) routes so thinking state is
// final.
func withDeepSeekWebTools(ctx context.Context, p provider.Provider, to provider.Protocol, model string, body []byte) ([]byte, bool) {
	if !settings.Shared().SearchFetch || searching(ctx) || !deepseekWebToolsModel(p, to, model) {
		return body, false
	}
	if !bodyHas(body, "web_search") {
		return body, false
	}
	rawTools, foundTools, ok := topMember(body, "tools")
	if !ok || !foundTools || len(rawTools) == 0 || isJSONNull(rawTools) {
		return body, false
	}
	// Only an omitted/null or auto tool_choice allows DeepSeek's server tools;
	// none, any, or a forced specific tool must stay untouched.
	if rawTC, foundTC, ok := topMember(body, "tool_choice"); !ok {
		return body, false
	} else if foundTC && len(rawTC) > 0 && !isJSONNull(rawTC) {
		var tc struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(rawTC, &tc) != nil || tc.Type != "auto" {
			return body, false
		}
	}
	var tools []json.RawMessage
	if json.Unmarshal(rawTools, &tools) != nil || len(tools) == 0 {
		return body, false
	}

	out := make([]json.RawMessage, 0, len(tools)+1)
	hasWebSearch := false
	hasClientTools := false
	for _, raw := range tools {
		var tl struct {
			Type           string          `json:"type"`
			Name           string          `json:"name"`
			InputSchema    json.RawMessage `json:"input_schema"`
			AllowedDomains []string        `json:"allowed_domains"`
			BlockedDomains []string        `json:"blocked_domains"`
		}
		if json.Unmarshal(raw, &tl) != nil {
			return body, false
		}
		hasSchema := len(tl.InputSchema) > 0 && !isJSONNull(tl.InputSchema)
		isServer := tl.Type != "" && tl.Type != "custom" && !hasSchema
		if isServer {
			if strings.HasPrefix(tl.Type, "web_search") {
				if len(tl.AllowedDomains) > 0 || len(tl.BlockedDomains) > 0 {
					return body, false
				}
				if !hasWebSearch {
					out = append(out, deepseekWebSearchTool, deepseekReadURLTool)
					hasWebSearch = true
				}
				continue
			}
			// DeepSeek refuses mixing deepseek_web_search / deepseek_read_url
			// with other server tools, and we must not duplicate existing ones.
			return body, false
		}
		if isClientFetchToolName(tl.Name) {
			return body, false
		}
		hasClientTools = true
		out = append(out, raw)
	}
	if !hasWebSearch {
		return body, false
	}
	// Deferred tool definitions carried inline in messages will be promoted
	// into tools[] by withoutDeferredTools in forwardOnce for DeepSeek's
	// Anthropic endpoint, so inspect them for client fetch tools and client
	// tools as well.
	if hasDeferredTools(body) {
		for _, t := range gjson.GetBytes(withoutDeferredTools(body), "tools").Array() {
			typ := t.Get("type").String()
			schema := t.Get("input_schema")
			if typ != "" && typ != "custom" && (!schema.Exists() || schema.Type == gjson.Null) {
				continue
			}
			if isClientFetchToolName(t.Get("name").String()) {
				return body, false
			}
			hasClientTools = true
		}
	}
	// DeepSeek rejects client tools alongside deepseek_web_search when
	// thinking is off ("client tools can only be used together with
	// deepseek_web_search in thinking mode").
	thinkingOn := false
	if rawThink, foundThink, ok := topMember(body, "thinking"); !ok {
		return body, false
	} else if foundThink && len(rawThink) > 0 && !isJSONNull(rawThink) {
		var th struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(rawThink, &th) == nil && (th.Type == "enabled" || th.Type == "adaptive") {
			thinkingOn = true
		}
	}
	if !thinkingOn && hasClientTools {
		return body, false
	}
	encTools, err := marshalPlain(out)
	if err != nil {
		return body, false
	}
	nb := withTopValue(body, "tools", encTools)
	// Drop output_config.effort on swapped turns (see package comment above);
	// remove output_config altogether if effort was its only field.
	if rawOC, foundOC, ok := topMember(nb, "output_config"); ok && foundOC && len(rawOC) > 0 && !isJSONNull(rawOC) {
		trimmed := withoutTopMember(rawOC, "effort")
		if !bytes.Equal(trimmed, rawOC) {
			if isEmptyJSONObject(trimmed) {
				nb = withoutTopMember(nb, "output_config")
			} else {
				nb = withTopValue(nb, "output_config", trimmed)
			}
		}
	}
	return nb, true
}

// deepseekReplayedCardsOut removes client tool_use blocks (excluding
// advisorTool) whose id starts with "srvtoolu_", along with their paired
// tool_result blocks (and any message left empty), on requests to DeepSeek's
// own Anthropic API. Native server blocks (server_tool_use,
// web_search_tool_result, web_fetch_tool_result) are kept unchanged because
// DeepSeek accepts them when replayed by official Anthropic clients (3/3).
//
// Relay clients such as Kelivo (1.3.9) replay previous-turn DeepSeek server
// cards as client tool_use/tool_result pairs named search_web / web_fetch with
// their original srvtoolu_ds_* ids. DeepSeek rejects srvtoolu_* client ids
// with 400, and merely renaming srvtoolu_ -> toolu_ breaks turn 2 whenever
// client tools are present: live testing on deepseek-flash (thinking on, no
// effort, one client tool) showed 0/8 native web tool use and 5/8 calls to
// undeclared search_web/web_fetch when keeping renamed pairs, versus 7/7
// native web tool use and 0 undeclared calls when dropping the pairs (matching
// ownCardsOut's "The pair is nothing, as the card it was is").
//
// Runs after ownCardsOut (which strips magpie's own cards for every provider;
// since both drop srvtoolu_ pairs, their order commutes on DeepSeek) and
// applies regardless of settings.SearchFetch because history may still carry
// replayed srvtoolu_ pairs after the switch is turned off.
func deepseekReplayedCardsOut(p provider.Provider, to provider.Protocol, body []byte) []byte {
	if !isDeepSeekOwnAnthropic(p, to) {
		return body
	}
	gone := map[string]bool{}
	return dropSrvBlocks(body, func(bl srvBlock) bool {
		switch bl.Type {
		case "tool_use":
			if bl.Name == advisorTool || !strings.HasPrefix(bl.ID, srvtoolPrefix) {
				return false
			}
			gone[bl.ID] = true
			return true
		case "tool_result":
			return gone[bl.ToolUseID]
		}
		return false
	})
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func isEmptyJSONObject(raw []byte) bool {
	b := trimJSON(raw)
	if len(b) < 2 || b[0] != '{' || b[len(b)-1] != '}' {
		return false
	}
	return len(trimJSON(b[1:len(b)-1])) == 0
}
