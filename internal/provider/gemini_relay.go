package provider

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/catalog"
)

// A custom provider's Gemini URL may be a relay's rather than Google's
// (#9764, tao12345666333: GMI Cloud's https://api.gmi-serving.com/v1beta).
// Google's own Gemini API reads the model from the path and the key from
// x-goog-api-key, and its requests stay exactly as they were. A relay is
// given what Google ignores but a relay may need:
//
//   - the model in the body as well as the path: GMI answered every
//     request that named none "400 Missing model". It is the model the
//     path names (GeminiPathModel), as the reporter's sidecar put it in.
//   - its key as Authorization: Bearer when it refuses x-goog-api-key:
//     GMI answers that "401 missing_token". The request is asked once
//     more, at the same URL, with the key as a Bearer token alone, and a
//     relay host that takes it is asked so from then on (RetryGeminiBearer,
//     Sign). Both headers are never sent together: a plain reverse proxy
//     in front of Google passes them on, and Google reads a Bearer token
//     as OAuth and turns the request away ("Expected OAuth 2 access
//     token").

// googleAPIHost is one of Google's own API hosts: the Gemini API's
// generativelanguage.googleapis.com, Vertex AI's aiplatform ones.
func googleAPIHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return host == "googleapis.com" || strings.HasSuffix(host, ".googleapis.com")
}

// GeminiRelay reports whether p's Gemini API is a relay's: a provider of
// keys whose Gemini URL is at a host that isn't Google's. Vertex AI,
// Factory's generate route, a remote magpie (whose Gemini route reads the
// model from the path), OpenCode's (signed as its own SDK signs them) and
// an account's or a plugin's requests, whose vendor's own client says
// what they carry, are none.
func (p *Provider) GeminiRelay() bool {
	if p.Gemini == "" || p.Account != nil || p.IsVertex() || p.IsRemoteMagpie() || p.FactoryGemini() || p.IsOpenCode() {
		return false
	}
	u, err := url.Parse(GeminiAsked(p.Gemini))
	return err == nil && u.Hostname() != "" && !googleAPIHost(u.Hostname())
}

// GeminiPathModel is the model a path under a Gemini base names, as
// GeminiPath writes it (/models/{model}:{method}, a query after it),
// unescaped: "" for a path that names none.
func GeminiPathModel(path string) string {
	path, _, _ = strings.Cut(path, "?")
	m, ok := strings.CutPrefix(path, "/models/")
	if !ok {
		return ""
	}
	// a model id may hold a colon (an Ollama tag); the method never does
	i := strings.LastIndexByte(m, ':')
	if i <= 0 {
		return ""
	}
	m, err := url.PathUnescape(m[:i])
	if err != nil {
		return ""
	}
	return m
}

// geminiBearers are the relay hosts, by provider id and host, that took a
// provider's key as a Bearer token after refusing it in x-goog-api-key.
// Kept for the process: after a restart the first request learns it again.
var geminiBearers sync.Map

func geminiBearerKey(id string, u *url.URL) string {
	return id + "\x00" + strings.ToLower(u.Host)
}

// geminiBearerAt reports that p's key goes to u as a Bearer token: u is
// a relay's Gemini API that took it so before.
func (p *Provider) geminiBearerAt(u *url.URL) bool {
	if u == nil || !p.GeminiRelay() || googleAPIHost(u.Hostname()) {
		return false
	}
	_, ok := geminiBearers.Load(geminiBearerKey(p.ID, u))
	return ok
}

// RetryGeminiBearer hands on res, the answer to req, which p signed for
// its Gemini API; or, when a relay's Gemini API refused the key in
// x-goog-api-key with a 401, the answer to req asked again at the same
// URL with the key as Authorization: Bearer alone, remembered for the
// host when it takes it. A Bearer refused too hands on the first answer.
// Google's own hosts, and a request whose Authorization or
// x-goog-api-key is the user's own (Headers), are never asked again. do
// sends a request as req was sent.
func RetryGeminiBearer(p Provider, req *http.Request, res *http.Response, do func(*http.Request) (*http.Response, error)) (*http.Response, error) {
	if res == nil || res.StatusCode != http.StatusUnauthorized || p.Key == "" || req.GetBody == nil || !p.GeminiRelay() || googleAPIHost(req.URL.Hostname()) {
		return res, nil
	}
	if req.Header.Get("x-goog-api-key") != p.Key || req.Header.Get("Authorization") != "" {
		return res, nil
	}
	body, err := req.GetBody()
	if err != nil {
		return res, nil
	}
	// the first answer kept to hand on, should the Bearer be refused too
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	res.Body.Close()
	res.Body = io.NopCloser(bytes.NewReader(b))
	again := req.Clone(req.Context())
	again.Body = body
	again.Header.Del("x-goog-api-key")
	again.Header.Set("Authorization", "Bearer "+p.Key)
	got, err := do(again)
	if err != nil {
		return res, nil
	}
	if got.StatusCode == http.StatusUnauthorized || got.StatusCode == http.StatusForbidden {
		got.Body.Close()
		return res, nil
	}
	geminiBearers.Store(geminiBearerKey(p.ID, req.URL), true)
	return got, nil
}

// geminiListAuth is how p's Gemini API at base is asked for its models:
// a relay's as its requests are signed, and asked again as a Bearer token
// when it refuses x-goog-api-key, learned as RetryGeminiBearer learns it.
// Google's own is the zero value, x-goog-api-key alone.
func (p Provider) geminiListAuth(base string) catalog.GeminiAuth {
	u, err := url.Parse(base)
	if err != nil || !p.GeminiRelay() || googleAPIHost(u.Hostname()) {
		return catalog.GeminiAuth{}
	}
	return catalog.GeminiAuth{
		Bearer:  p.geminiBearerAt(u),
		Retry:   true,
		Learned: func() { geminiBearers.Store(geminiBearerKey(p.ID, u), true) },
	}
}

// ForgetGeminiBearers forgets every relay host learned to take a Bearer
// token, for tests.
func ForgetGeminiBearers() { geminiBearers.Clear() }
