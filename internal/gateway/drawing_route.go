package gateway

import (
	"cmp"
	"net/http"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

func (server *Server) drawingModel(request *http.Request, id string) (provider.Provider, string, bool) {
	if agentOf(request) != "codex" || strings.Contains(id, "/") {
		barred := barredFor(heldAs(request))
		p, model, ok := resolveDrawing(id, barred...)
		if !ok && request.Header.Get(codexImageTurn) != "" && !strings.Contains(id, "/") {
			// Codex under the name of the app that runs it (Lody): its
			// image tool names a gpt-image model whatever the user has, so
			// Settings' image model draws, as below (#6346)
			if selected, on := drawer(); on {
				return resolveDrawing(selected, barred...)
			}
		}
		return p, model, ok
	}
	preferred, group := server.codexDrawingProvider(request)
	if group != "" && GroupDraws(group) {
		// the turn's routing group has an image model of its own: Codex
		// draws on it, on the provider the user put it there with, not on
		// a chat member's provider or Settings' pick (changqiu4890 on
		// Discord)
		return resolveDrawing(group)
	}
	if preferred != "" {
		if matched, err := provider.Find(preferred); err == nil && matched.On() && !matched.DecideOnly() {
			for _, model := range Drawers(*matched) {
				if model.ID == id {
					return *matched, id, true
				}
			}
			if drawsFamily(*matched, id) {
				return *matched, drawnAs(*matched, id), true
			}
		}
	}
	if selected, ok := drawer(); ok {
		return resolveDrawing(selected)
	}
	return provider.Provider{}, "", false
}

// codexImageTurn is the header Codex's image tool names its turn in (from
// 2026-07-30 on, codex-rs ext/image-generation/src/backend.rs). An app that
// runs Codex under a name of its own sends it too.
const codexImageTurn = "x-codex-image-turn-id"

// codexImageFormat is the response_format of a /v1/images request that
// names none: b64_json for Codex's image tool, which reads nothing else and
// told the model that drawing failed ("missing field `b64_json`") for an
// image its vendor answered by URL (#7898). The tool is known by
// codexImageTurn; one from before it, by Codex asking for a bare
// gpt-image model, the only ones the tool names. "" for anyone else, who
// gets what the vendor answers.
func codexImageFormat(r *http.Request, model string) string {
	if r.Header.Get(codexImageTurn) != "" ||
		strings.HasPrefix(model, codexDrawerFamily) && !strings.Contains(model, "/") && agentOf(r) == "codex" {
		return "b64_json"
	}
	return ""
}

func drawingTurnID(id string) string {
	id = strings.TrimSpace(id)
	if len(id) > 128 || strings.ContainsAny(id, "\r\n\t") {
		return ""
	}
	return id
}

// codexDrawingProvider is the provider that served the Codex turn an
// image tool call is of, and the routing group the turn asked for, if it
// did.
func (server *Server) codexDrawingProvider(request *http.Request) (string, string) {
	rawTurn := strings.TrimSpace(request.Header.Get(codexImageTurn))
	turn := drawingTurnID(rawTurn)
	session := sessionOf(request.Header)
	if rawTurn != "" && turn == "" || turn == "" && session == "" {
		return "", ""
	}
	caller := codexTurnKey(request, callerOf(request).agent)
	server.trace.mu.Lock()
	defer server.trace.mu.Unlock()
	for index := len(server.trace.routes) - 1; index >= 0; index-- {
		route := server.trace.routes[index]
		if route.imageCaller != caller || route.Kind != "" && route.Kind != "luna_reserve" {
			continue
		}
		if turn != "" && route.imageTurn != turn || session != "" && route.Session != session {
			continue
		}
		group := ""
		if route.Group != nil {
			group = cmp.Or(route.Group.Ref, provider.GroupPrefix+route.Group.ID)
		}
		if route.Done && (route.Status >= 400 || route.Error != "") {
			// a failed turn served nothing; its group is still the user's
			return "", group
		}
		return route.imageProvider, group
	}
	return "", ""
}
