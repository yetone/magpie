package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/plugin"
)

// What OpenCode holding a key sends Zen besides the key (CorrectRoad on X,
// v0.1.5573: OpenCode 2.4.3's request to Zen's free tier, which was
// served, carried x-opencode-org-id; magpie's, refused 429 "Free usage
// limit reached", didn't).
//
// No line of OpenCode's sets that header on a chat request (2.4.3 and
// 2.4.4, packages/core/src/session/model-request.ts). It comes from the
// OpenCode Console: OpenCode holding a credential for its opencode
// integration (an OpenCode account signed in, or a key saved for it) asks
// GET {console}/api/v2/config with it (plugin/provider/opencode.ts,
// fetchConfig) every five minutes, and the providers that answer names
// are layered under the user's own config ("Its providers authenticate
// with, and only exist for, that connection", config/integration.ts), so
// a header the Console gives the opencode provider goes on each of its
// requests (model.ts, Provider.mergeHeaders). A key's Console request
// carries the key alone: x-org-id goes only with an account's orgID
// (console-access.ts). OpenCode signed out, or holding a Go key saved for
// OpenCode Go alone, asks no Console and sends "public" and no such
// header (testdata/opencode-2.4.4-credentials.json).
//
// So a request magpie signs with the user's own key to Zen's free tier
// (zenFreeTier) asks the Console's config with that key, as OpenCode
// holding it does, and carries the x- headers its opencode provider
// names (OpenCodeFreeAuth). The answer is kept per key for five minutes,
// as OpenCode keeps it, and asked again in the background past that. A
// Console that answers no such provider, refuses the key or can't be
// reached adds nothing, and the request goes as it did. Asked again
// signed out (RetryZenFreePublic), the request carries none of them.
// OpenCode retries no refusal with "public", a 429 included, so neither
// does magpie past the key refusals it already took.

// openCodeConsoleServer is the Console OpenCode asks
// (ConsoleAccess.defaultServer).
var openCodeConsoleServer = openCodeConsoleDefault

const openCodeConsoleDefault = OpenCodeConsole

// openCodeConsoleEvery is how long a Console answer is kept (OpenCode's
// pollInterval).
const openCodeConsoleEvery = 5 * time.Minute

// openCodeConsoleWait bounds one Console request (fetchConfig's timeout).
const openCodeConsoleWait = 5 * time.Second

// openCodeConsoleDo sends a Console request: through Bun's fetch, as
// OpenCode's own goes, where Bun can be had, else Go's (a var for tests).
var openCodeConsoleDo = func(ctx context.Context, method, url string, h map[string]string, body []byte) (*http.Response, error) {
	if hasBun() {
		res, err := bunFetch(ctx, plugin.FetchRequest{Provider: zenBunProvider, Bare: true, URL: url, Method: method, Headers: h, Body: body})
		if err == nil || hasBun() {
			return res, err
		}
	}
	return openCodeConsoleGo(ctx, method, url, h, body)
}

// openCodeConsoleGo sends a Console request through Go's client.
func openCodeConsoleGo(ctx context.Context, method, url string, h map[string]string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytesReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range h {
		req.Header.Set(k, v)
	}
	return Keyed(http.DefaultClient).Do(req)
}

type openCodeConsoleEntry struct {
	key     string            // sha256 of the key alone, whatever the org
	headers map[string]string // what the Console's opencode provider names, nil for none
	at      time.Time         // when it was last asked, zero before it is
	asking  bool
	ready   chan struct{} // closed once the first ask is answered
}

var openCodeConsoleKeys struct {
	sync.Mutex
	m map[string]*openCodeConsoleEntry // openCodeConsoleID of the key and org → its answer
}

// OpenCodeConsoleForTests points the Console, its sign-in included, at
// url, asked through Go's client, with no answer kept, and returns what
// puts it back.
func OpenCodeConsoleForTests(url string) (restore func()) {
	server, do := openCodeConsoleServer, openCodeConsoleDo
	openCodeConsoleServer, openCodeConsoleDo = url, openCodeConsoleGo
	openCodeConsoleClear()
	return func() { openCodeConsoleServer, openCodeConsoleDo = server, do; openCodeConsoleClear() }
}

func openCodeConsoleClear() {
	openCodeConsoleKeys.Lock()
	openCodeConsoleKeys.m = nil
	openCodeConsoleKeys.Unlock()
}

// openCodeConsoleForget drops what the Console gave key, with any org: an
// account's token once a refresh or sign-out replaced it.
func openCodeConsoleForget(key string) {
	if key == "" {
		return
	}
	k := openCodeConsoleKeyID(key)
	openCodeConsoleKeys.Lock()
	defer openCodeConsoleKeys.Unlock()
	for id, e := range openCodeConsoleKeys.m {
		if e.key == k {
			delete(openCodeConsoleKeys.m, id)
		}
	}
}

// openCodeSentKey is the user's key req is signed with, "" for none or
// OpenCode's public one.
func openCodeSentKey(req *http.Request) string {
	k, _ := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	if k == "" {
		k = req.Header.Get("x-api-key")
	}
	if k = strings.TrimSpace(k); k == OpenCodeAnonymousKey {
		return ""
	}
	return k
}

