package gateway

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// DeepSeek's own Anthropic API runs Anthropic's standard web_search_20250305
// as a plain search that never opens a page. When the DeepSeek provider's own
// switch (provider.Provider.NativeFetch, "Web fetch in native search", default
// off, completely independent of global settings.SearchFetch) is on, eligible
// deepseek-flash search turns read pages using DeepSeek's own capabilities:
//
//  1. Client-tool-free turns with thinking enabled swap web_search* for
//     DeepSeek's native web tools (deepseek_web_search and deepseek_read_url),
//     which search, open pages, and read pasted links on DeepSeek's side. Both
//     are declared together matching DeepSeek's official Messages example
//     (type + name), and never alongside web_search_20250305, other server
//     tools (DeepSeek rejects mixing them with 400), or any client tool.
//  2. Turns with client tools (top-level or deferred tool_addition definitions
//     promoted by withoutDeferredTools) or with thinking off stay on standard
//     web_search_20250305 and leave relay so searchReply can offer web_fetch
//     backed solely by DeepSeek's Fetch API (POST /v1/tools/fetch with the
//     provider's own key). DeepSeek turns never use magpie's own fetch or
//     settings.PageReader and never fall back to them on error.
//
// Root cause (measured directly against api.deepseek.com on deepseek-flash):
// DeepSeek's native web tools never appear in the model's function list.
// Asking deepseek-flash directly to list its tools (3 runs each): native web
// tools alone -> "no tools"; native + get_time -> only get_time; native + a
// Kelivo assistant's 8 local tools -> only those 8; standard
// web_search_20250305 + get_time -> web_search and get_time. Without client
// tools and with thinking on, DeepSeek runs chat search mode and searches
// reliably (12/12 across 3 prompts; 20/20 with page opens; 16/16 each across
// 4 prompts with output_config.effort omitted, low, high, and max). With
// thinking off and no client tools, native web tools searched 10/10 but opened
// 0/4 found pages (DeepSeek docs: non-thinking only reads pasted links),
// whereas standard web_search_20250305 + web_fetch opened 4/4 (10/10 overall).
// With any client tool, native web tools mostly stop searching (3 prompts x 4
// = 12 runs each: 0/12 baseline + get_time, 0/12 thinking without budget /
// adaptive / tool_choice auto / English / Chat / Responses / client tool first
// / omitting name, 1/7/5/9 of 12 with effort low/medium/high/max, 7/12 and
// 9/12 with system prompt), whereas standard web_search_20250305 + web_fetch
// backed by DeepSeek Fetch API succeeded 40/40 (and 20/20 plain search, 8/8
// Kelivo turn 2, 6/6 native-turn-1 -> client-tool-turn-2, 111/111 Fetch API).
//
// Only top-level "tools" is spliced on swapped turns; output_config and
// every other byte of the request stay untouched.
//
// See https://api-docs.deepseek.com/guides/web_tools/,
// https://api-docs.deepseek.com/guides/search/, and
// https://api-docs.deepseek.com/guides/anthropic_api/.

var (
	deepseekWebSearchTool = json.RawMessage(`{"type":"deepseek_web_search","name":"deepseek_web_search"}`)
	deepseekReadURLTool   = json.RawMessage(`{"type":"deepseek_read_url","name":"deepseek_read_url"}`)
)

// isDeepSeekOwnAnthropic reports whether p targets DeepSeek's own Anthropic
// API directly (not an account sign-in, not a plugin, host == api.deepseek.com).
func isDeepSeekOwnAnthropic(p provider.Provider, to provider.Protocol) bool {
	return to == provider.Anthropic && p.DeepSeekOwnAnthropic()
}

// isServerBlock is a block an upstream's own server tool wrote
// (ServerBlock): only DeepSeek's own Anthropic API gets one back
// (Request.serverBlocks).
func isServerBlock(p Part) bool { return p.Kind == ServerBlock }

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

