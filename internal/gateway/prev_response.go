package gateway

import (
	"bufio"
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// A Responses client may send only a turn's new input and name the
// response it follows (previous_response_id), as OpenAI's own API lets it
// (kevinzhow on X: every request carried the whole conversation, images
// and all). magpie keeps each response it gave such a client, its input
// and its output, under the response's id, and a request that names one
// is given the conversation whole before anything else reads it: a
// translation, a hook, the masking. A provider that keeps responses itself
// (prevKeeps), and answered the one named, is sent the new input alone
// after its own id, so what it holds isn't sent again.
//
// What is kept is the client's own form, before masking: the conversation
// it is given back into goes through the masking as every request does.
// It is kept in memory alone, bounded (prevCap) and for prevTTL, under the
// caller's gateway key (prevScope): one key never reads another's.
// A client that says store false (Codex over HTTP, whose requests never
// name a previous response: codex-rs/codex-api/src/common.rs keeps
// previous_response_id to its websocket's response.create) has nothing
// kept, but for another magpie asking its turns kept (remote_delta.go).

const (
	prevTTL = 6 * time.Hour
	// prevCap bounds the bytes kept: a turn's history is an earlier
	// turn's items, shared, not copied, and bytes several turns share are
	// counted once, for as long as any of them is kept (prevChunk)
	prevCap = 256 << 20
	// prevCapMin is the smallest cap prevCapForLimit sets under a tight
	// Go memory limit.
	prevCapMin = 1 << 20
	// prevReplyMax is the most of one reply read for its output
	prevReplyMax = 64 << 20
)

type prevKey struct{ scope, id string }

// prevTurn is one response kept: the conversation up to and with it.
type prevTurn struct {
	key   prevKey
	items []json.RawMessage // input, then the response's output
	own   int               // bytes this turn added to what it follows
	// the buffers items' bytes lie in, in order: chunks[j] holds
	// items[ends[j-1]:ends[j]]. None (a turn made whole) is one of own
	// bytes.
	chunks []*prevChunk
	ends   []int
	at     time.Time
	// the provider that keeps it too, if one does: the id it gave it
	// and which provider and key (prevRoute)
	upstreamID, route string
	// the provider and key whose reply the output is, as relayed
	// (prevRoute), kept or not; empty for a translated reply
	made string
	// the id was given to two conversations (put): it names neither
	twice bool
}

// prevTurnCost is about what a kept turn takes beside its items: itself,
// its place in the map and the list.
const prevTurnCost = 512

// head is what t takes beside its items' bytes. Each turn has a list of its
// own of the whole conversation's items, so for one of many small items the
// lists take far more than the items do.
func (t *prevTurn) head() int {
	return prevTurnCost + len(t.items)*itemCost + len(t.chunks)*itemCost +
		len(t.key.scope) + len(t.key.id) + len(t.upstreamID) + len(t.route) + len(t.made)
}

// prevChunk is one buffer kept turns' items lie in, counted in the
// store's size while a kept turn holds it.
type prevChunk struct{ size, refs int }

type prevStore struct {
	mu    sync.Mutex
	m     map[prevKey]*list.Element
	order list.List // front the newest
	size  int       // the items' bytes
	heads int       // what the turns take beside them (head)
	cap   int
	ttl   time.Duration
	now   func() time.Time
}

var prevResponses = newPrevStore(prevCapForLimit(debug.SetMemoryLimit(-1)), prevTTL)

func newPrevStore(cap int, ttl time.Duration) *prevStore {
	return &prevStore{m: map[prevKey]*list.Element{}, cap: cap, ttl: ttl, now: time.Now}
}

// prevCapForLimit bounds prevResponses to at most a quarter of the effective
// Go memory limit (clamped to [prevCapMin, prevCap]) so the cache plus Go
// object/slice overhead cannot permanently exceed softMemoryLimit() (e.g.
// 256 MiB in a 1 GiB container -> 64 MiB cache) and pin GC at 100% CPU (#10952).
func prevCapForLimit(limit int64) int {
	if limit <= 0 || limit == math.MaxInt64 {
		return prevCap
	}
	c := int(min(limit/4, int64(prevCap)))
	if c < prevCapMin {
		return prevCapMin
	}
	return c
}

// setCap updates the byte budget of s and evicts oldest entries down to cap.
func (s *prevStore) setCap(cap int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cap = cap
	for s.over() && s.order.Back() != nil {
		s.drop(s.order.Back())
	}
}

// most bounds what the turns take in all, heads included: cap, or
// prevCapMin, the least it is set to, where that is more. s.mu is held.
func (s *prevStore) most() int { return max(s.cap, prevCapMin) }

// over is whether the oldest turn has to go. s.mu is held.
func (s *prevStore) over() bool { return s.size > s.cap || s.size+s.heads > s.most() }

// SyncPrevResponseCap updates prevResponses' byte budget to match the active
// Go memory limit (debug.SetMemoryLimit(-1)) and returns the cap applied.
// Called by softMemoryLimit() after establishing the daemon's soft limit.
func SyncPrevResponseCap() int {
	cap := prevCapForLimit(debug.SetMemoryLimit(-1))
	prevResponses.setCap(cap)
	return cap
}

func (s *prevStore) get(k prevKey) (*prevTurn, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[k]
	if !ok {
		return nil, false
	}
	t := e.Value.(*prevTurn)
	if s.now().Sub(t.at) > s.ttl {
		s.drop(e)
		return nil, false
	}
	if t.twice {
		return nil, false
	}
	s.order.MoveToFront(e)
	return t, true
}

// continues is whether t is the conversation old is, taken on: old's
// items are the first of t's. A turn kept again under its id (the same
// reply read twice), or the next turn of its conversation under the
// same id (an upstream whose ids repeat), is; another conversation's
// turn under the id is not.
func (t *prevTurn) continues(old *prevTurn) bool {
	if old.twice || len(old.items) > len(t.items) {
		return false
	}
	for i, it := range old.items {
		if !bytes.Equal(it, t.items[i]) {
			return false
		}
	}
	return true
}

func (s *prevStore) put(t *prevTurn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.m[t.key]; ok {
		old := e.Value.(*prevTurn)
		s.drop(e)
		if s.now().Sub(old.at) <= s.ttl && !t.continues(old) {
			// the id an upstream gave another conversation's turn too
			// (one whose ids repeat, as a relay's chatcmpl-7): kept as
			// naming neither, so a client that names it is told it
			// isn't held rather than given the other's conversation
			// (hnss on X)
			t = &prevTurn{key: t.key, twice: true}
		}
	}
	if !t.twice && (t.own > s.cap/2 || t.own+t.head() > s.most()/2) {
		return // one turn would push out nearly everything
	}
	t.at = s.now()
	s.m[t.key] = s.order.PushFront(t)
	if t.chunks == nil {
		t.chunks, t.ends = []*prevChunk{{size: t.own}}, []int{len(t.items)}
	}
	for _, c := range t.chunks {
		if c.refs++; c.refs == 1 {
			s.size += c.size
		}
	}
	s.heads += t.head()
	for s.over() {
		s.drop(s.order.Back())
	}
	// and what has outlived its time, from the oldest
	for e := s.order.Back(); e != nil && s.now().Sub(e.Value.(*prevTurn).at) > s.ttl; e = s.order.Back() {
		s.drop(e)
	}
}

func (s *prevStore) drop(e *list.Element) {
	t := e.Value.(*prevTurn)
	s.order.Remove(e)
	delete(s.m, t.key)
	s.heads -= t.head()
	for _, c := range t.chunks {
		if c.refs--; c.refs == 0 {
			s.size -= c.size
		}
	}
}

// prevShareLook is how many of the newest kept turns of a scope a turn's
// input is held against for bytes to share.
const prevShareLook = 4

// kept is the turn fresh is kept as, after prior's items when the
// request named that earlier turn. Otherwise the leading items one of the
// newest kept turns of scope holds the same bytes of share that turn's,
// and the rest are copied out of the body into one new chunk. A client that sends
// its whole conversation each turn and names no earlier response (one
// not saying store false, as AI SDK clients) had each turn kept as a
// whole copy: a 2 MB conversation filled the 256 MB cap in ~128 turns and
// held it for prevTTL, and copied 2 MB a request to do it.
func (s *prevStore) kept(scope string, prior *prevTurn, fresh []json.RawMessage) *prevTurn {
	t := &prevTurn{}
	var share *prevTurn
	n := 0
	if prior != nil {
		share, n = prior, len(prior.items)
	} else if len(fresh) > 0 {
		var near []*prevTurn
		s.mu.Lock()
		for e, seen := s.order.Front(), 0; e != nil && len(near) < prevShareLook && seen < 64; e, seen = e.Next(), seen+1 {
			if k := e.Value.(*prevTurn); k.key.scope == scope && len(k.items) > 0 {
				near = append(near, k)
			}
		}
		s.mu.Unlock()
		// what a kept turn holds is never written, so it is read
		// unlocked; one dropped meanwhile is counted again by put
		for _, k := range near {
			m := 0
			for m < len(k.items) && m < len(fresh) && bytes.Equal(k.items[m], fresh[m]) {
				m++
			}
			if m > n {
				share, n = k, m
			}
		}
	}
	if share != nil {
		t.items = share.items[:n:n]
		for j, c := range share.chunks {
			if j > 0 && share.ends[j-1] >= n {
				break
			}
			t.chunks, t.ends = append(t.chunks, c), append(t.ends, min(share.ends[j], n))
		}
		if prior == nil {
			fresh = fresh[n:]
		}
	}
	t.add(ownItems(fresh))
	return t
}

// add puts items, held by none yet, after t's own as one new chunk.
func (t *prevTurn) add(items []json.RawMessage) {
	size := 0
	for _, it := range items {
		size += len(it)
	}
	t.items = append(t.items[:len(t.items):len(t.items)], items...)
	t.own += size
	if size > 0 {
		t.chunks = append(t.chunks[:len(t.chunks):len(t.chunks)], &prevChunk{size: size})
		t.ends = append(t.ends[:len(t.ends):len(t.ends)], len(t.items))
	}
}

// prevScope is whose responses a request may name: its gateway key, the
// computer a remote magpie passed it on from, and for a request with no
// key from another computer, that computer's address.
func prevScope(r *http.Request) string {
	keyID := access.Caller(r.Context()).KeyID
	s := "key:" + keyID
	if via := callerOf(r).via; via != "" {
		s += "\x00via:" + via
	}
	if keyID == "" && !local(r) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		s += "\x00ip:" + host
	}
	return s
}