// OpenCodeFreeAuth signs a request to Zen's free tier as OpenCode signs
// it. With an OpenCode account signed in (opencode_account.go), the
// account's access token goes in place of the key, with the headers the
// Console gives the token and the account's org. Else, signed with the
// user's own key, it carries the headers the Console gives that key, as
// OpenCode holding the key sends them. A header req has already stays as
// it is. Any other request is left alone, a paid one with its key.
func OpenCodeFreeAuth(req *http.Request) {
	if req == nil || !zenFreeTier(req) {
		return
	}
	key, org := openCodeSentKey(req), ""
	if access, o, ok := openCodeAccountToken(req.Context()); ok {
		openCodeSignWith(req, access)
		key, org = access, o
	}
	if key == "" {
		return
	}
	for k, v := range openCodeConsoleFor(req.Context(), key, org) {
		if req.Header.Get(k) == "" {
			req.Header.Set(k, v)
		}
	}
}

// openCodeConsoleStrip takes off h the headers the Console gave key, for
// a request asked again signed out.
func openCodeConsoleStrip(h http.Header, key string) {
	if key == "" {
		return
	}
	// with any org: an account's token is asked with its org
	kid := openCodeConsoleKeyID(key)
	var names []string
	openCodeConsoleKeys.Lock()
	for _, e := range openCodeConsoleKeys.m {
		if e.key == kid {
			for k := range e.headers {
				names = append(names, k)
			}
		}
	}
	openCodeConsoleKeys.Unlock()
	for _, k := range names {
		h.Del(k)
	}
}

func openCodeConsoleKeyID(key string) string {
	s := sha256.Sum256([]byte(key))
	return hex.EncodeToString(s[:])
}

func openCodeConsoleID(key, org string) string {
	s := sha256.Sum256([]byte(key + "\x00" + org))
	return hex.EncodeToString(s[:])
}

// openCodeConsoleFor is what the Console's opencode provider names for
// key, with an account's org: the kept answer, asked first when there is none (waiting at most
// openCodeConsoleWait), and again in the background once it is older
// than openCodeConsoleEvery. A test binary never asks the real Console.
func openCodeConsoleFor(ctx context.Context, key, org string) map[string]string {
	if openCodeConsoleTestOnly() {
		return nil
	}
	id := openCodeConsoleID(key, org)
	openCodeConsoleKeys.Lock()
	if openCodeConsoleKeys.m == nil {
		openCodeConsoleKeys.m = map[string]*openCodeConsoleEntry{}
	}
	e := openCodeConsoleKeys.m[id]
	first := e == nil
	if first {
		e = &openCodeConsoleEntry{key: openCodeConsoleKeyID(key), ready: make(chan struct{})}
		openCodeConsoleKeys.m[id] = e
	}
	ask := !e.asking && (first || time.Since(e.at) >= openCodeConsoleEvery)
	if ask {
		e.asking = true
	}
	ready := e.ready
	openCodeConsoleKeys.Unlock()
	if ask {
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), openCodeConsoleWait)
			defer cancel()
			got, ok := openCodeConsoleAsk(ctx, key, org)
			openCodeConsoleKeys.Lock()
			if ok || e.at.IsZero() {
				e.headers = got // a failed ask keeps the last answer
			}
			e.at, e.asking = time.Now(), false
			select {
			case <-e.ready:
			default:
				close(e.ready)
			}
			openCodeConsoleKeys.Unlock()
		}()
	}
	select {
	case <-ready:
	case <-ctx.Done():
		return nil
	case <-time.After(openCodeConsoleWait):
	}
	openCodeConsoleKeys.Lock()
	defer openCodeConsoleKeys.Unlock()
	return e.headers
}

// openCodeConsoleAsk asks the Console's config with key as OpenCode does
// (fetchConfig: Accept JSON, the key or an account's token as bearer,
// the account's org as x-org-id, OpenCode's User-Agent),
// and returns the x- headers its opencode provider names. ok is false
// when the Console couldn't be asked or answered past a refusal (a 5xx,
// an unreadable body), so the last answer is kept; a refusal or a 404 is
// an answer of none.
func openCodeConsoleAsk(ctx context.Context, key, org string) (map[string]string, bool) {
	h := map[string]string{
		"accept":        "application/json",
		"authorization": "Bearer " + key,
		"user-agent":    OpenCodeUserAgent(),
	}
	if org != "" {
		h["x-org-id"] = org
	}
	res, err := openCodeConsoleDo(ctx, http.MethodGet, strings.TrimSuffix(openCodeConsoleServer, "/")+"/api/v2/config", h, nil)
	if err != nil {
		return nil, false
	}
	defer res.Body.Close()
	if res.StatusCode >= 500 {
		return nil, false
	}
	if res.StatusCode != http.StatusOK {
		return nil, true
	}
	var got struct {
		Providers map[string]struct {
			Headers map[string]any `json:"headers"`
		} `json:"providers"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&got) != nil {
		return nil, false
	}
	var out map[string]string
	for k, v := range got.Providers["opencode"].Headers {
		s, _ := v.(string)
		k = strings.ToLower(strings.TrimSpace(k))
		if !openCodeConsoleHeader(k, s) {
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[k] = s
		if len(out) == 8 {
			break
		}
	}
	return out, true
}

// openCodeConsoleHeader says the Console's header k: v is one to send: an
// x- name of token characters, not one OpenCode itself sets per request
// (OpenCodeClient's), and a short value of printable characters.
func openCodeConsoleHeader(k, v string) bool {
	if !strings.HasPrefix(k, "x-") || len(k) > 64 || v == "" || len(v) > 256 {
		return false
	}
	switch k {
	case "x-opencode-client", "x-opencode-project", "x-opencode-session", "x-opencode-session-id",
		"x-session-affinity", "x-session-id", "x-opencode-parent-session-id", "x-parent-session-id", "x-api-key":
		return false
	}
	for _, c := range k {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	for _, c := range v {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}