// anthropicThinkingOn reports whether an Anthropic Messages body has thinking
// enabled (type "enabled" or "adaptive").
func anthropicThinkingOn(body []byte) (on bool, ok bool) {
	rawThink, foundThink, ok := topMember(body, "thinking")
	if !ok {
		return false, false
	}
	if !foundThink || len(rawThink) == 0 || isJSONNull(rawThink) {
		return false, true
	}
	var th struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(rawThink, &th) == nil && (th.Type == "enabled" || th.Type == "adaptive") {
		return true, true
	}
	return false, true
}

type deepseekToolsScan struct {
	hasClientTools bool
	hasClientFetch bool
}

// scanDeepSeekAnthropicTools inspects an Anthropic Messages body's tools,
// tool_choice, and deferred tool_addition blocks (promoted by
// withoutDeferredTools in forwardOnce). Returns ok=false if the request is
// ineligible for DeepSeek native web tools and DeepSeek Fetch API web_fetch
// (no web_search* server tool, domain-scoped search, non-auto tool_choice,
// another server tool alongside web_search, or invalid JSON).
func scanDeepSeekAnthropicTools(body []byte) (deepseekToolsScan, bool) {
	var scan deepseekToolsScan
	if !bodyHas(body, "web_search") {
		return scan, false
	}
	rawTools, foundTools, ok := topMember(body, "tools")
	if !ok || !foundTools || len(rawTools) == 0 || isJSONNull(rawTools) {
		return scan, false
	}
	// Only an omitted/null or auto tool_choice allows DeepSeek's server tools;
	// none, any, or a forced specific tool must stay untouched.
	if rawTC, foundTC, ok := topMember(body, "tool_choice"); !ok {
		return scan, false
	} else if foundTC && len(rawTC) > 0 && !isJSONNull(rawTC) {
		var tc struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(rawTC, &tc) != nil || tc.Type != "auto" {
			return scan, false
		}
	}
	var tools []json.RawMessage
	if json.Unmarshal(rawTools, &tools) != nil || len(tools) == 0 {
		return scan, false
	}
	hasWebSearch := false
	for _, raw := range tools {
		var tl struct {
			Type           string          `json:"type"`
			Name           string          `json:"name"`
			InputSchema    json.RawMessage `json:"input_schema"`
			AllowedDomains []string        `json:"allowed_domains"`
			BlockedDomains []string        `json:"blocked_domains"`
		}
		if json.Unmarshal(raw, &tl) != nil {
			return scan, false
		}
		hasSchema := len(tl.InputSchema) > 0 && !isJSONNull(tl.InputSchema)
		isServer := tl.Type != "" && tl.Type != "custom" && !hasSchema
		if isServer {
			if strings.HasPrefix(tl.Type, "web_search") {
				if len(tl.AllowedDomains) > 0 || len(tl.BlockedDomains) > 0 {
					return scan, false
				}
				hasWebSearch = true
				continue
			}
			// DeepSeek refuses mixing deepseek_web_search / deepseek_read_url
			// with other server tools, and we must not duplicate existing ones.
			return scan, false
		}
		if isClientFetchToolName(tl.Name) {
			scan.hasClientFetch = true
		}
		scan.hasClientTools = true
	}
	if !hasWebSearch {
		return scan, false
	}
	if hasDeferredTools(body) {
		for _, t := range gjson.GetBytes(withoutDeferredTools(body), "tools").Array() {
			typ := t.Get("type").String()
			schema := t.Get("input_schema")
			if typ != "" && typ != "custom" && (!schema.Exists() || schema.Type == gjson.Null) {
				continue
			}
			if isClientFetchToolName(t.Get("name").String()) {
				scan.hasClientFetch = true
			}
			scan.hasClientTools = true
		}
	}
	return scan, true
}