// prevRoute is the provider and API key a response came from: one the
// provider keeps is named to it again only with the same key.
func prevRoute(p provider.Provider) string {
	sum := sha256.Sum256([]byte(p.Key))
	return p.ID + "\x00" + hex.EncodeToString(sum[:8])
}

// prevKeeps is whether p keeps the responses it gives and takes
// previous_response_id: OpenAI's API and Azure OpenAI, and Ark's own
// /api/v3 (tried with a real key on 10-29: a stored response's word came
// back after its id, and an unknown id is a 400 PreviousResponseNotFound);
// and a relay (prevRelay) until it answers a delta not as one. A
// subscription's or a plugin's account is never asked so.
var prevKeptBy = prevKeeps

func prevKeeps(p provider.Provider) bool {
	if p.Account != nil || p.PluginProvider() != "" {
		return false
	}
	return prevVendorKeeps(p) || prevRelay(p) && !prevDeltaLapsed(prevRoute(p))
}

func prevVendorKeeps(p provider.Provider) bool {
	host := p.VendorHost()
	if host == "api.openai.com" || p.IsAzure() {
		return true
	}
	return host == "ark.cn-beijing.volces.com" && strings.Contains(p.Base(provider.Responses), "/api/v3")
}

// prevRelay is a key's Responses provider that isn't a vendor known to
// keep responses (prevVendorKeeps) or another magpie (remote_delta.go):
// a relay, which may pass previous_response_id on to an upstream that
// keeps it, or drop it. DeepSeek's Responses API drops it (tried 11-21):
// the reply to the new input alone has lost the conversation, with a 200,
// a made-up id's too. So a relay's delta is handed on only once its reply
// names the response it was sent after (prevEchoed), as OpenAI's does;
// one that doesn't, or turns the field away (prevRefused), is sent each
// turn whole for prevDeltaLapse.
// Mistral's is none: its responses are not stored, as its docs say
// (provider.MistralResponses), so its turns are sent whole from the first.
func prevRelay(p provider.Provider) bool {
	return p.Account == nil && p.PluginProvider() == "" && !p.IsRemoteMagpie() && !prevVendorKeeps(p) && !p.MistralResponses()
}

