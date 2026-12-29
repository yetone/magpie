package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/tidwall/gjson"
)

// A conversation's socket to the ChatGPT backend is kept between its
// turns, and a turn that carries on from the last one goes on it as only
// its new input after previous_response_id, as Codex's own client does it
// (codex-rs core/src/client.rs: WebsocketSession, get_incremental_items).
// With store false the backend holds a response for the socket it was
// made on, so the id is only ever named on that socket.
//
// A socket is kept for a turn whose request names its conversation
// (session-id or thread-id, or else prompt_cache_key) and answered
// response.completed with an id; under a key of the host, the sign-in
// (a digest of Authorization and chatgpt-account-id), the conversation's
// ids and the subagent headers, so another account's turn never finds it.
// The next turn of that key takes it out of codexKeepPool, so a second
// turn of the conversation at the same time opens its own socket, and the
// last to end is the one kept. A kept socket is let go after codexKeepIdle
// unused, at codexKeepAge (the backend ends a connection at 60 minutes),
// and the oldest past codexKeepMax.
//
// The turn goes as a delta when every field but input, client_metadata,
// stream_options and max_output_tokens is as the last turn sent it, and its input starts
// with the last turn's input and then that turn's output items
// (response.output_item.done, in order), each item compared as codexSocketItem
// has it, or as it comes back after magpie handed it on (codexRelayedItem):
// a message without its phase, which phase.go gives one and a translated
// turn rebuilds with none, a function call with its arguments as the JSON
// they say, and reasoning written as text, which reasoning_content.go
// makes a summary, or as the same text in any shape magpie carries it
// in (codexSaid). Anything else
// goes whole on the kept socket, as Codex sends it, and the log says why
// (codexWholeWhy).
// What is compared is the body as it goes, after masking and every
// translation, so a turn masked otherwise than the last goes whole.
//
// A kept socket that fails before the reply is handed on (it was closed
// while kept, the write fails, an error frame comes first, such as
// previous_response_not_found or the connection limit, or it is found
// dead: codex_socket_alive.go) is closed, and the turn goes whole on a new
// socket, and from there over HTTP, as a turn with no kept socket does. A
// kept socket the backend ends, or that is found dead, while it waits is
// let go then.

var (
	// codexKeepIdle is how long a kept socket waits for its next turn
	codexKeepIdle = 10 * time.Minute
	// codexKeepAge is how long a socket is used, from its handshake
	codexKeepAge = 55 * time.Minute
)

const (
	// codexKeepMax is how many sockets are kept at most.
	codexKeepMax = 32
	// codexKeptMost is the most bytes noted of one turn and its reply for
	// the turn after (codexTurnShape.size, codexItemShape.size): a longer
	// one's socket isn't kept, and the next turn goes whole.
	codexKeptMost = 4 << 20
	// codexIdleFrameMost is the longest frame read off a socket kept for
	// its next turn: the backend has nothing to say then but its limits.
	codexIdleFrameMost = 1 << 20
)

var (
	codexKeepMu   sync.Mutex
	codexKeepPool = map[string]*codexKept{}
)