// withDeepSeekWebTools swaps Anthropic's web_search* server tool in an
// Anthropic Messages body for DeepSeek's deepseek_web_search and
// deepseek_read_url when p.NativeFetch is on and all conditions hold (no
// client tools top-level or deferred, and thinking enabled/adaptive). Only
// the top-level "tools" field is spliced so every other byte of body
// (including output_config) stays untouched. Returns (body, false) byte-for-
// byte unchanged when no swap applies. Called after magpie's thinking
// adjustments on both passthrough and translated (buildAnthropic) routes.
func withDeepSeekWebTools(ctx context.Context, p provider.Provider, to provider.Protocol, model string, body []byte) ([]byte, bool) {
	if !p.NativeFetch || searching(ctx) || !deepseekWebToolsModel(p, to, model) {
		return body, false
	}
	scan, ok := scanDeepSeekAnthropicTools(body)
	if !ok || scan.hasClientTools {
		return body, false
	}
	// Without thinking, DeepSeek's native web tools do not open pages found by
	// search; leave thinking-off turns on standard web_search_20250305 so the
	// DeepSeek Fetch API web_fetch path handles page reading.
	thinkingOn, ok := anthropicThinkingOn(body)
	if !ok || !thinkingOn {
		return body, false
	}
	encTools, err := marshalPlain([]json.RawMessage{deepseekWebSearchTool, deepseekReadURLTool})
	if err != nil {
		return body, false
	}
	return withTopValue(body, "tools", encTools), true
}

// deepseekFetchRelay reports whether a relayed Anthropic Messages request to
// DeepSeek should leave relay (passthrough) and enter translate/searchReply so
// magpie can offer web_fetch backed solely by DeepSeek's Fetch API.
//
// Returns false for client-tool-free turns with thinking enabled (which stay on
// passthrough and swap to DeepSeek's native web tools), when p.NativeFetch is
// off, when the client brings its own fetch tool, when domain filters or non-
// auto tool_choice are set, or when magpie is already searching for the route.
func (s *Server) deepseekFetchRelay(ctx context.Context, p provider.Provider, from provider.Protocol, model, upstream string, body []byte) bool {
	if !p.NativeFetch || searching(ctx) || magpieSearches(ctx, p) || !deepseekWebToolsModel(p, from, upstream) {
		return false
	}
	scan, ok := scanDeepSeekAnthropicTools(body)
	if !ok || scan.hasClientFetch {
		return false
	}
	if !scan.hasClientTools {
		thinkingOn, ok := anthropicThinkingOn(body)
		if !ok {
			return false
		}
		if thinkingOn || !s.fits(p.ID, thinkingNeeded(model), from) {
			// Eligible for native web tools swap on passthrough.
			return false
		}
	}
	return true
}

// deepseekFetches reports whether a translated request to DeepSeek's own
// Anthropic API should run in searchReply with a web_fetch tool backed solely
// by DeepSeek's Fetch API while keeping DeepSeek's standard web_search_20250305.
func (s *Server) deepseekFetches(ctx context.Context, p provider.Provider, from, to provider.Protocol, model, upstream string, req *Request, body []byte, magpieSearch bool) bool {
	if magpieSearch || !req.WebSearch || !p.NativeFetch || searching(ctx) || !deepseekWebToolsModel(p, to, upstream) {
		return false
	}
	if req.ToolChoice != "" && req.ToolChoice != "auto" {
		return false
	}
	if clientHoldsFetch(req, from, body) || clientOffersFetch(req, from, body) {
		return false
	}
	hasClientTools := len(req.Tools) > 0 || req.Advisor != ""
	thinkingOn := anthropicBodyThinks(req, upstream) || !s.fits(p.ID, thinkingNeeded(model), to)
	if !hasClientTools && thinkingOn {
		// Client-tool-free thinking turns swap to DeepSeek's native web tools.
		return false
	}
	return true
}