// prevDeltaLapse is how long a relay that answered a delta not as one is
// sent whole.
var prevDeltaLapse = 24 * time.Hour

var (
	prevNoDeltaMu sync.Mutex
	// prevNoDelta is until when a relay's route (prevRoute) is sent
	// whole
	prevNoDelta = map[string]time.Time{}
)

func prevDeltaIgnored(p provider.Provider, why string) {
	route := prevRoute(p)
	prevNoDeltaMu.Lock()
	_, was := prevNoDelta[route]
	prevNoDelta[route] = time.Now().Add(prevDeltaLapse)
	prevNoDeltaMu.Unlock()
	if !was {
		log.Printf("gateway: %s %s after previous_response_id; its turns go whole for %s", p.Name, why, prevDeltaLapse)
	}
}

func prevDeltaLapsed(route string) bool {
	prevNoDeltaMu.Lock()
	defer prevNoDeltaMu.Unlock()
	until, ok := prevNoDelta[route]
	if ok && time.Now().After(until) {
		delete(prevNoDelta, route)
		return false
	}
	return ok
}

// prevEchoHead bounds what of a streamed reply is read for its
// response.created.
const prevEchoHead = 256 << 10

// prevEchoed reads the head of res, a relay's 200 to a turn sent after
// the response id, for whether it says it followed that one: a stream's
// response.created, or a whole body, names it as previous_response_id.
// What was read is put back in front of res.Body.
func prevEchoed(res *http.Response, id string) bool {
	var head bytes.Buffer
	stream := strings.Contains(res.Header.Get("Content-Type"), "event-stream")
	limit := int64(prevEchoHead)
	if !stream {
		limit = prevReplyMax
	}
	br := bufio.NewReader(io.TeeReader(io.LimitReader(res.Body, limit), &head))
	ok := false
	if stream {
		for {
			line, err := br.ReadBytes('\n')
			if data, has := bytes.CutPrefix(bytes.TrimSpace(line), []byte("data:")); has {
				if v := topGet(data, "type").String(); v != "codex.rate_limits" && v != "codex.response.metadata" {
					ok = v == "response.created" && topGet(data, "response").Get("previous_response_id").String() == id
					break
				}
			}
			if err != nil {
				break
			}
		}
	} else {
		b, err := io.ReadAll(br)
		ok = err == nil && int64(len(b)) < limit && topGet(b, "previous_response_id").String() == id
	}
	rest := res.Body
	res.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head.Bytes()), rest), rest}
	return ok
}