// codexKept is a socket to the backend and what its last turn sent and
// got back.
type codexKept struct {
	c      *websocket.Conn
	cancel context.CancelFunc
	key    string // "" for a turn that names no conversation
	host   string
	header http.Header // the handshake's, as each reply carries them
	// model is the one its first turn asked for, which the handshake's
	// openai-model answered (codexSocket.turn)
	model  string
	opened time.Time
	used   time.Time
	once   sync.Once
	timer  *time.Timer
	fields map[string]itemSum
	input  []itemSum
	output []itemSum
	// sealed says which of output are reasoning items, which a turn may
	// come back without: another API's client keeps no Responses reasoning
	// item, and Copilot leaves one out whose Base64 id has + or / in it.
	// The backend keeps the response's reasoning itself, so a turn that
	// carries on from it without those items is still a delta.
	sealed []bool
	// relayed is each of output as it comes back after magpie handed it
	// on, where that may not be as the upstream wrote it
	// (codexRelayedItem); zero where it is
	relayed []itemSum
	// shapes is each of output's kind and members, for the log of a turn
	// that doesn't carry on from it (codexItemShape)
	shapes []codexItemShape
	// turnless is each of output without its metadata, where that is a
	// turn_id alone (codexTurnlessItem); zero where it isn't
	turnless []codexTurnless
	// said is what each of output that is reasoning with its text in it
	// says (codexSaid); zero for any other
	said    []codexSaid
	replyID string
	copilot bool // Copilot's socket (copilotCreate)
	relay   bool // a relay's (provider.SocketRelay)

	// what tells a live socket from a dead one (codex_socket_alive.go)
	wire    *codexWire
	bounds  codexAliveBounds
	frames  chan codexFrame
	done    <-chan struct{}
	probe   chan struct{}
	reading atomic.Bool  // the reader waits on the socket
	reads   atomic.Int64 // reads ended
	heard   atomic.Int64 // when a frame or a pong last came
	heardAt atomic.Int64 // wire.written then
	writing atomic.Bool  // a turn's message is being written
	dead    atomic.Pointer[string]
}

// close ends the socket at once.
func (k *codexKept) close() {
	k.once.Do(func() {
		k.c.CloseNow()
		k.cancel()
	})
}

// closeNormally ends the socket with a normal close, as a turn's end.
func (k *codexKept) closeNormally() {
	k.once.Do(func() {
		go func() {
			k.c.Close(websocket.StatusNormalClosure, "")
			k.cancel()
		}()
	})
}

// codexKeepKey is req's conversation's key in codexKeepPool, "" for a
// request that names none.
func codexKeepKey(req *http.Request, body []byte) string {
	sid, tid := req.Header.Get("Session-Id"), req.Header.Get("Thread-Id")
	if sid == "" && tid == "" {
		// a turn to OpenCode's gateway names its session in
		// x-opencode-session-id (provider.OpenCodeClient), so its next
		// turn finds the socket the last one was on (#9501); not in
		// x-opencode-session, which is a subagent's parent's, and would
		// put a parent and its subagents on one socket
		if sid = req.Header.Get("X-Opencode-Session-Id"); sid == "" {
			// Codex's prompt_cache_key is its thread's id
			if sid = topGet(body, "prompt_cache_key").String(); sid == "" {
				return ""
			}
		}
	}
	return codexKeepKeyOf(req, sid, tid)
}

