package provider

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/lazyre"
)

// A relay can serve only the agents its plan is sold for, and tell them by
// the headers they send: "This account only allows Codex official
// clients", "only accessible via the official Claude CLI". The gateway
// lets those headers go on to a provider reached with a key, as the agent
// sent them (gateway.go: fromCodex, fromClaudeCode), so the agent's own
// requests are served, while a test request, magpie's own, was turned away
// and said the provider didn't work (耍赖天都爱 on Discord). A test can be
// asked as one of them asks instead (TestAs): on the API that agent's
// requests go to, streamed as they are, with the headers the gateway last
// let through for it.
//
// Claude Code's are never made up: they are the ones a Claude Code request
// that came through this magpie had, and they go to a relay alone, never to
// Anthropic's own API or a cloud's, nor to a signed-in account. Until
// Claude Code has come through, a test as it says so. Codex's, until Codex
// has come through, are the ones a ChatGPT account's requests are made with
// (codexSign).

// The clients a test can be asked as.
const (
	ClientCodex      = "codex"
	ClientClaudeCode = "claude-code"
)

type testClientKey struct{}

// TestAs is ctx with Test and TestModels asking as client asks ("" as
// magpie does).
func TestAs(ctx context.Context, client string) context.Context {
	return context.WithValue(ctx, testClientKey{}, client)
}

func testClient(ctx context.Context) string {
	c, _ := ctx.Value(testClientKey{}).(string)
	return c
}

// clientProto is the API client's requests go to, of those p speaks: Codex
// asks on Responses, else Chat Completions; Claude Code on Anthropic's
// Messages alone.
func clientProto(client string, speaks []Protocol) Protocol {
	want := []Protocol{Responses, Chat}
	if client == ClientClaudeCode {
		want = []Protocol{Anthropic}
	}
	for _, pr := range want {
		if slices.Contains(speaks, pr) {
			return pr
		}
	}
	return ""
}

// TestsAs says why p can't be tested as client asks ("" when it can).
func (p *Provider) TestsAs(client string) string {
	switch client {
	case "":
		return ""
	case ClientCodex, ClientClaudeCode:
	default:
		return "no such client \"" + client + "\": codex or claude-code"
	}
	if p.Account != nil || p.DecideOnly() {
		return "a signed-in account is asked as its own client already"
	}
	if p.IsOpenCode() || p.IsCline() || p.IsKilo() {
		return "its requests are asked as its own client already"
	}
	if p.IsVertex() && client == ClientCodex {
		// Google's own endpoints, as Claude Code's are below: its chat
		// completions serve the partner models alone
		return "a test is asked as Codex only of a relay"
	}
	var buf [6]Protocol
	if clientProto(client, p.speaksTo(buf[:0])) == "" {
		if client == ClientClaudeCode {
			return "it has no Anthropic endpoint, where Claude Code's requests go"
		}
		return "it has no Responses or Chat Completions endpoint, where Codex's requests go"
	}
	if client == ClientClaudeCode {
		h := HostOf(p.Base(Anthropic))
		if strings.HasSuffix(h, "anthropic.com") || strings.HasSuffix(h, "googleapis.com") || p.IsBedrock() || p.IsAzure() {
			return "a test is asked as Claude Code only of a relay"
		}
		if clientShape(ClientClaudeCode) == nil {
			return errNotSeen
		}
	}
	return ""
}

// clientShapes are the headers the gateway last let through for each
// client, kept in client-shapes.json beside the providers so a test from
// the CLI has them too, and the client_metadata Codex's last Responses
// body went on with (codexMetadataEntry). written is the part of each that
// is the same on every request of the client's (shapeKey), as it was last
// noted, so a request that differs from the last only in its conversation
// writes nothing (#3394). waiting is what was noted and not yet written,
// for path: this process reads it from there (clientShape).
var clientShapes struct {
	sync.Mutex
	written map[string]string // by path and client
	path    string
	waiting map[string]http.Header // by client, nil when nothing waits
	timer   *time.Timer
}