// prevAsk is what serveAgent made of a request's previous_response_id,
// for the tries of it (attempt, passthrough).
type prevAsk struct {
	id    string // as the client named it
	known bool   // the conversation was given back whole
	// the items of the whole conversation, and how many at its end are
	// the client's own new input
	total, fresh int
	upstreamID   string // the id the provider that answered it keeps it under
	route        string
	made         string // the route whose reply the named response was
	// the client replayed the conversation whole itself (store false, no
	// previous_response_id), so nothing of it is magpie's to take back;
	// a cross-resource refusal of an id it echoes is still recoverable
	clientWhole bool
	// which try answered: its route if it was relayed to a provider
	// that keeps what it is sent, empty otherwise; and by, its route
	// for any relayed try
	mu           sync.Mutex
	answered, by string
	// the conversation given back isn't one magpie serves: the answer's
	// status, and why (tooMuch)
	status  int
	refusal string
}

type prevAskKey struct{}

func prevAskOf(ctx context.Context) *prevAsk {
	a, _ := ctx.Value(prevAskKey{}).(*prevAsk)
	return a
}

// prevHeld is whether the request named a response magpie holds and was
// given its conversation whole.
func prevHeld(r *http.Request) bool {
	a := prevAskOf(r.Context())
	return a != nil && a.known
}

// prevTooMuch is the refusal of a request whose named response's
// conversation, with what it adds, is more than magpie serves: its status,
// zero for any other request, and why.
func prevTooMuch(r *http.Request) (int, string) {
	if a := prevAskOf(r.Context()); a != nil {
		return a.status, a.refusal
	}
	return 0, ""
}

// tooMuch judges body with prior put back ahead of its input as the same
// conversation sent whole is judged before anything reads it
// (readRequestBody): its bytes, most at the largest, its values, and the
// room it takes until ctx is done, which it takes. A few bytes name a
// conversation of any size, and a chain of small requests one that no
// request may hold.
func (a *prevAsk) tooMuch(ctx context.Context, prior []json.RawMessage, body []byte, most int64) bool {
	size, values := int64(len(body)), 0
	for _, it := range prior {
		size += int64(len(it)) + 1
	}
	if size > most {
		a.status, a.refusal = http.StatusRequestEntityTooLarge, overLimit(most).Error()
		return true
	}
	// counted as valuesIn does: quickly, and past the strings only when
	// that is enough to matter
	for _, count := range []func([]byte) int{valuesIn, valuesCounted} {
		values = valuesIn(body)
		for _, it := range prior {
			values += count(it) + 1
		}
		if values <= valuesMost && int64(values)*valueCost <= size {
			break
		}
	}
	if err := overValues(values, valuesMost); err != nil {
		a.status, a.refusal = http.StatusRequestEntityTooLarge, err.Error()
		return true
	}
	if err := bodyRoom.take(ctx, max(size, int64(values)*valueCost)); err != nil {
		a.status, a.refusal = http.StatusServiceUnavailable, err.Error()
		return true
	}
	return false
}

