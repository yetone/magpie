package gateway

// The thinking levels of a gateway key (key_levels.go) in the model lists it
// is given, and on the two routes whose requests never meet serve: a vendor's
// own API (native.go) and a Realtime session (realtime.go).

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// keyLevelsListed is shown with the levels the caller's key may use alone. shown
// is shared and read only, so what changes is a copy.
func keyLevelsListed(r *http.Request, shown []provider.Entry) []provider.Entry {
	held := access.Caller(r.Context()).Efforts
	if held.Open() {
		return shown
	}
	shown = slices.Clone(shown)
	for i := range shown {
		e := &shown[i]
		e.DefaultEffort = held.Fit(e.DefaultEffort, e.Efforts)
		e.Efforts, e.Shared = held.Of(e.Efforts), held.Of(e.Shared)
	}
	return shown
}

// levelsTag is tag, a model list's, for a caller whose key's levels change
// what the list says: a Codex holding one list asks again for another.
func levelsTag(ctx context.Context, tag string) string {
	if held := access.Caller(ctx).Efforts; !held.Open() {
		return tag + ".levels-" + held.Min + "-" + held.Max
	}
	return tag
}

// nativePathModel is the model a Gemini path names and where it is in it:
// models/<model>:generateContent, under whatever base.
func nativePathModel(path string) (model string, from, to int) {
	i := strings.LastIndex("/"+path, "/models/")
	if i < 0 {
		return "", 0, 0
	}
	model = provider.GeminiPathModel("/" + path[i:])
	if model == "" {
		return "", 0, 0
	}
	from = i + len("models/")
	return model, from, strings.LastIndexByte(path, ':')
}

// nativePathRead is path, escaped as its caller liked, as the vendor reads
// it: "models/m%3AgenerateContent", "%6dodels/m:generateContent" and
// "models/m:generateContent/" are one path.
func nativePathRead(path string) string {
	as, err := url.PathUnescape(path)
	if err != nil {
		return path // nativeTarget refuses it
	}
	segs := strings.FieldsFunc(as, func(c rune) bool { return c == '/' })
	return (&url.URL{Path: strings.Join(segs, "/")}).EscapedPath()
}

// nativePathWithinKeyLevels is path with the model it names at a level the
// calling key may use, for one whose id says its level (sentIDFor).
func nativePathWithinKeyLevels(ctx context.Context, p provider.Provider, path string) string {
	held := keyLevels(ctx)
	if held.Open() {
		return path
	}
	read := nativePathRead(path)
	model, from, to := nativePathModel(read)
	if model == "" {
		return path
	}
	id := p.LevelMember(model, held.Fit)
	if id == model {
		return path
	}
	if m, a, b := nativePathModel(path); m == model {
		read, from, to = path, a, b // the rest of it stays as it was escaped
	}
	return read[:from] + url.PathEscape(id) + read[to:]
}

// nativeWithinKeyLevels is body, JSON for the path of p's own API, within
// the calling key's levels, and the model it names. On a path whose API
// magpie knows it is held as that API's request is anywhere, and each
// request of a batch as itself. On any other the levels it names in words
// magpie reads are held, and nothing is added to it: what else it may take
// isn't known. A file of requests (OpenAI's batches) is no body of a
// request, and goes as it came.
func (s *Server) nativeWithinKeyLevels(ctx context.Context, p provider.Provider, path, model string, body []byte) ([]byte, string) {
	held := keyLevels(ctx)
	if held.Open() {
		return body, model
	}
	path = nativePathRead(path)
	if id := p.LevelMember(model, held.Fit); model != "" && id != model {
		body, model = rewriteModel(body, id), id
	}
	named := model // the one the body names, "" for a path's
	if model == "" {
		model, _, _ = nativePathModel(path)
	}
	proto, each := provider.Chat, ""
	switch {
	case strings.HasSuffix(path, "chat/completions"):
	case strings.HasSuffix(path, "responses"):
		proto = provider.Responses
	case strings.HasSuffix(path, "messages"):
		proto = provider.Anthropic
	case strings.HasSuffix(path, ":generateContent"), strings.HasSuffix(path, ":streamGenerateContent"):
		proto = provider.Gemini
	case strings.HasSuffix(path, "messages/batches"):
		proto, each = provider.Anthropic, "params"
	case strings.HasSuffix(path, ":batchGenerateContent"):
		proto, each = provider.Gemini, "request"
	default:
		return s.namedWithinKeyLevels(ctx, body, p, model), named
	}
	if each == "" {
		return s.withinKeyLevels(ctx, proto, body, p, model), named
	}
	var edits []levelEdit
	batchedRequests(body, 0, len(body), each, 0, func(v0, v1 int) {
		one := body[v0:v1]
		if id := modelOf(one); id != "" {
			if at := p.LevelMember(id, held.Fit); at != id {
				one = rewriteModel(one, at)
			}
			one = s.withinKeyLevels(ctx, proto, one, p, modelOf(one))
		} else {
			one = s.withinKeyLevels(ctx, proto, one, p, model)
		}
		edits = append(edits, levelEdit{v0, v1, string(one)})
	})
	return levelsSpliced(body, edits), named
}

// batchedRequests hands each request of a batch, the member named each of
// an item of a "requests" list, to f: Anthropic's requests[].params, and
// Gemini's batch.input_config.requests.requests[].request.
func batchedRequests(body []byte, v0, v1 int, each string, depth int, f func(v0, v1 int)) {
	v0 = skipJSONSpace(body, v0)
	if v0 >= v1 || depth > 6 {
		return
	}
	switch body[v0] {
	case '{':
		eachMemberAt(body[v0:v1], func(k0, k1, a, b int) bool {
			k, ok := keyName(body[v0+k0 : v0+k1])
			switch {
			case !ok:
			case string(k) == each && depth > 1 && body[v0+a] == '{':
				f(v0+a, v0+b)
			case string(k) == "requests", string(k) == "batch", string(k) == "input_config", string(k) == "inputConfig":
				batchedRequests(body, v0+a, v0+b, each, depth+1, f)
			}
			return true
		})
	case '[':
		for i := skipJSONSpace(body, v0+1); i < v1 && body[i] != ']'; {
			end := skipJSONValue(body, i)
			batchedRequests(body, i, end, each, depth+1, f)
			i = skipJSONSpace(body, end)
			if i < v1 && body[i] == ',' {
				i = skipJSONSpace(body, i+1)
			}
		}
	}
}

// realtimeWithinKeyLevels is a client's frame of a Realtime session with the
// level it names (session.reasoning.effort, a response's own, Gemini Live's
// thinkingConfig) within the calling key's. A session that names none thinks
// as its model does: no Realtime model thinks above low unasked.
func (s *Server) realtimeWithinKeyLevels(ctx context.Context, frame []byte, p provider.Provider, model string) []byte {
	if !bodyHas(frame, "effort") && !bodyHas(frame, "hinking") {
		return frame // audio, and most else
	}
	return s.namedWithinKeyLevels(ctx, frame, p, model)
}
