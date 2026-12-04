package provider

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/lazyre"
)

// OpenCode's two gateways serve different free models. Zen's free tier
// (…/zen) serves its -free models, big-pickle and the rest models.dev's
// opencode prices at nothing, to OpenCode signed out (the public key,
// OpenCodeAnonymousKey) or holding the user's key; Go (…/zen/go) serves a few of its
// own (beam-free and iceman-contributor-free on 2026-11-02) to a Go key
// alone. Asked a model it doesn't serve, Go answers 400 "Upstream request
// failed: Model is unavailable." before it looks at the key. So a free
// model of Zen's asked on an OpenCode Go provider — what a user who wants
// "OpenCode's free models", as OpenCode serves them signed out, ends up
// with when they add the provider named OpenCode Go (51bit.eth on Discord,
// in Claude Code: every request failed so, and a header of their own
// didn't help) — is asked again at Zen's free tier, which is where OpenCode
// itself asks it, with the user's key as OpenCode holding it sends it
// (opencode_go_zen.go). Refused there too, the refusal says what each
// gateway said and where the model is served.

// openCodeUnavailable is whether b is the refusal OpenCode's gateway
// gives a model it doesn't serve: "Upstream request failed: Model is
// unavailable.", or, since, Go's "Model hy4-flash-free isn't included in
// OpenCode Go. See the models it includes at …" (plugins#1818), for a free
// model it gave Zen's free tier.
func openCodeUnavailable(status int, b []byte) bool {
	if status != http.StatusBadRequest {
		return false
	}
	msg := apiError(b, "")
	return strings.Contains(msg, "Model is unavailable") || OpenCodeNotIncluded(msg)
}

// openCodeNotIncluded is Go's word for a model its plan doesn't include,
// the apostrophe typed either way.
var openCodeNotIncluded = lazyre.New(`(?i)\bmodel \S+ (isn't|isn’t|is not) included in OpenCode\b`)

// OpenCodeNotIncluded says s holds OpenCode Go's refusal of a model its
// plan doesn't include.
func OpenCodeNotIncluded(s string) bool { return openCodeNotIncluded.MatchString(s) }

// openCodeGoToZenFree is the URL at Zen's free tier of a request on proto
// that went to Go's gateway at u, "" when u isn't Go's: …/zen/go/v1/… and
// …/inference/go/v1/… are Zen's …/zen/v1/… asked where OpenCode 2 asks the
// free tier (OpenCodeFreeURL), and Go's inference URLs by API
// (…/inference/go/openai/v1/…) are Zen's beside them.
func openCodeGoToZenFree(u string, proto Protocol) string {
	pu, err := url.Parse(u)
	if err != nil || openCodeGateway(u) != "go" {
		return ""
	}
	seg := strings.SplitN(strings.TrimPrefix(pu.Path, "/"), "/", 3) // zen|inference, go, rest
	rest := ""
	if len(seg) == 3 {
		rest = "/" + seg[2]
	}
	if strings.HasPrefix(rest, "/openai/") || strings.HasPrefix(rest, "/anthropic/") {
		pu.Path = "/inference" + rest
		pu.RawPath = ""
		return pu.String()
	}
	pu.Path = "/zen" + rest
	pu.RawPath = ""
	return OpenCodeFreeURL(pu.String(), proto)
}

// RetryOpenCodeFreeOnZen asks Zen's free tier for a free model p's OpenCode
// Go gateway answered "Model is unavailable" to (req, res), with the user's
// key (the public one when Zen turns it away), and returns what Zen answered when it served
// it. Otherwise res is returned, its message saying where the model is
// served. Any other request or answer is res as it was.
func RetryOpenCodeFreeOnZen(p Provider, proto Protocol, req *http.Request, res *http.Response, do func(*http.Request) (*http.Response, error)) (*http.Response, error) {
	if res == nil || res.StatusCode != http.StatusBadRequest || req.GetBody == nil || openCodeGateway(req.URL.String()) != "go" {
		return res, nil
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	res.Body.Close()
	res.Body = io.NopCloser(bytes.NewReader(b))
	if !openCodeUnavailable(res.StatusCode, b) {
		return res, nil
	}
	body, err := req.GetBody()
	if err != nil {
		return res, nil
	}
	sent, _ := io.ReadAll(body)
	body.Close()
	// read plain: the body went gzipped (OpenCodeCompressed), and goes
	// again to Zen as it went, with its header
	model := gjson.GetBytes(OpenCodePlain(req.Header, sent), "model").String()
	hint := fmt.Sprintf("OpenCode Go doesn't serve %s: pick a model the OpenCode Go provider lists", model)
	zen := openCodeGoToZenFree(req.URL.String(), proto)
	// Go saying its plan doesn't include the model is its word over
	// models.dev's opencode-go, which can still list it as fetched before
	// (hy4-flash-free, plugins#1818)
	free := p.OpenCodeFree(model) || (p.IsOpenCode() && OpenCodeNotIncluded(apiError(b, "")) && zenFreeModel(model))
	if free && zen != "" && proto != Gemini {
		again := req.Clone(req.Context())
		again.Body = io.NopCloser(bytes.NewReader(sent))
		again.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(sent)), nil }
		again.ContentLength = int64(len(sent))
		if u, err := again.URL.Parse(zen); err == nil {
			again.URL = u
			again.Host = u.Host
			// with the OpenCode account, else the user's key, and what
			// OpenCode's Console gives it, as OpenCode asks Zen's free
			// tier (opencode_account.go, opencode_console.go), and
			// signed out when Zen turns it away (RetryZenFreePublic,
			// opencode_go_zen.go)
			OpenCodeFreeAuth(again)
			got, err := do(again)
			if err == nil {
				got, err = RetryZenFreePublic(p, proto, again, got, do)
			}
			said := ""
			switch {
			case err != nil:
				said = err.Error()
			case got.StatusCode < 300:
				res.Body.Close()
				return got, nil
			default:
				gb, _ := io.ReadAll(io.LimitReader(got.Body, 64<<10))
				got.Body.Close()
				said = fmt.Sprintf("%d %s", got.StatusCode, APIError(gb, got.Status))
			}
			hint = fmt.Sprintf("OpenCode Go doesn't serve %s, and OpenCode Zen's free tier didn't serve it either (%s). "+
				"Pick a model the OpenCode Go provider lists, or one of Zen's free models under the OpenCode Zen provider, which needs no key", model, said)
		}
	}
	b = withMessage(b, apiError(b, res.Status)+" — "+hint)
	res.Body = io.NopCloser(bytes.NewReader(b))
	res.ContentLength = int64(len(b))
	if res.Header == nil {
		res.Header = http.Header{}
	}
	res.Header.Set("Content-Length", strconv.Itoa(len(b)))
	return res, nil
}