// prevClientWhole is whether the client replayed the conversation whole
// itself (store false, no previous_response_id), nothing of it magpie's
// to take back.
func prevClientWhole(r *http.Request) bool {
	a := prevAskOf(r.Context())
	return a != nil && a.clientWhole
}

// prevLost is the id a request named that magpie doesn't hold, which a
// try that doesn't relay it to a provider as written can't honour.
func prevLost(r *http.Request) string {
	if a := prevAskOf(r.Context()); a != nil && a.id != "" && !a.known {
		return a.id
	}
	return ""
}

// writePrevNotFound is OpenAI's own answer to an id it doesn't hold.
func writePrevNotFound(w http.ResponseWriter, id string) (int, string) {
	msg := "Previous response with id '" + id + "' not found."
	return writeErrorSaid(w, provider.Responses, 400, msg, "previous_response_not_found", "previous_response_id"), msg
}

// noteAnswered is called by each try: the last is the one that answered.
// route is the provider and key if it keeps what it is sent, by the
// provider and key a relayed try went to (both empty for a translation).
func noteAnswered(r *http.Request, route, by string) {
	if a := prevAskOf(r.Context()); a != nil {
		a.mu.Lock()
		a.answered, a.by = route, by
		a.mu.Unlock()
	}
}

// previousResponse gives a Responses request that names a response magpie
// holds the conversation whole, and keeps the reply for the next turn.
// Its done is deferred by the caller.
func previousResponse(w http.ResponseWriter, r *http.Request, from provider.Protocol, body []byte, most int64) (http.ResponseWriter, *http.Request, []byte, func()) {
	nothing := func() {}
	if from != provider.Responses {
		return w, r, body, nothing
	}
	var q map[string]json.RawMessage
	if decodeJSONView(body, &q) != nil {
		return w, r, body, nothing
	}
	scope := prevScope(r)
	ask := &prevAsk{}
	var prior []json.RawMessage
	var priorTurn *prevTurn
	if raw := q["previous_response_id"]; len(raw) > 0 && !bytes.Equal(raw, []byte("null")) {
		var id string
		if json.Unmarshal(raw, &id) == nil && id != "" {
			ask.id = id
			if t, ok := prevResponses.get(prevKey{scope, id}); ok {
				prior, priorTurn = t.items, t
				ask.known, ask.upstreamID, ask.route, ask.made = true, t.upstreamID, t.route, t.made
			}
		}
	}
	input, fresh := prevInput(q["input"])
	if fresh == nil {
		// an input magpie can't read as items: left as it came
		return w, r, body, nothing
	}
	if ask.known {
		if ask.tooMuch(r.Context(), prior, body, most) {
			return w, r.WithContext(context.WithValue(r.Context(), prevAskKey{}, ask)), body, nothing
		}
		input = append(prior[:len(prior):len(prior)], fresh...)
		if b, err := json.Marshal(input); err == nil {
			q["input"] = b
			delete(q, "previous_response_id")
			if nb, err := json.Marshal(q); err == nil {
				body = nb
			}
		}
		ask.total, ask.fresh = len(input), len(fresh)
	}
	if ask.id != "" {
		r = r.WithContext(context.WithValue(r.Context(), prevAskKey{}, ask))
	}
	var store bool
	if json.Unmarshal(q["store"], &store) == nil && !store && !keepsTurnFor(r) {
		// a client replaying its whole conversation itself (Codex's
		// store-off history) echoes ids the upstream handed out for
		// earlier turns: a cross-resource refusal of one is still
		// recoverable without a store (#6320), so the ask goes along
		// marked, never recorded
		if !ask.known && clientWholeHistory(fresh) {
			ask.clientWhole = true
			r = r.WithContext(context.WithValue(r.Context(), prevAskKey{}, ask))
		}
		return w, r, body, nothing // the client asked that nothing be kept
	}
	if keepsTurnFor(r) {
		// another magpie asked it kept, store false or not, and is told
		// it is (remote_delta.go)
		w.Header().Set(KeptTurnHeader, "1")
	}
	// what this turn adds: its input, copied out of the body but for
	// what a kept turn holds the same bytes of (kept). A view held the
	// whole body, tools and instructions with it, on every turn kept,
	// while own counted only the items, so the cap bounded far less than
	// was held.
	kept := prevResponses.kept(scope, priorTurn, fresh)
	if ask.id == "" {
		// the answer note is wanted for a request naming none too
		r = r.WithContext(context.WithValue(r.Context(), prevAskKey{}, ask))
	}
	sink := &conversationWriter{captureResponseWriter: &captureResponseWriter{ResponseWriter: w}}
	sink.events = newReplyEvents(&spool{limit: prevReplyMax, pattern: "magpie-prevresp-*"}, func() string { return sink.Header().Get("Content-Type") })
	return sink, r, body, func() {
		defer sink.events.sp.discard()
		sink.events.end()
		if sink.status != 0 && sink.status != http.StatusOK || sink.events.cut() {
			return
		}
		reply, size, err := sink.events.sp.open()
		if err != nil || size == 0 {
			return
		}
		id, output, ok := prevReplyIn(sink.Header().Get("Content-Type"), reply, size)
		if !ok {
			return
		}
		t := &prevTurn{key: prevKey{scope, id}, items: kept.items, own: kept.own, chunks: kept.chunks, ends: kept.ends}
		t.add(output)
		ask.mu.Lock()
		if ask.answered != "" {
			t.upstreamID, t.route = id, ask.answered
		}
		t.made = ask.by
		ask.mu.Unlock()
		prevResponses.put(t)
	}
}

