package gateway

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// On loopback the gateway takes any token: agents insist on one, and only
// this computer reaches it there. Settings → Network and sharing →
// Advanced → Require a key on this computer too (settings LocalKey,
// `magpie lan localkey on`; mrchi110108 on X) asks one of this computer's
// own callers as well: another account on a shared computer, a container
// on the host's network, any program that can reach 127.0.0.1 but not
// this user's files. A request on loopback is then answered only with the
// local key (LocalKey, made once and kept in magpie's folder, readable by
// this user only; magpie writes it into every agent it connects and sends
// it from its own commands, OwnKey) or an enabled gateway key. What a key
// can't be put on keeps its own proof, as it does from another computer
// (keyless): a page or file magpie handed out with a token or an id of
// its own, the key and join pages, a browser's preflight, an artifact's
// page and its runtime's calls (the page's token), and which magpie
// answers here (GET / and /v1, which every magpie on this computer asks,
// whatever its version, before it takes the port).

// localKeyPrefix starts the local key: neither sk-magpie- (a named gateway
// key's), magpie- (the token with an agent's id after it) nor wsl- (the
// WSL key's).
const localKeyPrefix = "local-"

var localKey struct {
	sync.Mutex
	v, at string // the key, and the file it was read from
}

func localKeyPath() string { return filepath.Join(settings.Dir(), "local-key") }

