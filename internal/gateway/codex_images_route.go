package gateway

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// codexDrawsWhereSet draws Codex's own image tool call (/images/generations
// and /images/edits at /backend-api/codex) where settings.CodexImages
// says: on the provider the conversation's turn went to, or on the image
// model picked for it, rather than on the ChatGPT sign-in, whose image
// allowance it spent while the turns went to a relay (kaitalinq on
// Discord). A provider reached with an API key is sent the call at its
// own API (the native route), as Codex sent it: Codex's User-Agent and
// its own headers (codexClientHeader), never its ChatGPT token or
// account id, with the model mapped to the provider's as drawingModel
// maps it. A relay that serves official Codex clients alone refuses
// magpie's images API but draws this one. Any other provider draws
// through magpie's images API. False leaves the call to the ChatGPT
// accounts as before: nothing set, the turn on them, or nothing found to
// draw with, which the log says.
func (s *Server) codexDrawsWhereSet(w http.ResponseWriter, r *http.Request, rest string, body []byte) bool {
	to := settings.Shared().CodexImages
	if to == "" {
		return false
	}
	if !strings.Contains(r.Header.Get("Content-Type"), "json") {
		log.Printf("codex images: the call isn't JSON; drawn on the ChatGPT accounts as before")
		return false
	}
	asked := modelOf(body)
	if asked == "" {
		asked = "gpt-image-2"
	}
	p, model, why := s.codexImagesTarget(r, to, asked)
	if model == "" {
		if why != "" {
			log.Printf("codex images: %s; drawn on the ChatGPT accounts as before", why)
		}
		return false
	}
	body = withModel(body, model)
	// the resolution Settings set, where Codex names no size (it asks
	// "auto" every time): the images API draws at it, the native route is
	// asked its size
	tier := codexAskedTier(body)
	if nativeKeyed(p) && !nativeHeld(access.Caller(r.Context())) {
		if raw, ok := codexImagesNativePath(p, rest); ok {
			at := NativePath + p.ID + "/" + raw
			set := func(r2 *http.Request) {
				r2.SetPathValue("provider", p.ID)
				r2.SetPathValue("path", raw)
			}
			if size := imagesAPISize(p, model, drawing{Tier: tier, Images: codexPictures(body)}); tier != "" && size != "" {
				// a provider that turns that size away is asked once more
				// as Codex asked it (tierTry)
				try := newTierTry(w)
				s.native(try, codexImagesRequest(r, at, withString(body, "size", size), set))
				if !try.refused {
					return true
				}
			}
			s.native(w, codexImagesRequest(r, at, body, set))
			return true
		}
	}
	if tier != "" {
		body = withString(body, "resolution", tier)
	}
	r2 := codexImagesRequest(r, "/v1"+rest, withModel(body, p.ID+"/"+model), nil)
	// magpie's images API is asked as the agent asks it: with Codex's
	// own headers, never its ChatGPT sign-in
	s.imagesWithDefaultFormat(rest == "/images/edits", "b64_json")(w, r2)
	return true
}

// codexImagesTarget is the provider and its own name of the image model
// Codex's call for asked is drawn with under to, settings.CodexImages:
// the conversation's turn's provider for CodexImagesSession, as
// drawingModel finds it, or the image model picked. A model of "" leaves
// the call where it went, with why when the log should say it.
func (s *Server) codexImagesTarget(r *http.Request, to, asked string) (provider.Provider, string, string) {
	if to != settings.CodexImagesSession {
		p, model, ok := resolveDrawing(to)
		if !ok || !drawsModel(p, model) {
			return provider.Provider{}, "", fmt.Sprintf("the image model %s isn't served now", to)
		}
		return p, model, ""
	}
	preferred, group := s.codexDrawingProvider(r)
	if group != "" && GroupDraws(group) {
		if p, model, ok := resolveDrawing(group); ok {
			return p, model, ""
		}
	}
	switch preferred {
	case "":
		return provider.Provider{}, "", "no turn of this conversation's was found to follow"
	case "codex":
		// the turn went to the ChatGPT accounts: so does its image
		return provider.Provider{}, "", ""
	}
	found, err := provider.Find(preferred)
	if err != nil || !found.On() || found.DecideOnly() {
		return provider.Provider{}, "", fmt.Sprintf("the conversation's provider %s isn't on", preferred)
	}
	p := *found
	if slices.ContainsFunc(Drawers(p), func(m catalog.Model) bool { return m.ID == asked }) {
		return p, asked, ""
	}
	if drawsFamily(p, asked) {
		return p, drawnAs(p, asked), ""
	}
	return provider.Provider{}, "", fmt.Sprintf("the conversation's provider %s has no image model %s", p.Name, asked)
}

// codexImagesNativePath is the path, after p's host, Codex's call at rest
// (/images/generations, /images/edits) goes to on p's own API: under the
// path of the base its key is sent to (/v1/images/generations at
// https://relay/v1, /backend-api/codex/images/edits at a Codex backend
// relay).
func codexImagesNativePath(p provider.Provider, rest string) (string, bool) {
	b, err := url.Parse(p.Base(nativeProto(p)))
	if err != nil || b.Host == "" {
		return "", false
	}
	return strings.TrimPrefix(strings.TrimSuffix(b.EscapedPath(), "/")+rest, "/"), true
}

// codexImagesRequest is Codex's call r at path with body, carrying Codex's
// own headers alone (codexClientHeader): its User-Agent, originator,
// session and x-codex-*/x-openai-* ones, never its Authorization (the
// ChatGPT token or the key Codex was given), its chatgpt-account-id or
// its attestation.
func codexImagesRequest(r *http.Request, path string, body []byte, set func(*http.Request)) *http.Request {
	r2 := r.Clone(r.Context())
	r2.URL.Path, r2.URL.RawPath, r2.URL.RawQuery = path, "", ""
	r2.RequestURI = ""
	h := http.Header{}
	for k, vs := range r.Header {
		if codexClientHeader(k) {
			h[k] = slices.Clone(vs)
		}
	}
	if a := r.Header.Get("Accept"); a != "" {
		h.Set("Accept", a)
	}
	h.Set("Content-Type", "application/json")
	r2.Header = h
	r2.Body = io.NopCloser(bytes.NewReader(body))
	r2.ContentLength = int64(len(body))
	if set != nil {
		set(r2)
	}
	return r2
}