// prevInput is a Responses input as items: a string is one user message.
// fresh is nil for an input that is neither. The items share the body's
// bytes, which nothing writes once read; what is kept past the request
// copies them (ownItems).
func prevInput(raw json.RawMessage) (all, fresh []json.RawMessage) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, nil
	}
	if raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return nil, nil
		}
		m, _ := json.Marshal(map[string]any{"type": "message", "role": "user", "content": s})
		return []json.RawMessage{m}, []json.RawMessage{m}
	}
	items, ok := inputList(raw)
	if !ok || raw[0] != '[' {
		return nil, nil
	}
	if items == nil {
		items = []json.RawMessage{}
	}
	return items, items
}

// clientWholeHistory is whether an input reads as a conversation the
// client brought back whole: more than one item, and one before the last
// naming an id that may go without one, or a reasoning's — ids the
// upstream handed out for earlier turns, echoed back with the history.
// One item with an id alone is the client's own new input, and goes as it
// came (#6320, TestPreviousResponseOtherResourceWholeSentWithoutIDs).
func clientWholeHistory(fresh []json.RawMessage) bool {
	if len(fresh) < 2 {
		return false
	}
	for _, raw := range fresh[:len(fresh)-1] {
		if typ, id := itemIDType(raw); id && (typ == "reasoning" || idOptional[typ]) {
			return true
		}
	}
	return false
}

// itemIDType is whether an input item, valid JSON (an element of a
// request's decoded input, or one magpie made), names an id at its top,
// and its type: what json.Unmarshal into a map read, a key as it
// unquotes and the last of a key given twice, a type that isn't a string
// "". Read off its keys in place: the map copied every item, and every
// Codex turn (store off) went through its whole history so, ~10 ms and
// the body's size again on a 2 MB request.
func itemIDType(raw []byte) (typ string, id bool) {
	raw = trimJSON(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return "", false
	}
	var tv []byte
	eachMember(raw, func(key, val []byte) bool {
		switch name, _ := keyName(key); string(name) {
		case "id":
			id = true
		case "type":
			tv = val
		}
		return true
	})
	if id && len(tv) > 0 && tv[0] == '"' {
		typ, _ = unquoteJSON(tv)
	}
	return typ, id
}

// readFailure reads r, keeping the first error but EOF it gave.
type readFailure struct {
	r   io.Reader
	err error
}

func (f *readFailure) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if err != nil && err != io.EOF && f.err == nil {
		f.err = err
	}
	return n, err
}

// prevReply is a Responses reply's id and output items, a stream's or a
// whole body's; ok false for one that didn't complete.
func prevReply(ctype string, reply []byte) (id string, output []json.RawMessage, ok bool) {
	return prevReplyIn(ctype, bytes.NewReader(reply), int64(len(reply)))
}

