package gateway

// Codex counts a conversation's context as the last reply's reported
// usage plus its own estimate of the encrypted reasoning items before the
// last turn boundary (an agent message is one), unless the reply says its
// usage counts them already: the x-reasoning-included header, read by its
// presence alone (codex-rs 0.177.1: codex-api sse/responses.rs over HTTP;
// over a WebSocket on the upgrade's reply alone, for every request on that
// socket, responses_websocket.rs connect_websocket; core history.rs
// get_total_token_usage). A relay that keeps every turn's reasoning
// counts it in its input tokens and sends no such header, so Codex counted
// that reasoning twice: a 700k window compacted at 210k reported
// (210262 + 419829 estimated + 454 > 630000, #9984, #8822).
//
// magpie says it for an upstream that says so itself: a Responses reply
// whose response names reasoning.context "all_turns", the setting under
// which the Responses API keeps earlier turns' reasoning in the context it
// counts (Codex sends no context outside Responses Lite, and the API's
// default, current_turn, drops it). What each provider's model last said
// is kept in reasoning-included.json, for the first turn after a restart
// to be counted as the ones before it were. A reply naming another
// context, a reasoning object naming none (the default, current_turn) or
// a translated reply takes the claim back; a reply with no reasoning
// object leaves what was known. A ChatGPT account's turns say what the
// backend's own reply says (heardReplyFor passes its header on), and its
// conversation's socket upgrade says the backend's last word, kept here.
//
// On Codex's socket the upgrade's reply carries it for the conversation
// (its thread, codexThreadOf) as its last turn went, as kept here.
// A turn that ends with magpie's claim for it not what the upgrade said
// (a new conversation's first turn, a model switched to or from such a
// relay) closes the socket once it has ended, and Codex opens another for
// its next request (is_closed, "connection_closed"), whose upgrade says it
// as it is now.

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/steady"
)

// reasoningIncludedHeader is the header Codex reads.
const reasoningIncludedHeader = "X-Reasoning-Included"

// reasonedCap bounds the conversations and the models kept.
const reasonedCap = 512

// reasonedFile is reasoning-included.json: whether each provider's model
// ("<provider>/<model>") last said its usage counts every turn's
// reasoning, and the model each Codex conversation's last turn went to.
type reasonedFile struct {
	Models  map[string]reasonedModel  `json:"models,omitempty"`
	Threads map[string]reasonedThread `json:"threads,omitempty"`
}

type reasonedModel struct {
	All bool  `json:"all"`
	At  int64 `json:"at"`
}

type reasonedThread struct {
	Model string `json:"model"` // "" for a turn magpie says nothing of
	At    int64  `json:"at"`
}

var reasoned struct {
	sync.Mutex
	from   string // the file f was read from: a test's new HOME reads its own
	f      reasonedFile
	unread bool // the file is there and couldn't be read: not written over
	// writes are one at a time, outside the lock the lookups take
	write sync.Mutex
}

func reasonedPath() string {
	return filepath.Join(filepath.Dir(provider.Path()), "reasoning-included.json")
}

// reasonedLoad reads the file once per path. Called with reasoned held.
func reasonedLoad() {
	path := reasonedPath()
	if path == reasoned.from {
		return
	}
	reasoned.from, reasoned.f, reasoned.unread = path, reasonedFile{}, false
	b, err := os.ReadFile(path)
	if err != nil {
		reasoned.unread = !os.IsNotExist(err)
		return
	}
	var f reasonedFile
	if json.Unmarshal(b, &f) != nil {
		reasoned.unread = true
		return
	}
	reasoned.f = f
}

// reasonedSave writes what is known now, through a temp file, for this
// user alone. Not over a file that couldn't be read.
func reasonedSave() {
	reasoned.write.Lock()
	defer reasoned.write.Unlock()
	reasoned.Lock()
	if reasoned.unread {
		reasoned.Unlock()
		return
	}
	path := reasoned.from
	b, err := json.Marshal(reasoned.f)
	reasoned.Unlock()
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	target, err := edit.Target(path) // a symlink stays, its target written
	if err != nil {
		return
	}
	tmp := target + ".magpie-tmp"
	if os.WriteFile(tmp, b, 0o600) != nil {
		return
	}
	if steady.Rename(tmp, target) != nil {
		os.Remove(tmp)
	}
}

// trimOldest drops the entries longest unused past reasonedCap.
func trimOldest[V any](m map[string]V, at func(V) int64) {
	if len(m) <= reasonedCap {
		return
	}
	keys := slices.Collect(maps.Keys(m))
	slices.SortFunc(keys, func(a, b string) int { return int(at(m[a]) - at(m[b])) })
	for _, k := range keys[:len(m)-reasonedCap] {
		delete(m, k)
	}
}

func reasonedKey(p provider.Provider, model string) string { return p.ID + "/" + model }

// reasonedAll is whether the provider's model, by its key, last said its
// usage counts every turn's reasoning.
func reasonedAll(key string) bool {
	if key == "" {
		return false
	}
	reasoned.Lock()
	defer reasoned.Unlock()
	reasonedLoad()
	return reasoned.f.Models[key].All
}

// reasonedThreadSays is whether the Codex conversation's last turn went to
// a model whose usage counts every turn's reasoning: what the upgrade of
// its socket says.
func reasonedThreadSays(thread string) bool {
	if thread == "" {
		return false
	}
	reasoned.Lock()
	defer reasoned.Unlock()
	reasonedLoad()
	t, ok := reasoned.f.Threads[thread]
	return ok && t.Model != "" && reasoned.f.Models[t.Model].All
}