// codexKeepKeyOf is the key of req's conversation named sid and tid.
func codexKeepKeyOf(req *http.Request, sid, tid string) string {
	if sid == "" && tid == "" {
		return ""
	}
	h := sha256.New()
	for _, v := range []string{
		req.URL.Scheme, req.URL.Host, req.URL.Path, req.Header.Get("Authorization"), req.Header.Get("Chatgpt-Account-Id"),
		// a Responses provider's key may be said in either (#5781)
		req.Header.Get("X-Api-Key"), req.Header.Get("Api-Key"),
		sid, tid, req.Header.Get("X-Openai-Subagent"), req.Header.Get("X-Codex-Parent-Thread-Id"),
		// Copilot Auto's session, which the handshake carries
		req.Header.Get("Copilot-Session-Token"),
	} {
		h.Write([]byte(v))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// codexKeepTake takes key's kept socket out of the pool, nil for none.
func codexKeepTake(key string) *codexKept {
	codexKeepMu.Lock()
	k := codexKeepPool[key]
	if k != nil {
		delete(codexKeepPool, key)
		k.timer.Stop()
	}
	codexKeepMu.Unlock()
	if k != nil && time.Since(k.opened) >= codexKeepAge {
		k.close()
		return nil
	}
	if k != nil {
		k.c.SetReadLimit(int64(eventMost))
	}
	return k
}

// codexKeepPut keeps k for its conversation's next turn, in place of one
// kept before it.
func codexKeepPut(k *codexKept) {
	if k.key == "" || time.Since(k.opened) >= codexKeepAge {
		k.close()
		return
	}
	k.used = time.Now()
	k.c.SetReadLimit(codexIdleFrameMost)
	codexKeepMu.Lock()
	old := codexKeepPool[k.key]
	if old != nil {
		old.timer.Stop()
	}
	codexKeepPool[k.key] = k
	k.timer = time.AfterFunc(codexKeepIdle, func() { codexKeepDrop(k) })
	var evict *codexKept
	if len(codexKeepPool) > codexKeepMax {
		for _, e := range codexKeepPool {
			if evict == nil || e.used.Before(evict.used) {
				evict = e
			}
		}
		delete(codexKeepPool, evict.key)
		evict.timer.Stop()
	}
	codexKeepMu.Unlock()
	if old != nil && old != k {
		old.close()
	}
	if evict != nil {
		evict.close()
	}
}

// codexKeepDrop lets k go if it is still kept.
func codexKeepDrop(k *codexKept) {
	codexKeepMu.Lock()
	kept := codexKeepPool[k.key] == k
	if kept {
		delete(codexKeepPool, k.key)
	}
	codexKeepMu.Unlock()
	if kept {
		k.close()
	}
}

// codexKeepDrain lets every kept socket go.
func codexKeepDrain() {
	codexKeepMu.Lock()
	all := make([]*codexKept, 0, len(codexKeepPool))
	for key, k := range codexKeepPool {
		k.timer.Stop()
		all = append(all, k)
		delete(codexKeepPool, key)
	}
	codexKeepMu.Unlock()
	for _, k := range all {
		k.close()
	}
}

// codexKeptCount is how many sockets are kept.
func codexKeptCount() int {
	codexKeepMu.Lock()
	defer codexKeepMu.Unlock()
	return len(codexKeepPool)
}

// codexTurnShape is what of a turn the next one is compared with.
type codexTurnShape struct {
	fields map[string]itemSum // each one's digest
	input  []json.RawMessage
	sums   []itemSum
	// placed says magpie may have given a step of input its placeholder
	// reasoning (placedNoReasoning): withReasoningText did, or magpie
	// built the input itself
	placed bool
}

// size is about how many bytes of s a kept socket holds.
func (s *codexTurnShape) size() int {
	n := len(s.sums) * sha256.Size
	for f := range s.fields {
		n += 96 + len(f)
	}
	return n
}

// codexShape is body's shape, false for a body that is not continued
// from: one whose input isn't a list of items, or that names a previous
// response itself.
func codexShape(body []byte) (*codexTurnShape, bool) {
	// what is kept past the turn is digests (fields, sums); the items are
	// body's own bytes, as long as the turn
	var top map[string]json.RawMessage
	if decodeJSONView(body, &top) != nil {
		return nil, false
	}
	if _, ok := top["previous_response_id"]; ok {
		return nil, false
	}
	var input []json.RawMessage
	if decodePart(top["input"], &input, shareRaw) != nil {
		return nil, false
	}
	s := &codexTurnShape{fields: map[string]itemSum{}, input: input, sums: make([]itemSum, len(input))}
	var text []byte
	for k, v := range top {
		switch k {
		// max_output_tokens is this reply's limit, not the conversation's
		// state: OpenCode lowers it every turn as the prompt grows, and
		// magpie fills in or lowers it by the prompt's size
		// (roomedOutput), so a conversation compared on it never went
		// as a delta (#10640: every turn to opencode.ai whole, 330 KB
		// growing to 963 KB). The delta still carries the new value.
		case "input", "client_metadata", "stream_options", "max_output_tokens":
			continue
		}
		text = appendCompactJSON(text[:0], v, false)
		s.fields[k] = sha256.Sum256(text)
	}
	d := itemDigest{t: tidy{html: true, bare: true}}
	for i, it := range input {
		sum, ok := d.sum(it)
		if !ok {
			return nil, false
		}
		s.sums[i] = sum
	}
	return s, true
}

// codexSocketItem is an item's digest as the backend and Codex both have it:
// with neither its own id nor status (Codex sends its items back without
// ids the backend gave), without internal_chat_message_metadata_passthrough
// (a hop's forVendor strips it before forwarding, #10256), and nothing null,
// an empty list, annotations or logprobs at any depth (Codex keeps none of
// them). Only the comparison copy drops these; ordinary metadata, text,
// arguments, call_id and encrypted_content stay strictly compared.
func codexSocketItem(raw []byte) (itemSum, bool) {
	d := itemDigest{t: tidy{html: true, bare: true}}
	return d.sum(raw)
}

// itemDigest writes one item after another in the same buffer, as decoding
// it, taking out what codexSocketItem says and encoding it again would.
// Built as maps to be encoded, a long conversation's items cost every
// WebSocket turn 18 ms and 11 MB.
type itemDigest struct {
	t   tidy
	buf []byte
}

var codexItemOwn = tidyTop{drop: []string{"id", "status", "internal_chat_message_metadata_passthrough"}}

func (d *itemDigest) sum(raw []byte) (itemSum, bool) {
	if !d.write(raw) {
		return itemSum{}, false
	}
	return sha256.Sum256(d.buf), true
}

// write puts raw in d.buf; false for one that isn't an object.
func (d *itemDigest) write(raw []byte) (ok bool) {
	i := skipJSONSpace(raw, 0)
	if i >= len(raw) || raw[i] != '{' {
		return false
	}
	d.buf, _, ok = d.t.whole(d.buf[:0], raw, i, &codexItemOwn)
	return ok
}

// delta is body as its new input after previous_response_id, when s
// carries on from k's last turn; else why it doesn't, in words that name
// fields and item kinds, never what they hold.
func (k *codexKept) delta(body []byte, s *codexTurnShape, translated, rebuilt bool) ([]byte, string) {
	if k.replyID == "" || k.fields == nil {
		return nil, "the last turn left nothing to carry on from"
	}
	var changed []string
	for f, v := range k.fields {
		if w, ok := s.fields[f]; !ok || w != v {
			changed = append(changed, f)
		}
	}
	for f := range s.fields {
		if _, ok := k.fields[f]; !ok {
			changed = append(changed, f)
		}
	}
	if len(changed) > 0 {
		slices.Sort(changed)
		return nil, "changed request fields (" + strings.Join(changed, ", ") + ")"
	}
	if len(s.sums) < len(k.input) {
		return nil, fmt.Sprintf("history mismatch: %d input items, the last turn had %d", len(s.sums), len(k.input))
	}
	for i, sum := range k.input {
		if s.sums[i] != sum {
			return nil, fmt.Sprintf("history mismatch at input item %d of %d (%s)", i+1, len(k.input), codexItemKind(s.input[i]))
		}
	}
	n := len(k.input)
	for i, sum := range k.output {
		if k.placedAhead(i, s, n) {
			// magpie's placeholder ahead of a step the reply made with
			// no reasoning (a call alone, #10684): the reply never had
			// it, nor does the delta
			n++
		}
		if n < len(s.sums) && (s.sums[n] == sum || k.asRelayed(i, s, n) || k.replayedTurnless(i, s, n) || k.saidAgain(i, s, n)) {
			n++
			continue
		}
		if (translated || k.copilot) && i < len(k.sealed) && k.sealed[i] {
			continue
		}
		there := "nothing is"
		if n < len(s.input) {
			there = codexItemKind(s.input[n]) + " is"
			if i < len(k.shapes) {
				there += "; " + k.shapes[i].against(s.input[n], codexInputWhence(s, n, rebuilt))
			}
		}
		return nil, fmt.Sprintf("previous output mismatch: the last reply's item %d of %d is not next in the input (%s)", i+1, len(k.output), there)
	}
	in := topGet(body, "input")
	if !in.IsArray() || in.Index <= 0 {
		return nil, "its input is not a list"
	}
	rest := []byte{'['}
	for i, it := range s.input[n:] {
		if i > 0 {
			rest = append(rest, ',')
		}
		rest = append(rest, it...)
	}
	rest = append(rest, ']')
	out := make([]byte, 0, len(body)-len(in.Raw)+len(rest))
	out = append(out, body[:in.Index]...)
	out = append(out, rest...)
	out = append(out, body[in.Index+len(in.Raw):]...)
	id, _ := json.Marshal(k.replyID)
	return withField(out, "previous_response_id", id), ""
}

// placedAhead says s's input item n is magpie's placeholder reasoning
// (placedNoReasoning) where k's output item i, which isn't reasoning,
// would be next: reasonFirst gave the step the reply made with no
// reasoning one to lead with. A reasoning item of the reply is never
// passed over so, nor is reasoning magpie didn't put in: what an item
// says is still compared strictly.
func (k *codexKept) placedAhead(i int, s *codexTurnShape, n int) bool {
	return s.placed && n+1 < len(s.input) && i < len(k.sealed) && !k.sealed[i] &&
		s.sums[n] != k.output[i] && placedNoReasoning(s.input[n])
}

// asRelayed says s's input item n is k's output item i as magpie handed
// it on and got it back (codexRelayedItem): reasoning made a summary is
// that summary as it is; a message is compared without its phase, a
// function call with its arguments as the JSON they say.
func (k *codexKept) asRelayed(i int, s *codexTurnShape, n int) bool {
	if i >= len(k.relayed) {
		return false
	}
	return codexLooselyIs(k.relayed[i], s, n)
}

// codexLooselyIs says s's input item n is the item whose relayed digest
// (codexRelayedItem) is want, as it comes or as codexLooseItem has it;
// false for a zero want.
func codexLooselyIs(want itemSum, s *codexTurnShape, n int) bool {
	if want == (itemSum{}) {
		return false
	}
	if s.sums[n] == want {
		return true
	}
	sum, ok := codexLooseItem(s.input[n])
	return ok && sum == want
}

// replayedTurnless says s's input item n is k's output item i replayed
// without the metadata the upstream gave it, where that metadata was a
// turn_id alone (codexTurnlessItem) and the input item has none at all:
// Codex keeps no plain metadata, so after its socket to magpie is made
// again it sends its history back without it (#10297, rodrigueez: a
// message's and a custom tool's call's metadata.turn_id sent the second
// turn whole, 60,905 bytes for 22,803). Only that one-way absence is let
// go: an input item with metadata of its own, a turn_id that differs
// included, is compared strictly.
func (k *codexKept) replayedTurnless(i int, s *codexTurnShape, n int) bool {
	if i >= len(k.turnless) || k.turnless[i].sum == (itemSum{}) {
		return false
	}
	if !codexNoMetadata(s.input[n]) {
		return false
	}
	t := k.turnless[i]
	return s.sums[n] == t.sum || codexLooselyIs(t.relayed, s, n)
}

// saidAgain says s's input item n is k's output item i, a reasoning item
// that carried its text, come back as the same text in another shape
// (codexSaid).
func (k *codexKept) saidAgain(i int, s *codexTurnShape, n int) bool {
	return i < len(k.said) && codexSaysAgain(k.said[i], s.input[n])
}

// codexSaid is what a reasoning item an upstream wrote with its text in
// it says, as that text can come back once magpie has handed it on:
// a digest of each way it may be written (texts; none for an item with
// no text, such as one only sealed) and of its seal (zero for none).
//
// magpie itself carries such a text over in another shape each time:
// to a Responses client as one summary of its own (magpieMadeReasoning),
// from a Chat client's reasoning_content as a reasoning_text part with no
// summary (the replay rebuild in responses.go), and to an upstream that
// wants it back with the summary copied into a reasoning_text part
// (withReasoningText). So the item never came back as the upstream wrote
// it, and every turn after a DeepSeek reply's reasoning went whole
// (#10640, opencode-go: "the last reply's item 2 of 4 is not next in the
// input (reasoning is; …)"). A Chat client is streamed a summary's parts
// with a blank line between them, so that is one of the ways too.
type codexSaid struct {
	texts []itemSum
	seal  itemSum
}

// codexReasoningParts is a reasoning item's text parts and seal, false
// for any other item.
func codexReasoningParts(raw []byte) (content, summary []rText, seal string, ok bool) {
	var it struct {
		Type    string  `json:"type"`
		Summary []rText `json:"summary"`
		Content []rText `json:"content"`
		Seal    string  `json:"encrypted_content"`
	}
	if decodeJSONView(raw, &it) != nil || it.Type != "reasoning" {
		return nil, nil, "", false
	}
	return it.Content, it.Summary, it.Seal, true
}

// codexJoined is parts' text joined by sep, only those of typ if typ
// isn't empty.
func codexJoined(parts []rText, typ, sep string) string {
	var b strings.Builder
	first := true
	for _, p := range parts {
		if typ != "" && p.Type != typ {
			continue
		}
		if !first {
			b.WriteString(sep)
		}
		first = false
		b.WriteString(p.Text)
	}
	return b.String()
}

// codexSaidOf is raw's codexSaid, zero for an item that isn't reasoning
// or carries no text.
func codexSaidOf(raw []byte) codexSaid {
	content, summary, seal, ok := codexReasoningParts(raw)
	if !ok {
		return codexSaid{}
	}
	var said codexSaid
	for _, t := range []string{
		codexJoined(content, "reasoning_text", ""),
		codexJoined(summary, "", ""),
		codexJoined(summary, "", "\n\n"),
	} {
		if sum := sha256.Sum256([]byte(t)); t != "" && !slices.Contains(said.texts, sum) {
			said.texts = append(said.texts, sum)
		}
	}
	if len(said.texts) > 0 && seal != "" {
		said.seal = sha256.Sum256([]byte(seal))
	}
	return said
}

// codexSaysAgain says raw is a reasoning item whose text, its
// reasoning_text parts or else its summaries, is one of the ways want's
// may come back, and whose seal, if it has one, is want's own. An item
// that carries no text, or another seal, is never taken so: what it
// holds can't be told.
func codexSaysAgain(want codexSaid, raw []byte) bool {
	if len(want.texts) == 0 {
		return false
	}
	content, summary, seal, ok := codexReasoningParts(raw)
	if !ok || seal != "" && sha256.Sum256([]byte(seal)) != want.seal {
		return false
	}
	t := codexJoined(content, "reasoning_text", "")
	if t == "" {
		t = codexJoined(summary, "", "")
	}
	return t != "" && slices.Contains(want.texts, sha256.Sum256([]byte(t)))
}

// codexWithoutTurnID is raw without its metadata, when that metadata is
// an object holding a non-empty turn_id string and nothing else; false
// for any other item. An upstream (chatgpt.com, and relays in front of
// it) marks its output items so, and Codex replays them without it
// (codexNoMetadata).
func codexWithoutTurnID(raw []byte) ([]byte, bool) {
	md := topGet(raw, "metadata")
	if !md.IsObject() {
		return nil, false
	}
	members := 0
	md.ForEach(func(gjson.Result, gjson.Result) bool {
		members++
		return true
	})
	if id := md.Get("turn_id"); members != 1 || id.Type != gjson.String || id.Str == "" {
		return nil, false
	}
	return withoutTopMember(raw, "metadata"), true
}

// codexNoMetadata says an input item has no metadata at all (absent or
// null), as Codex replays an item whose metadata was a turn_id alone.
func codexNoMetadata(raw []byte) bool {
	md := topGet(raw, "metadata")
	return !md.Exists() || md.Type == gjson.Null
}

// codexTurnless is an output item's digests without its metadata
// (codexKept.turnless): sum as codexSocketItem has it, relayed as
// codexRelayedItem does (zero where the item comes back as written).
type codexTurnless struct {
	sum, relayed itemSum
}

// codexTurnlessItem is raw's codexTurnless when its metadata is an object
// holding a non-empty turn_id string and nothing else; zero otherwise, so
// any other metadata stays strictly compared.
func codexTurnlessItem(raw []byte) codexTurnless {
	bare, ok := codexWithoutTurnID(raw)
	if !ok {
		return codexTurnless{}
	}
	sum, ok := codexSocketItem(bare)
	if !ok {
		return codexTurnless{}
	}
	relayed, _ := codexRelayedItem(bare)
	return codexTurnless{sum: sum, relayed: relayed}
}

// codexRelayedItem is the digest of an upstream's output item as it comes
// back after magpie handed it to the client, false for one that comes
// back as the upstream wrote it. The client sends it back so, and the
// turn still carries on from the reply the upstream holds: an assistant
// message with no phase is given one (phase.go), and a translated turn
// (Responses to Responses, as a relay that turned Codex's custom tools
// away is sent) is rebuilt with none, so a message is compared without
// any; a function call a translated turn rebuilds has its arguments
// written again (a custom tool's input in {"input":…}, json.Marshal's
// escapes and spacing), so its arguments are compared as the JSON they
// say (codexLooseItem); reasoning written as text is made into a summary
// (magpieMadeReasoning), its seal left out. A third-party model writes
// these (Max on Discord: every Codex turn went to a Responses provider
// whole, 14 MB of images each time; #10297, a phase and a custom tool's
// call each sent the turn after whole, 33.8 MB over three).
func codexRelayedItem(raw []byte) (itemSum, bool) {
	it := gjson.ParseBytes(raw)
	switch it.Get("type").String() {
	case "message", "function_call":
		return codexLooseItem(raw)
	case "reasoning":
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			return itemSum{}, false
		}
		made := magpieMadeReasoning(m)
		if made == nil {
			return itemSum{}, false
		}
		b, err := json.Marshal(made)
		if err != nil {
			return itemSum{}, false
		}
		return codexSocketItem(b)
	}
	return itemSum{}, false
}

// codexLooseItem is an item's digest as codexSocketItem has it, a
// message's without its phase and a function call's with its arguments
// written as codexSameJSON writes them; false for any other item, and for
// a call whose arguments aren't JSON. What the item says is compared as
// strictly as before: only how it is written is let go.
func codexLooseItem(raw []byte) (itemSum, bool) {
	switch topGet(raw, "type").String() {
	case "message":
		return codexUnphasedItem(raw)
	case "function_call":
		args := topGet(raw, "arguments")
		if args.Type != gjson.String {
			return itemSum{}, false
		}
		same, ok := codexSameJSON(args.Str)
		if !ok {
			return itemSum{}, false
		}
		b, err := json.Marshal(same)
		if err != nil {
			return itemSum{}, false
		}
		return codexSocketItem(withField(withoutTopMember(raw, "arguments"), "arguments", b))
	}
	return itemSum{}, false
}

// codexSameJSON is s, a JSON text, written one way for any two that say
// the same: keys sorted, no spacing, no escape a string doesn't need (not
// json.Marshal's \u0026 for &), each number as it was written.
func codexSameJSON(s string) (string, bool) {
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil || d.More() {
		return "", false
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if e.Encode(v) != nil {
		return "", false
	}
	return strings.TrimSuffix(b.String(), "\n"), true
}

// codexItemShape is an output item's kind and a digest of each of its
// members as codexSocketItem compares them: enough to say which of them
// an input item differs in, never what either holds.
type codexItemShape struct {
	kind    string
	members map[string]itemSum
}

// size is about how many bytes a reply's item noted for the next turn
// takes: sh, and its digests beside it (codexKept).
func (sh codexItemShape) size() int {
	n := 256 + len(sh.kind)
	for name := range sh.members {
		n += 96 + len(name)
	}
	return n
}

// codexShapeOf is raw's codexItemShape; nil members for one that isn't an
// object.
func codexShapeOf(raw []byte) codexItemShape {
	sh := codexItemShape{kind: codexItemKind(raw)}
	d := itemDigest{t: tidy{html: true, bare: true}}
	if !d.write(raw) {
		return sh
	}
	sh.members = map[string]itemSum{}
	eachMember(d.buf, func(k, v []byte) bool {
		if name, ok := keyName(k); ok {
			sh.members[string(name)] = sha256.Sum256(v)
		}
		return true
	})
	return sh
}

// codexInputWhence is, for the log, where s's input item n came from:
// magpie's placeholder reasoning, an input magpie rebuilt (a translated
// turn), the client's with placeholders magpie put in, or the client's as
// it sent it. "As the client sent it" was said of an input magpie had
// given its placeholder, which read as the client's own (#10684).
func codexInputWhence(s *codexTurnShape, n int, rebuilt bool) string {
	switch {
	case s.placed && placedNoReasoning(s.input[n]):
		return "the item a placeholder magpie put in, not the client's"
	case rebuilt:
		return "the input rebuilt by magpie"
	case s.placed:
		return "the client's input with placeholder reasoning magpie put in"
	}
	return "the input as the client sent it"
}

// against says, for the log, how in differs from the output item sh is:
// the reply's item's kind, the members that differ (by name), and where
// the input came from (codexInputWhence).
func (sh codexItemShape) against(in []byte, whence string) string {
	other := codexShapeOf(in)
	var differ []string
	for k, v := range sh.members {
		if w, ok := other.members[k]; !ok || w != v {
			differ = append(differ, k)
		}
	}
	for k := range other.members {
		if _, ok := sh.members[k]; !ok {
			differ = append(differ, k)
		}
	}
	slices.Sort(differ)
	what := "the reply's is " + sh.kind
	if len(differ) > 0 {
		what += ", differing in " + strings.Join(differ, ", ")
	}
	return what + "; " + whence
}

// codexUnphasedItem is a message item's digest as codexSocketItem has it,
// without its phase; false for any other item.
func codexUnphasedItem(raw []byte) (itemSum, bool) {
	if topGet(raw, "type").String() != "message" {
		return itemSum{}, false
	}
	if !topGet(raw, "phase").Exists() {
		return codexSocketItem(raw)
	}
	return codexSocketItem(withoutTopMember(raw, "phase"))
}

// codexItemKind is an input item's type (and an assistant's role) for the
// log, never what it says.
func codexItemKind(raw []byte) string {
	typ := topGet(raw, "type").String()
	if typ == "" {
		typ = "message"
	}
	if role := topGet(raw, "role").String(); typ == "message" && role != "" {
		return role + " message"
	}
	return typ
}

// withField is body, a JSON object, with key set to raw ahead of the rest.
func withField(body []byte, key string, raw []byte) []byte {
	rest := bytes.TrimSpace(body[1:])
	out := make([]byte, 0, len(body)+len(key)+len(raw)+4)
	out = append(out, '{')
	k, _ := json.Marshal(key)
	out = append(out, k...)
	out = append(out, ':')
	out = append(out, raw...)
	if len(rest) > 0 && rest[0] != '}' {
		out = append(out, ',')
	}
	return append(out, rest...)
}

// codexReplyItem is a response.output_item.done frame's item's digest.
func codexReplyItem(frame []byte) (itemSum, bool) {
	it := topGet(frame, "item")
	if !it.IsObject() {
		return itemSum{}, false
	}
	return codexSocketItem([]byte(it.Raw))
}