// prevReplyIn is prevReply of the size bytes r holds, a kept reply's
// spool. A stream is read an event at a time, each where it lies: it was
// read back whole into one buffer of its size, ~830 KB for a long reply,
// and every event of it copied out again as a string to be dropped.
func prevReplyIn(ctype string, r io.Reader, size int64) (id string, output []json.RawMessage, ok bool) {
	var head [6]byte
	n, err := io.ReadFull(r, head[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return "", nil, false
	}
	lead := head[:n]
	var resp json.RawMessage
	if strings.Contains(ctype, "event-stream") || bytes.HasPrefix(lead, readEventField) || bytes.HasPrefix(lead, readDataField) {
		items := map[int]json.RawMessage{}
		// a reply that can't be read to its end is no reply; one the scanner
		// stops in (a line past its limit) keeps what came before, as
		// read whole it did
		src := &readFailure{r: r}
		readSSEViews(io.MultiReader(bytes.NewReader(lead), src), func(event string, data []byte) error {
			if !prevEventKept(event, data) {
				return nil
			}
			// what is kept is copied out of data (RawMessage's own)
			var e struct {
				Type        string          `json:"type"`
				Response    json.RawMessage `json:"response"`
				Item        json.RawMessage `json:"item"`
				OutputIndex int             `json:"output_index"`
			}
			if json.Unmarshal(data, &e) != nil {
				return nil
			}
			if e.Type == "" {
				e.Type = event
			}
			switch e.Type {
			case "response.output_item.done":
				if len(e.Item) > 0 {
					items[e.OutputIndex] = e.Item
				}
			case "response.completed", "response.incomplete":
				resp = e.Response
			}
			return nil
		}, nil)
		if src.err != nil || len(resp) == 0 {
			return "", nil, false
		}
		resp = withStreamedOutput(resp, items)
	} else {
		resp = make([]byte, max(size, int64(n)))
		k := copy(resp, lead)
		m, err := io.ReadFull(r, resp[k:])
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return "", nil, false
		}
		resp = resp[:k+m]
	}
	var out struct {
		ID     string            `json:"id"`
		Object string            `json:"object"`
		Status string            `json:"status"`
		Output []json.RawMessage `json:"output"`
	}
	if json.Unmarshal(resp, &out) != nil || out.ID == "" || out.Status == "failed" || out.Status == "cancelled" {
		return "", nil, false
	}
	return out.ID, out.Output, true
}

var prevKeptTypes = [...][]byte{[]byte("response.output_item.done"), []byte("response.completed"), []byte("response.incomplete"), []byte(`\u`)}

// prevEventKept is whether an event of a streamed reply may be one
// prevReply keeps: an item done or the reply's end, by its name or its
// type. Every delta was decoded to be dropped, thousands in a long reply.
// A type written with \u escapes is decoded to be sure.
func prevEventKept(event string, data []byte) bool {
	switch event {
	case "response.output_item.done", "response.completed", "response.incomplete":
		return true
	}
	for _, t := range prevKeptTypes {
		if bytes.Contains(data, t) {
			return true
		}
	}
	return false
}

// prevDelta is body, a Responses request magpie gave its conversation
// whole, with the new input alone after the id p keeps the previous
// response under, when p is the provider and key that answered it and
// keeps what it is sent. The tries' changes to the input are kept: the
// new items are the body's own last ones, and only when the body still
// has as many items as magpie gave it.
func prevDelta(r *http.Request, p provider.Provider, body []byte) ([]byte, bool) {
	a := prevAskOf(r.Context())
	if a == nil || !a.known || a.upstreamID == "" || a.route != prevRoute(p) || !prevKeptBy(p) {
		return body, false
	}
	var q map[string]json.RawMessage
	if decodeJSONView(body, &q) != nil {
		return body, false
	}
	var store bool
	if json.Unmarshal(q["store"], &store) == nil && !store {
		return body, false
	}
	items, ok := inputList(q["input"])
	if !ok {
		return body, false
	}
	cut, ok := prevCut(a, items, placedReasoning(r.Context()))
	if !ok {
		return body, false
	}
	in, err := json.Marshal(items[cut:])
	if err != nil {
		return body, false
	}
	id, _ := json.Marshal(a.upstreamID)
	out := make(map[string]json.RawMessage, len(q)+1)
	for k, v := range q {
		out[k] = v
	}
	out["input"], out["previous_response_id"] = in, id
	nb, err := json.Marshal(out)
	if err != nil {
		return body, false
	}
	return nb, true
}