// reasonedHeard keeps what a reply said of its context, and the model the
// conversation's turn went to; written when either changed.
func reasonedHeard(thread, key string, said *bool) {
	now := time.Now().Unix()
	changed := false
	reasoned.Lock()
	reasonedLoad()
	f := &reasoned.f
	if said != nil && key != "" {
		if old, ok := f.Models[key]; !ok || old.All != *said {
			changed = true
		}
		if f.Models == nil {
			f.Models = map[string]reasonedModel{}
		}
		f.Models[key] = reasonedModel{All: *said, At: now}
		trimOldest(f.Models, func(v reasonedModel) int64 { return v.At })
	}
	if thread != "" {
		if old, ok := f.Threads[thread]; !ok || old.Model != key {
			changed = true
		}
		if f.Threads == nil {
			f.Threads = map[string]reasonedThread{}
		}
		f.Threads[thread] = reasonedThread{Model: key, At: now}
		trimOldest(f.Threads, func(v reasonedThread) int64 { return v.At })
	}
	reasoned.Unlock()
	if changed {
		reasonedSave()
	}
}

// reasonedFor is whether magpie speaks for a Codex turn's usage on p at
// all: a Responses request of Codex's, to anything but a ChatGPT account,
// whose backend says it itself.
func reasonedFor(r *http.Request, agent string, from provider.Protocol, p provider.Provider) bool {
	return codexAsked(r, agent, from) && (p.Account == nil || p.Account.Agent != "codex")
}

// codexAsked is whether a request is a Responses request of Codex's, the
// only one whose conversation reasoning-included.json keeps.
func codexAsked(r *http.Request, agent string, from provider.Protocol) bool {
	return from == provider.Responses && (agent == "codex" || fromCodex(r.Header))
}

// saidHeader is whether the try's reply has header k, once it is settled.
func (h *holdWriter) saidHeader(k string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.header.Get(k) != ""
}

// claimReasoning puts the header on a Codex try's reply when the
// candidate's model said, the last time, that its usage counts every
// turn's reasoning: as a note, which goes with an early keepalive too.
func claimReasoning(hw *holdWriter, r *http.Request, agent string, from provider.Protocol, c *candidate) {
	if !reasonedFor(r, agent, from, c.p) {
		return
	}
	if reasonedAll(reasonedKey(c.p, c.model)) {
		hw.note(reasoningIncludedHeader, "true")
	} else {
		hw.unnote(reasoningIncludedHeader)
	}
}

// heardReasoning keeps what a Codex try's answer said of its context: a
// Responses reply's reasoning.context (usage.reasoningContext), or a
// translated one's nothing; on a ChatGPT account, whether the backend's
// reply said the header itself (backendSaid, passed on to Codex by
// heardReplyFor). A conversation's own turn (ownTurn) notes the model it
// went to, and the socket it came on what magpie says now.
func heardReasoning(r *http.Request, agent, kind string, from provider.Protocol, c *candidate, to provider.Protocol, u Usage, backendSaid bool) {
	// another client's conversation is none of Codex's: each new one,
	// noted, wrote the whole file again, and a gateway serving agents that
	// send a session header wrote it on nearly every request
	if !codexAsked(r, agent, from) {
		return
	}
	thread := ""
	if ownTurn(kind) {
		thread = codexThreadOf(r.Header)
	}
	if c.p.Account != nil && c.p.Account.Agent == "codex" {
		// the backend says it on the HTTP reply, which Codex over HTTP is
		// passed; Codex's socket to magpie reads it on the upgrade alone,
		// so it is kept as a relay's word is, for the next upgrade of the
		// conversation to say it (Mashiro77777777 on X)
		key := reasonedKey(c.p, c.model)
		reasonedHeard(thread, key, &backendSaid)
		if t, ok := r.Context().Value(reasonedTurnKey{}).(*reasonedTurn); ok && ownTurn(kind) {
			t.set(backendSaid)
		}
		return
	}
	if !reasonedFor(r, agent, from, c.p) {
		if thread != "" {
			reasonedHeard(thread, "", nil)
		}
		return
	}
	key := reasonedKey(c.p, c.model)
	var said *bool
	switch {
	case to != provider.Responses:
		said = new(bool)
	case u.reasoningContext != "":
		all := u.reasoningContext == "all_turns"
		said = &all
	}
	reasonedHeard(thread, key, said)
	if t, ok := r.Context().Value(reasonedTurnKey{}).(*reasonedTurn); ok && ownTurn(kind) {
		t.set(reasonedAll(key))
	}
}

// codexThreadOf is the Codex thread a request is of: thread-id, which it
// sends with x-client-request-id the same, on each request and on its
// socket's upgrade. Its session-id is the root's on a thread it spawned
// (responses_session_id), so a spawned thread on another model is told
// apart. Else the session, for a client that sends neither.
func codexThreadOf(h http.Header) string {
	for _, k := range []string{"Thread-Id", "X-Client-Request-Id"} {
		if v := strings.TrimSpace(h.Get(k)); v != "" {
			return v[:min(len(v), 128)]
		}
	}
	return sessionOf(h)
}

// ownTurn is whether a Codex call of kind is a turn of a conversation's
// own: its main thread's, or a thread it spawned (collab_spawn, a thread
// and a socket of its own), not a side call that may go elsewhere.
func ownTurn(kind string) bool { return kind == "" || kind == "collab_spawn" }

type reasonedTurnKey struct{}

// reasonedTurn is what magpie says of a socket turn's usage once it has
// been answered, for the socket to hold its upgrade's word to.
type reasonedTurn struct {
	mu   sync.Mutex
	told bool
	all  bool
}

func (t *reasonedTurn) set(all bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.told, t.all = true, all
}

func (t *reasonedTurn) said() (all, told bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.all, t.told
}

func withReasonedTurn(ctx context.Context, t *reasonedTurn) context.Context {
	return context.WithValue(ctx, reasonedTurnKey{}, t)
}