// runDeepSeekFetch reads the page named by a using DeepSeek's Fetch API
// (POST https://api.deepseek.com/v1/tools/fetch) with p's own API key.
// Never falls back to magpie's own fetch or settings.PageReader: failures and
// empty pages are returned directly as tool errors for the model.
func (s *Server) runDeepSeekFetch(ctx context.Context, p provider.Provider, who access.Identity, a fetchArgs) (string, error) {
	raw := strings.TrimSpace(a.URL)
	if raw == "" {
		return "", searchMCPError("web_fetch needs a url")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", searchMCPError("web_fetch reads only http:// and https:// URLs, not " + raw)
	}
	if u.User != nil {
		return "", searchMCPError("web_fetch URL must not contain a username or password")
	}
	if a.Offset < 0 {
		return "", searchMCPError("offset can't be negative")
	}
	limit := a.MaxChars
	if limit <= 0 {
		limit = webFetchChars
	}
	limit = min(limit, webFetchMaxChars)
	release, refused := budget.Reserve(who, int64(len(raw)), "", limitClock())
	if refused != nil {
		return "", refused
	}
	defer release()
	if cur, err := provider.Find(p.ID); err == nil && cur != nil && !cur.NativeFetch {
		return "", searchMCPError("web_fetch isn't available for this turn.")
	}
	if !publicPage(ctx, u) {
		return "", searchMCPError("couldn't fetch " + u.Redacted() + ": it is at a private address (this computer, its network, or a name that resolves to one), which web_fetch doesn't read")
	}
	base, err := url.Parse(p.Base(provider.Anthropic))
	if err != nil || base.Host == "" {
		return "", searchMCPError("Fetch failed: no DeepSeek host configured")
	}
	payload, err := json.Marshal(struct {
		URL string `json:"url"`
	}{URL: u.String()})
	if err != nil {
		return "", searchMCPError("Fetch failed: " + err.Error())
	}
	c, _ := withSearchWire(p.Via(ctx), p.Key)
	req, err := http.NewRequestWithContext(c, http.MethodPost, base.Scheme+"://"+base.Host+"/v1/tools/fetch", bytes.NewReader(payload))
	if err != nil {
		return "", searchMCPError("Fetch failed: " + err.Error())
	}
	// DeepSeek's Fetch API uses standard Bearer authentication, matching Chat.
	if err := p.Sign(c, req, provider.Chat, nil); err != nil {
		return "", searchMCPError("Fetch failed: " + err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgentFor(p, ""))

	scrub := func(msg string) string {
		if p.Key != "" {
			return strings.ReplaceAll(msg, p.Key, provider.MaskSearchKey(p.Key))
		}
		return msg
	}
	logRow := func(start time.Time, found int, logErr error) {
		rec := usage.Record{
			Kind:      kindWebFetch,
			Requested: cmp.Or(p.Name, "DeepSeek"),
			Provider:  p.ID,
			Host:      base.Host,
		}
		if p.Key != "" {
			rec.ProviderKeyID = provider.KeyID(p.Key)
			rec.ProviderKeyName = cmp.Or(p.KeyName, provider.MaskSearchKey(p.Key))
		}
		s.logSearch(c, rec, raw, start, found, logErr)
	}

	start := time.Now()
	res, err := p.Do(s.client, req)
	res = tapSearch(c, req, payload, res)
	if err != nil {
		msg := scrub(err.Error())
		logRow(start, 0, errors.New(msg))
		return "", searchMCPError("Fetch failed: " + msg)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, webFetchRead))
	if err != nil {
		msg := scrub(err.Error())
		logRow(start, 0, errors.New(msg))
		return "", searchMCPError("Fetch failed: " + msg)
	}
	if res.StatusCode != http.StatusOK {
		detail := scrub(provider.APIError(b, http.StatusText(res.StatusCode)))
		msg := fmt.Sprintf("Fetch failed (%d): %s", res.StatusCode, detail)
		logRow(start, 0, searchRefused{status: res.StatusCode, msg: msg})
		return "", searchMCPError(msg)
	}
	var got struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		msg := "Fetch failed: invalid response"
		logRow(start, 0, errors.New(msg))
		return "", searchMCPError(msg)
	}
	if strings.TrimSpace(got.Content) == "" {
		msg := "Fetch failed: empty page content"
		logRow(start, 0, errors.New(msg))
		return "", searchMCPError(msg)
	}
	logRow(start, 1, nil)
	return fetchPart(u.Redacted(), strings.TrimSpace(got.Title), got.Content, a.Offset, limit), nil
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
// applies regardless of p.NativeFetch because history may still carry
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