// prevCut is where the client's new input starts in items, the
// conversation magpie gave a.total items as the tries left it: false when
// they changed it in number. A step withReasoningText gave its
// placeholder reasoning (placedNoReasoning) has one item more, which
// neither the client nor the upstream wrote: when placed, those are not
// counted, and one leading a new item goes with it (#10684: a reply of a
// call alone otherwise sent every turn after it whole).
func prevCut(a *prevAsk, items []json.RawMessage, placed bool) (int, bool) {
	if a.fresh > a.total {
		return 0, false
	}
	if len(items) == a.total {
		return a.total - a.fresh, true
	}
	if !placed || len(items) < a.total {
		return 0, false
	}
	extra := 0
	for _, it := range items {
		if placedNoReasoning(it) {
			extra++
		}
	}
	if len(items)-extra != a.total {
		return 0, false
	}
	cut := len(items)
	for left := a.fresh; left > 0; cut-- {
		if !placedNoReasoning(items[cut-1]) {
			left--
		}
	}
	for cut > 0 && placedNoReasoning(items[cut-1]) {
		cut--
	}
	return cut, true
}

// prevRefused is an upstream's answer that it doesn't hold the previous
// response, or takes no such field: the conversation is sent whole.
func prevRefused(status int, b []byte) bool {
	if !badRequest(status) && status != http.StatusNotFound {
		return false
	}
	s := strings.ToLower(string(b))
	return strings.Contains(s, "previous_response") || strings.Contains(s, "previousresponse")
}

// prevForeign is an upstream's refusal of an item, or the response named,
// that another of its resources made: Azure OpenAI's, behind a relay that
// spreads one key over several resources (hykql on Discord: "The
// requested item was created under a different Azure OpenAI resource. Use
// the same resource that created the item to access it."). The text is
// the report's; it was not reproduced against Azure itself.
func prevForeign(status int, b []byte) bool {
	if !badRequest(status) && status != http.StatusNotFound {
		return false
	}
	s := strings.ToLower(string(b))
	return strings.Contains(s, "created under a different") && strings.Contains(s, "resource")
}

// prevElsewhere is body, a Responses request magpie gave its conversation
// whole, with the items it brought back no longer naming what the
// upstream that made them keeps them under, when they go to another
// provider or key than the one whose reply they were (or always, when
// force: one upstream said they are another resource's — a conversation
// the client replayed whole itself goes the same way, its echoed ids
// taken out, #6320). An item that can go without its id (idOptional) goes
// without it, its text and call_id kept; reasoning keeps its place only
// with its encrypted_content, as Codex sends it, since what it held lives
// only where it was made. Any other kind, and the client's own new input
// of a conversation magpie gave, stay as they were. A body whose items
// the tries changed in number is left as it is, as prevDelta leaves it.
func prevElsewhere(r *http.Request, p provider.Provider, body []byte, force bool) []byte {
	a := prevAskOf(r.Context())
	if a == nil || !a.known && !force || !force && a.made == prevRoute(p) {
		return body
	}
	n := a.total - a.fresh
	if !a.clientWhole && n <= 0 || !bodyHas(body, `"id"`) {
		return body
	}
	var q map[string]json.RawMessage
	if decodeJSONView(body, &q) != nil {
		return body
	}
	items, ok := inputList(q["input"])
	if !ok {
		return body
	}
	if !a.clientWhole {
		if n, ok = prevCut(a, items, placedReasoning(r.Context())); !ok {
			return body
		}
	}
	if a.clientWhole {
		// the whole conversation is the client's own replay: every item
		// is history, none of it is the turn being asked now (#6320)
		n = len(items)
	}
	out := make([]json.RawMessage, 0, len(items))
	changed := false
	for i, raw := range items {
		var it map[string]json.RawMessage
		if i >= n || json.Unmarshal(raw, &it) != nil {
			out = append(out, raw)
			continue
		}
		if _, has := it["id"]; !has {
			out = append(out, raw)
			continue
		}
		var typ string
		json.Unmarshal(it["type"], &typ)
		switch {
		case typ == "reasoning" && topGet(raw, "encrypted_content").String() == "":
			changed = true
			continue
		case typ == "reasoning" || idOptional[typ]:
			delete(it, "id")
			b, err := marshalPlain(it)
			if err != nil {
				return body
			}
			out, changed = append(out, b), true
		default:
			out = append(out, raw)
		}
	}
	if !changed {
		return body
	}
	in, err := marshalPlain(out)
	if err != nil {
		return body
	}
	m := make(map[string]json.RawMessage, len(q))
	for k, v := range q {
		m[k] = v
	}
	m["input"] = in
	nb, err := marshalPlain(m)
	if err != nil {
		return body
	}
	return nb
}

// storeOff is whether a Responses body says store false.
func storeOff(body []byte) bool {
	v := topGet(body, "store")
	return v.Exists() && v.Type == gjson.False
}