// clientShapesFlushAfter is how long a shape noted waits before the file
// is written: what is noted meanwhile goes in the same write. Two of a
// client's computers, or versions, using one gateway (a `magpie serve` on
// 0.0.0.0) differ in their User-Agent or Codex's installation, so each
// request after the other's wrote the file, fsynced and renamed, again
// (abcd___1 on Discord: 303 GB written in 17 days). A test from the CLI
// asks with them up to a minute late; FlushClientShapes, as the gateway
// ends, loses nothing. 0 in a test binary, the file written at once.
var clientShapesFlushAfter = writeBehind(clientShapesWindow)

// clientShapesWindow is clientShapesFlushAfter outside a test binary.
const clientShapesWindow = time.Minute

func clientShapesPath() string {
	return filepath.Join(filepath.Dir(Path()), "client-shapes.json")
}

// codexMetadataEntry is the entry client-shapes.json keeps Codex's client_metadata
// under, in the file's header shape (its JSON the one value of
// Client_metadata), so a magpie that reads the file as headers alone reads
// it as it did.
const codexMetadataEntry = ClientCodex + " body"

// conversationHeader is a header, or a member of Codex's client_metadata,
// that is one conversation's or turn's own: its session, thread or turn, a
// request id, the Codex window it came from.
func conversationHeader(k string) bool {
	k = strings.ToLower(k)
	for _, s := range []string{"session", "thread", "conversation", "turn", "request-id", "window"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

// keptHeader is one of client's headers a test may ask with at all: not
// what signs a request, a retry's count, the betas or the kind of call (a
// subagent's) one request alone asked, Codex's Luna Reserve, nor the
// Responses Lite marker, which a test's body, not Lite, would belie.
func keptHeader(k string) bool {
	k = strings.ToLower(k)
	for _, s := range []string{"authorization", "api-key", "attestation", "subagent", "luna-reserve", "retry-count", "responses-lite"} {
		if strings.Contains(k, s) {
			return false
		}
	}
	return k != "anthropic-beta"
}

// shapeHeader is one of client's headers that is the same on each of its
// requests: kept, and no conversation's own. One that differs between two
// of the client's windows would write the file again on each of their
// requests (#3394).
func shapeHeader(k string) bool {
	return keptHeader(k) && !conversationHeader(k)
}

// SawClient notes the headers the gateway let go on as client sent them,
// for a test asked as client to ask with, and Codex's client_metadata, the
// member of the Responses body it let go on (meta; nil when it went on in
// another API). Claude Code's are those that are the same on each of its
// requests. Codex's are all it let through, a conversation's own too,
// which a test asks with made anew (codexConversation): a relay that serves
// Codex alone asks a request for them, as sub2api's "only allows Codex
// official clients" asks for an x-codex- header, and can ask for the
// session, the thread and client_metadata's window and installation
// (char1es_lu on X).
func SawClient(client string, h http.Header, meta []byte) {
	shape := http.Header{}
	for k, vs := range h {
		if len(vs) == 0 || !keptHeader(k) || client != ClientCodex && conversationHeader(k) {
			continue
		}
		shape[http.CanonicalHeaderKey(k)] = slices.Clone(vs)
	}
	if shape.Get("User-Agent") == "" {
		return
	}
	var body http.Header
	if client == ClientCodex {
		body = metadataShape(meta)
	}
	path := clientShapesPath()
	hk, bk := path+"\x00"+client, path+"\x00"+codexMetadataEntry
	clientShapes.Lock()
	defer clientShapes.Unlock()
	if clientShapes.written == nil {
		clientShapes.written = map[string]string{}
	}
	hs, bs := shapeKey(shape), shapeKey(body)
	if w, ok := clientShapes.written[hk]; ok && w == hs && (body == nil || clientShapes.written[bk] == bs) {
		return
	}
	if clientShapes.path != path {
		// what waited for another folder (a test's HOME before this
		// one's) isn't written: that isn't magpie's now
		clientShapes.path, clientShapes.waiting = path, nil
	}
	if clientShapes.waiting == nil {
		clientShapes.waiting = map[string]http.Header{}
	}
	clientShapes.waiting[client] = shape
	if body != nil {
		clientShapes.waiting[codexMetadataEntry] = body
	}
	clientShapes.written[hk] = hs
	if body != nil {
		clientShapes.written[bk] = bs
	}
	if clientShapesFlushAfter <= 0 {
		flushClientShapesLocked()
		return
	}
	if clientShapes.timer == nil {
		clientShapes.timer = time.AfterFunc(clientShapesFlushAfter, func() { flushClientShapesAt(path) })
	}
}

// ClientSeen is whether client's headers are kept (SawClient).
func ClientSeen(client string) bool { return clientShape(client) != nil }

// FlushClientShapes writes the shapes noted and not yet written: as the
// gateway ends, so the CLI and the next start have them.
func FlushClientShapes() {
	clientShapes.Lock()
	defer clientShapes.Unlock()
	flushClientShapesLocked()
}

// flushClientShapesAt is the flush set for the file at path: one set for
// another folder writes nothing here.
func flushClientShapesAt(path string) {
	clientShapes.Lock()
	defer clientShapes.Unlock()
	if clientShapes.path == path {
		flushClientShapesLocked()
	}
}

// flushClientShapesLocked writes what waits into the file, over what the
// file holds of the same clients only; called under clientShapes. A write
// that fails is tried again as the next shape is noted.
func flushClientShapesLocked() {
	if clientShapes.timer != nil {
		clientShapes.timer.Stop() // this is the write it was set for
		clientShapes.timer = nil
	}
	path, waiting := clientShapes.path, clientShapes.waiting
	clientShapes.waiting = nil
	if len(waiting) == 0 || path != clientShapesPath() {
		return
	}
	m := readClientShapes(path)
	for k, h := range waiting {
		m[k] = h
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	if writeFileAtomic(path, b) != nil {
		for k := range waiting {
			delete(clientShapes.written, path+"\x00"+k) // noted again, and written, at its next request
		}
	}
}

// waitingShape is client's shape noted and not yet written to the file at
// path, nil when none waits.
func waitingShape(path, client string) http.Header {
	clientShapes.Lock()
	defer clientShapes.Unlock()
	if clientShapes.path != path {
		return nil
	}
	return clientShapes.waiting[client].Clone()
}

// metadataShape is Codex's client_metadata, the JSON object meta, as
// client-shapes.json keeps it: without the Lite marker a websocket turn
// repeats there (additional_tools.go), and nil when there is none.
func metadataShape(meta []byte) http.Header {
	var m map[string]json.RawMessage
	if len(meta) == 0 || json.Unmarshal(meta, &m) != nil {
		return nil
	}
	for k := range m {
		if strings.Contains(strings.ToLower(k), "responses_lite") {
			delete(m, k)
		}
	}
	if len(m) == 0 {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return http.Header{"Client_metadata": {string(b)}}
}

// shapeKey is the part of a shape that is the same on each of the client's
// requests: every name it has, and the values of those that are no
// conversation's own (a header's, or client_metadata's members).
func shapeKey(h http.Header) string {
	if h == nil {
		return ""
	}
	var parts []string
	for k, vs := range h {
		if k == "Client_metadata" && len(vs) == 1 {
			var m map[string]json.RawMessage
			if json.Unmarshal([]byte(vs[0]), &m) == nil {
				for mk, mv := range m {
					if conversationHeader(mk) {
						parts = append(parts, "body."+mk)
					} else {
						parts = append(parts, "body."+mk+"="+string(mv))
					}
				}
				continue
			}
		}
		if conversationHeader(k) {
			parts = append(parts, k)
		} else {
			parts = append(parts, k+"="+strings.Join(vs, "\x00"))
		}
	}
	slices.Sort(parts)
	return strings.Join(parts, "\n")
}

func readClientShapes(path string) map[string]http.Header {
	m := map[string]http.Header{}
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &m)
	}
	if m == nil {
		m = map[string]http.Header{}
	}
	return m
}

// shapeParses counts client-shapes.json's parses (a test reads it).
var shapeParses atomic.Int64

// clientShape is the headers last seen from client, nil when it hasn't
// come through. The file is parsed once until it changes: /api/providers
// asks it of every relay a list shows, and read anew each time it was a
// sixth of the list's CPU. A copy goes out, as a request's headers take
// it.
func clientShape(client string) http.Header {
	path := clientShapesPath()
	if h := waitingShape(path, client); h != nil {
		return h // newer than the file's
	}
	m, err := filememo.Read("client-shapes", path, func(b []byte) (map[string]http.Header, error) {
		shapeParses.Add(1)
		m := map[string]http.Header{}
		json.Unmarshal(b, &m)
		return m, nil
	})
	if err != nil {
		return nil
	}
	return m[client].Clone()
}

// codexMetadata is the client_metadata Codex's last Responses body went on
// with, nil when none has come through.
func codexMetadata() map[string]json.RawMessage {
	vs := clientShape(codexMetadataEntry)["Client_metadata"]
	var m map[string]json.RawMessage
	if len(vs) != 1 || json.Unmarshal([]byte(vs[0]), &m) != nil || len(m) == 0 {
		return nil
	}
	return m
}

// testConversation is a conversation of Codex's a test is asked in: the
// headers Codex's requests went on with through the gateway and the
// client_metadata of their body, each id of their conversation, turn and
// window made anew, consistently, as a new conversation of Codex's has
// its own; the installation's stays.
type testConversation struct {
	header  http.Header
	meta    map[string]json.RawMessage
	session string
	whole   bool
}

type testConversationKey struct{}

// uuidPattern is a UUID, as Codex writes its ids.
var uuidPattern = lazyre.New(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// turnStarted is when the turn x-codex-turn-metadata tells of began.
var turnStarted = lazyre.New(`("turn_started_at_unix_ms"\s*:\s*)\d+`)

// codexConversation is a test's conversation as Codex: in the headers and
// client_metadata last seen from Codex when it has come through, else in
// those a ChatGPT account's requests are made with (codexSign), and a
// session, thread and window where they had none (a file an older magpie
// wrote).
func codexConversation(whole bool) *testConversation {
	shape := clientShape(ClientCodex)
	if shape == nil {
		shape = http.Header{}
		shape.Set("Version", codexClientHeaders(shape, codexVersion()))
	}
	meta := codexMetadata()
	install := shape.Get("X-Codex-Installation-Id")
	if s, ok := jsonString(meta["x-codex-installation-id"]); ok && s != "" {
		install = s
	}
	if install == "" {
		// the turn's metadata names it too, where Codex's body hasn't
		// come through (to Chat Completions alone)
		var turn struct {
			Installation string `json:"installation_id"`
		}
		json.Unmarshal([]byte(shape.Get("X-Codex-Turn-Metadata")), &turn)
		install = turn.Installation
	}
	ids := map[string]string{} // by the id it was, lower-cased
	now := strconv.FormatInt(time.Now().UnixMilli(), 10)
	anew := func(s string) string {
		s = uuidPattern.ReplaceAllStringFunc(s, func(u string) string {
			l := strings.ToLower(u)
			if strings.EqualFold(u, install) {
				return u
			}
			if n, ok := ids[l]; ok {
				return n
			}
			n := randomUUID()
			if l[14] == '7' {
				n = uuidV7() // Codex's session and turn ids are time-ordered
			}
			ids[l] = n
			return n
		})
		return turnStarted.ReplaceAllString(s, "${1}"+now)
	}
	c := &testConversation{header: http.Header{}, whole: whole}
	for k, vs := range shape {
		vs = slices.Clone(vs)
		if conversationHeader(k) {
			for i := range vs {
				vs[i] = anew(vs[i])
			}
		}
		c.header[k] = vs
	}
	if len(meta) > 0 {
		c.meta = map[string]json.RawMessage{}
		for k, v := range meta {
			if s, ok := jsonString(v); ok && conversationHeader(k) {
				v, _ = json.Marshal(anew(s))
			}
			c.meta[k] = v
		}
	}
	c.session = c.header.Get("Session-Id")
	if c.session == "" {
		c.session = c.header.Get("Session_id")
	}
	if c.session == "" {
		c.session, _ = jsonString(c.meta["session_id"])
	}
	if c.session == "" {
		c.session = uuidV7()
		for _, k := range []string{"Session-Id", "Thread-Id", "X-Client-Request-Id"} {
			c.header.Set(k, c.session)
		}
	}
	if c.header.Get("X-Codex-Window-Id") == "" {
		c.header.Set("X-Codex-Window-Id", c.session+":0")
	}
	if c.meta == nil {
		if install == "" {
			install = magpieInstallation()
		}
		c.meta = map[string]json.RawMessage{}
		for k, v := range map[string]string{
			"session_id":              c.session,
			"thread_id":               c.header.Get("Thread-Id"),
			"x-codex-window-id":       c.header.Get("X-Codex-Window-Id"),
			"x-codex-installation-id": install,
		} {
			if v != "" {
				c.meta[k], _ = json.Marshal(v)
			}
		}
	}
	return c
}

func jsonString(v json.RawMessage) (string, bool) {
	var s string
	if len(v) == 0 || json.Unmarshal(v, &s) != nil {
		return "", false
	}
	return s, true
}

// magpieInstallation is the installation a test as Codex names before
// Codex has come through: the same on each test of this magpie's, as
// Codex's own is on each of its conversations, and none of the user's
// Codex.
func magpieInstallation() string {
	b := sha256.Sum256([]byte("magpie test as codex\x00" + clientShapesPath()))
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// uuidV7 is a time-ordered (version 7) UUID, as Codex makes its session,
// thread and turn ids.
func uuidV7() string {
	var b [16]byte
	rand.Read(b[:])
	ms := uint64(time.Now().UnixMilli())
	for i := range 6 {
		b[i] = byte(ms >> (40 - 8*i))
	}
	b[6] = (b[6] & 0x0f) | 0x70
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// clientHeaders puts client's headers on a test request: for Codex, its
// test's conversation's (codexConversation); for Claude Code, those last
// seen from it.
func clientHeaders(ctx context.Context, client string, h http.Header) {
	if client == ClientCodex {
		c, _ := ctx.Value(testConversationKey{}).(*testConversation)
		if c == nil {
			c = codexConversation(false)
		}
		for k, vs := range c.header {
			h[k] = slices.Clone(vs)
		}
		// as the gateway asks a Codex request it relays: JSON alone
		// where it asks the provider whole
		if c.whole {
			h.Set("Accept", "application/json")
		} else {
			h.Set("Accept", "application/json, text/event-stream")
		}
		return
	}
	for k, vs := range clientShape(client) {
		h[k] = vs
	}
	h.Set("Accept", "application/json, text/event-stream")
}

// asClient is a test body asked as client asks, and ctx with the
// conversation it is asked in: streamed, as both agents ask every
// request, unless the gateway asks the provider whole (AsksWhole,
// Routing's Streaming switch off); and as Codex, in a conversation of its
// own (codexConversation), which on Responses is not kept and names its
// session as Codex's body does, in client_metadata and the
// prompt_cache_key.
func asClient(ctx context.Context, client string, proto Protocol, body string, whole bool) (context.Context, string) {
	var c *testConversation
	if client == ClientCodex {
		c = codexConversation(whole)
		ctx = context.WithValue(ctx, testConversationKey{}, c)
	}
	var m map[string]any
	if json.Unmarshal([]byte(body), &m) != nil {
		return ctx, body
	}
	if !whole {
		m["stream"] = true
	}
	if c != nil && proto == Responses {
		m["store"] = false
		m["client_metadata"] = c.meta
		m["prompt_cache_key"] = c.session
	}
	b, err := json.Marshal(m)
	if err != nil {
		return ctx, body
	}
	return ctx, string(b)
}

// errNotSeen is TestsAs's answer for Claude Code before it has come through.
const errNotSeen = "no Claude Code request has come through magpie yet: run Claude Code through magpie once, then test again"

// TestClients is the clients p's models can be tested as, each with why
// it can't be yet ("" when it can): those whose API p has, of a provider
// reached with a key; Claude Code only of a relay.
func (p *Provider) TestClients() map[string]string {
	if p.ModelTest() != "" {
		return nil
	}
	out := map[string]string{}
	for _, c := range []string{ClientCodex, ClientClaudeCode} {
		if why := p.TestsAs(c); why == "" || why == errNotSeen {
			out[c] = why
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