// LocalKey is the key this computer's callers send the gateway while
// settings ask one of them (KeyHere): made once, kept in magpie's folder,
// readable by this user only. "" when it can't be read or made.
func LocalKey() string {
	localKey.Lock()
	defer localKey.Unlock()
	path := localKeyPath()
	if localKey.v != "" && localKey.at == path {
		return localKey.v
	}
	b, err := os.ReadFile(path)
	if err == nil {
		if k := strings.TrimSpace(string(b)); strings.HasPrefix(k, localKeyPrefix) && len(k) > len(localKeyPrefix)+16 {
			localKey.v, localKey.at = k, path
			return k
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "" // unknown: never written over
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	k := localKeyPrefix + hex.EncodeToString(buf)
	if writeKeyFile(path, k) != nil {
		return ""
	}
	localKey.v, localKey.at = k, path
	return k
}

// LocalKeyMade is the local key when one was made, "" when not: for
// telling whether a key is it without making one.
func LocalKeyMade() string {
	path := localKeyPath()
	localKey.Lock()
	v, at := localKey.v, localKey.at
	localKey.Unlock()
	if v != "" && at == path {
		return v
	}
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return LocalKey()
}

// KeyHere says settings ask a key of this computer's own callers
// (settings.LocalKey). A settings file that can't be read is unknown: a
// key is asked then if one was ever made for it, so a computer that turned
// it on isn't opened by a broken file, and one that never did keeps
// working.
func KeyHere() bool {
	s, err := settings.SharedChecked()
	if err != nil {
		return LocalKeyMade() != ""
	}
	return s.LocalKey
}

// OwnKey is the key a command of magpie's on this computer sends the
// gateway on loopback: the local key while one is asked (KeyHere), the
// gateway's token otherwise.
func OwnKey() string {
	if KeyHere() {
		if k := LocalKey(); k != "" {
			return k
		}
	}
	return Token
}

// OwnKeyFor is OwnKey for an agent whose key names it (TokenFor).
func OwnKeyFor(agent string) string {
	if k := OwnKey(); k != Token {
		return k + "-" + agent
	}
	return TokenFor(agent)
}

// localPathKeyCtx holds the local key a request's path began with
// (takeLocalPathKey).
type localPathKeyCtx struct{}

// takeLocalPathKey is r without the local key its path begins with, which
// is kept for localKeyed: /local-…/backend-api/codex is
// /backend-api/codex. An agent that sends a sign-in of its own as its
// bearer (Codex beside its ChatGPT sign-in) is given the key in the
// address magpie writes for it. A path whose first segment isn't the key
// is left as it is.
func takeLocalPathKey(r *http.Request) *http.Request {
	seg, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if !strings.HasPrefix(seg, localKeyPrefix) {
		return r
	}
	if wslToken(seg, LocalKeyMade()) != Token {
		return r
	}
	r2 := r.Clone(context.WithValue(r.Context(), localPathKeyCtx{}, seg))
	r2.URL.Path = "/" + rest
	if raw := r2.URL.RawPath; raw != "" {
		_, rawRest, _ := strings.Cut(strings.TrimPrefix(raw, "/"), "/")
		r2.URL.RawPath = "/" + rawRest
	}
	r2.RequestURI = r2.URL.RequestURI()
	return r2
}

// LocalKeySegment says seg, one segment of a path, is a local key as
// magpie puts it first in an agent's address (takeLocalPathKey): this
// one's or one made before, so an address with it reads as the gateway's
// own, not a proxy's route.
func LocalKeySegment(seg string) bool {
	k, ok := strings.CutPrefix(seg, localKeyPrefix)
	if !ok || len(k) != 48 {
		return false
	}
	_, err := hex.DecodeString(k)
	return err == nil
}

// HideLocalKey is s, an address magpie wrote, with any local key in its
// path (keyPathAt in internal/agent) shown as "local-…": for text a user
// reads, never for writing.
func HideLocalKey(s string) string {
	for i := 0; ; {
		j := strings.Index(s[i:], "/"+localKeyPrefix)
		if j < 0 {
			return s
		}
		j += i + 1
		end := j + len(localKeyPrefix)
		for end < len(s) && s[end] != '/' && s[end] != '?' {
			end++
		}
		if !LocalKeySegment(s[j:end]) {
			i = end
			continue
		}
		s = s[:j] + localKeyPrefix + "…" + s[end:]
		i = j + len(localKeyPrefix)
	}
}

// WithoutLocalKey is s, an address magpie wrote, without any local key in
// its path: the address as it was before the key was put in.
func WithoutLocalKey(s string) string {
	h := HideLocalKey(s)
	return strings.ReplaceAll(h, "/"+localKeyPrefix+"…", "")
}

// localKeyed is r, from this computer, with the local key it carries (in
// its path, a header or ?key=) put back as the gateway's token, and
// whether it carried it.
func localKeyed(r *http.Request) (*http.Request, bool) {
	k := LocalKeyMade()
	if k == "" {
		return r, false
	}
	if v, _ := r.Context().Value(localPathKeyCtx{}).(string); wslToken(v, k) != "" {
		return keyAsToken(r, k), true
	}
	if !slices.ContainsFunc(callerKeys(r), func(v string) bool { return wslToken(v, k) != "" }) {
		return r, false
	}
	return keyAsToken(r, k), true
}

// keyless: r carries a proof of its own in place of a key, which its
// handler judges (or none is needed for it), so it is answered without a
// key from wherever a key is asked: another computer, or this one while
// a key is asked here too (KeyHere).
func keyless(r *http.Request) bool {
	// a browser's preflight carries no key, and CORS forbids putting
	// one on it: a listed origin's could never pass the key check, so
	// corsGuard answers it (204 and the headers) with nothing behind it
	// reached, while the call it asks after still needs the key (#4931).
	// Any other origin's meets the key check as before: corsGuard passes
	// some on (a page on this computer, the request's own origin, an
	// app's scheme), and a route that takes OPTIONS (Codex's relay, the
	// MCP paths) would serve it with no key.
	if corsPreflight(r) && corsAllowed(r.Header.Get("Origin")) {
		return true
	}
	// the key page itself is the same bytes for everyone, so it is opened
	// before the key it asks for is typed; its data isn't. magpie's CA,
	// too: public, and fetched before the computer asking trusts magpie's
	// https:// (https.go)
	if keyPageOpen(r) || caFileOpen(r) || chatPageOpen(r) {
		return true
	}
	// so is the join page, and its route carries a password, not a key:
	// the handler judges the password, the browser that sent it and how
	// often it is tried (join.go)
	if joinPageOpen(r) || joinAsked(r) {
		return true
	}
	// a link the image server handed out opens with its own token and no
	// key (imageTokenAsked); the handler judges the token, and refuses one
	// that opens nothing as a request without a key
	if imageTokenAsked(r) {
		return true
	}
	// an artifact's page opens by its id (artifactPageAsked)
	if artifactPageAsked(r) {
		return true
	}
	// a CI job's OIDC token traded for a key carries the token, not a key:
	// the handler verifies it, and counts one it refuses against
	// tooManyAuthFails (oidc_keys.go)
	if oidcExchange(r) {
		return true
	}
	// a magpie's proof that it holds a key is asked with none: the handler
	// answers only a key's holder, refuses a browser, and counts an
	// unknown key against tooManyAuthFails (remote_prove.go)
	return proveAsked(r)
}

// keylessHere: r, from this computer while a key is asked here too, needs
// none: keyless, or one only this computer is answered and its handler
// judges by a proof of its own (an artifact page's runtime, with the
// page's token, and the files it was given, by their ids), or it asks
// only which magpie answers (info: GET / and /v1, which every magpie on
// this computer asks before it takes the port, older ones included).
func keylessHere(r *http.Request) bool {
	if keyless(r) {
		return true
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		switch r.URL.Path {
		case "/", "/v1", "/v1/":
			return true
		}
		if strings.HasPrefix(r.URL.Path, artifactBlobPath) {
			return true
		}
	}
	return strings.HasPrefix(r.URL.Path, ArtifactPagePath) && strings.Contains(r.URL.Path, "/"+artifactAPIDir)
}

// keyHereRefusal is what a request from this computer without a key is
// told while one is asked here.
const keyHereRefusal = "magpie asks a key of the apps on this computer too (Settings → Network and sharing → Advanced → Require a key on this computer): send the key magpie wrote into the agents it connected, or an enabled gateway key (Gateway → Gateway keys), as Authorization: Bearer <key> or x-api-key; connect the agent again from magpie to have it written"

// keyHereRefused is keyHereRefusal for r: an app whose key the user pastes
// in it (appkey.go) is told where to copy it, as connecting it again writes
// none.
func keyHereRefused(r *http.Request) string {
	if id := pathAgent(r); HasAppKey(id) {
		name := usage.AgentName(id)
		return "magpie asks a key of the apps on this computer too (Settings → Network and sharing → Advanced → Require a key on this computer): copy " + name + "'s key from its row on magpie's Agents page (Copy key) and paste it in " + name
	}
	return keyHereRefusal
}

// SelfTransport is next (http.DefaultTransport when nil) with the local key
// put on a request of magpie's own to the gateway on this computer's
// loopback while one is asked here (OwnKey): one that names no key of its
// own. Never on another address, which is never handed the local key.
func SelfTransport(next http.RoundTripper) http.RoundTripper {
	if next == nil {
		next = http.DefaultTransport
	}
	return selfTransport{next}
}

type selfTransport struct{ next http.RoundTripper }

func (t selfTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Header.Get("Authorization") == "" && r.Header.Get("x-api-key") == "" && loopbackHost(r.URL.Host) {
		if k := OwnKey(); k != Token {
			r = r.Clone(r.Context())
			r.Header.Set("Authorization", "Bearer "+k)
		}
	}
	return t.next.RoundTrip(r)
}

// OwnURL says raw is an address of this gateway's on this computer's
// loopback (its port, Port), where a request of magpie's own needs the key
// while one is asked here: a Library server a plugin's tools are served at
// (#10253).
func OwnURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !loopbackHost(u.Host) {
		return false
	}
	return u.Port() == Port()
}

// SelfClient is an http.Client for magpie's own requests to the gateway on
// this computer (SelfTransport), with timeout (0: none).
func SelfClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: SelfTransport(nil)}
}

func init() {
	plugin.HostKey = func() string {
		if k := OwnKey(); k != Token {
			return k
		}
		return ""
	}
}

// selfAsks is SelfClient with no timeout, for asks of the magpie serving the
// gateway here that bound their own (their context's).
var selfAsks = SelfClient(0)
