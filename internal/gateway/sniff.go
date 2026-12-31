package gateway

import (
	"bytes"
	"cmp"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"unsafe"

	"github.com/yetone/magpie/internal/provider"
)

// sniffEventMost is the longest stream event read for its usage, as long as
// sse.go's readers take a line. A reply echoes the request's tools in its
// last event, so a turn with a thousand tools has one of megabytes, with the
// usage in it (#5505).
const sniffEventMost = 32 << 20

// usageSniffer picks the usage block out of a provider reply that is being
// copied to the client untouched. Streams are read line by line as they
// pass; a plain JSON body is kept and parsed at the end.
type usageSniffer struct {
	proto provider.Protocol
	sse   bool
	buf   []byte
	data  []byte // SSE data lines of the event in progress
	// where each event is decoded (sniffOnce.decode, upstreamStopIn),
	// one for the reply rather than one on the heap an event
	union sniffUnion
	stop  stopFacts
	over  bool // the JSON body outgrew the cap; give up on it
	u     Usage
	// end: how far data's lines may be one whole value (dataWhole)
	end jsonEnd
	// served: the model the reply says answered it, the last it named
	served string
	// servedHead: the model a stream event's headers named, as the
	// ChatGPT backend says the model that ran the turn (servedInEvent);
	// it wins over the model the reply's body names
	servedHead string
	// ended: the stream's last event went by (message_stop, [DONE],
	// response.completed …) or an error that ends it
	ended bool
	// failed: what an explicit error event said; a terminal event can end
	// the stream successfully or with a failure despite its HTTP 200.
	failed      string
	failedEvent string // the error event's data as it was decoded, not just an SSE event name
	// failedNamed: the status the error frame named for itself (#4855),
	// else the one its code and words stand for (eventStatus, #9464)
	// when that is a 429 or a 5xx; 0 for neither
	failedNamed int
	// tail: what a Chat stream's chunks say of its end (chatTail)
	tail chatTail
	// found: the searches the reply ran by itself (searchTally)
	found searchTally
	// resp: the Responses stream's own response, as far as it went: what
	// a response.failed magpie ends it with carries (streamFailure)
	resp respTail
	// probe: the native tail of a reply asked for a short probe's worth
	probe *probeTail
	// prompt: the reply's prompt as one count, on a wire that counts it
	// on more than one chunk (promptCount)
	prompt promptCount
}

// respTail is what a Responses stream said of its response before it
// ended: the id and created_at its events named, and the sequence_number
// the next event takes; model is the caller's, the one that answered.
type respTail struct {
	id      string
	created int64
	next    int64
	model   string
}

func newSniffer(proto provider.Protocol, contentType string) *usageSniffer {
	return &usageSniffer{proto: proto, sse: strings.HasPrefix(contentType, "text/event-stream")}
}

func (s *usageSniffer) write(b []byte) {
	if !s.sse {
		if len(s.buf)+len(b) > 8<<20 {
			s.over = true
			return
		}
		s.buf = append(s.buf, b...)
		return
	}
	// a write's whole lines are read where they are; only a line begun in
	// an earlier write is held, and joined to its end. Every write was
	// copied after what was held, ~50 KB of a long reply's buffer.
	if len(s.buf) > 0 {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			s.buf = append(s.buf, b...)
			s.runaway()
			return
		}
		s.buf = append(s.buf, b[:i]...)
		s.line(bytes.TrimSuffix(s.buf, []byte{'\r'}))
		// a buffer a long line grew past 64 KB is let go
		if cap(s.buf) > 64<<10 {
			s.buf = nil
		} else {
			s.buf = s.buf[:0]
		}
		b = b[i+1:]
	}
	for {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			break
		}
		s.line(bytes.TrimSuffix(b[:i], []byte{'\r'}))
		b = b[i+1:]
	}
	s.buf = append(s.buf, b...)
	s.runaway()
}

// runaway lets go of a held line past sniffEventMost: it is not one we can
// use.
func (s *usageSniffer) runaway() {
	if len(s.buf) > sniffEventMost {
		if s.probe != nil {
			s.probe.invalid = true
		}
		s.buf = nil
		s.data, s.end = nil, jsonEnd{}
	}
}

func (s *usageSniffer) line(line []byte) {
	if len(line) == 0 {
		s.flushEvent()
		return
	}
	if s.probe != nil && bytes.HasPrefix(line, []byte("event:")) {
		s.probe.named = true
	}
	if rest, ok := bytes.CutPrefix(line, []byte("event:")); ok && lastEvent(bytesStr(bytes.TrimSpace(rest))) {
		s.ended = true // the name says so even when the data is too big to read
		switch string(bytes.TrimSpace(rest)) {
		case "error", "response.failed":
			s.failed = "upstream stream failed"
		}
	}
	if rest, ok := bytes.CutPrefix(line, []byte("data:")); ok {
		rest = bytes.TrimPrefix(rest, []byte{' '})
		if len(s.data)+len(rest)+1 > sniffEventMost {
			if s.probe != nil {
				s.probe.invalid = true
			}
			s.data, s.end = nil, jsonEnd{} // never let an unbounded event accumulate
			return
		}
		first := len(s.data) == 0
		if first {
			// most events are one line whole: read where it lies, not
			// from a copy
			whole := bytes.TrimSpace(rest)
			if s.plain(whole) {
				return
			}
			if json.Valid(whole) {
				s.parse(whole)
				return
			}
		}
		if !first {
			s.data = append(s.data, '\n')
		}
		s.data = append(s.data, rest...)
		// Relays also send one JSON event per data line without blank separators.
		// Parse a complete value now, but keep incomplete multiline JSON.
		if !first && s.dataWhole() {
			s.flushEvent()
		}
	}
}

// plain reads the event b, one of a reply's pieces: a delta of nothing but
// its place and its text says nothing parse looks for but its number.
// Hundreds of them are most of a reply. False is an event parse reads.
func (s *usageSniffer) plain(b []byte) bool {
	if s.probe != nil {
		return false
	}
	switch s.proto {
	case provider.Responses, provider.Anthropic:
	default:
		return false
	}
	var h eventHead
	if !h.read(b) || h.more {
		return false
	}
	if s.proto == provider.Anthropic {
		if !h.is("content_block_delta") || len(s.found.pending) > 0 {
			return false
		}
		_, _, ok := h.piece()
		return ok
	}
	typ := h.typed()
	if !strings.HasPrefix(typ, "response.") || !strings.HasSuffix(typ, ".delta") {
		return false
	}
	if !h.seq.there() {
		return true
	}
	n, ok := h.number(h.seq)
	if ok && int64(n) >= s.resp.next {
		s.resp.next = int64(n) + 1
	}
	return ok
}

// dataWhole says whether the event's data lines so far, two or more, are
// one whole JSON value. json.Valid is asked only once the lines may hold
// one (jsonEnd): asked on every line, it read an event sent over many
// lines from its start each time, which on an event of megabytes is
// quadratic (#5505).
func (s *usageSniffer) dataWhole() bool {
	s.end.feed(s.data[s.end.fed:])
	s.end.fed = len(s.data)
	if !s.end.may() {
		return false
	}
	if json.Valid(bytes.TrimSpace(s.data)) {
		return true
	}
	s.end.bad = true
	return false
}

// jsonEnd follows an event's data lines as they come, for dataWhole: the
// brackets they opened outside strings and not closed yet.
type jsonEnd struct {
	fed      int // bytes of the event's data read
	open     int
	some     bool // a byte other than white space
	str, esc bool // in a string; after its backslash
	// bad: the lines closed what they opened and were not one value, and
	// nothing after makes them one
	bad bool
}

func (j *jsonEnd) feed(b []byte) {
	for _, c := range b {
		switch {
		case j.esc:
			j.esc = false
		case j.str:
			switch c {
			case '\\':
				j.esc = true
			case '"':
				j.str = false
			}
		case c == '"':
			j.str, j.some = true, true
		case c == '{' || c == '[':
			j.open++
			j.some = true
		case c == '}' || c == ']':
			j.open--
			j.some = true
		case c != ' ' && c != '\t' && c != '\n' && c != '\r':
			j.some = true
		}
	}
}

// may says whether the data may be one whole value now
func (j *jsonEnd) may() bool { return !j.bad && j.some && !j.str && j.open <= 0 }

func (s *usageSniffer) flushEvent() {
	if len(s.data) > 0 {
		s.parse(bytes.TrimSpace(s.data))
	}
	// the next event's data goes in the same buffer, as parse keeps none
	// of it: each event of a reply was given one of its own. A buffer an
	// event grew past 64 KB is let go, not held for the stream's life
	if cap(s.data) > 64<<10 {
		s.data = nil
	} else {
		s.data = s.data[:0]
	}
	s.end = jsonEnd{}
}

func (s *usageSniffer) parse(b []byte) {
	if s.probe != nil {
		s.probe.see(b)
	}
	if s.sse && string(b) == "[DONE]" {
		s.ended = true
		return
	}
	// a streamed event is decoded once, for what its head and its
	// protocol's part below read (sniffOnce); an event that one decode
	// doesn't take whole is read in two, as before
	var one sniffOnce
	whole := s.sse && one.decode(s.proto, b, &s.union)
	t, ok := one.head, whole
	if s.sse && !whole {
		t, ok = sniffSlow[sniffHead](b)
	}
	if ok {
		switch {
		case lastEvent(t.Type):
			s.ended = true
		case t.Type == "":
			s.ended = s.ended || t.Error != nil // a Chat stream's error
		}
		if t.Type == "error" || t.Type == "response.failed" || t.Type == "" && t.Error != nil {
			body := b
			if t.Type == "response.failed" {
				body = nil
				if t.Response.Error != nil {
					e, _ := json.Marshal(t.Response.Error)
					body, _ = json.Marshal(map[string]any{"error": withErrorType(e, b)})
				}
			}
			s.failedEvent = string(b)
			s.failed = provider.APIError(body, "upstream stream failed")
			s.u.ErrType = provider.ErrorType(body)
			if body != nil {
				s.failedNamed = namedStatus(body)
			}
			if ev := string(b); s.failedNamed == 0 && !magpieSaid(ev) {
				// else the status its code and words stand for, as the
				// hold reads the frame held and a decoder reads it
				// translated (eventStatus): a rate_limit_exceeded
				// relayed on the last try was booked 200 (#9464). Only
				// a rate limit or a server's failure, as textStatus
				// reads words: a 4xx read from words ("invalid") would
				// book a server_error as the request's fault, and its
				// account would not rest; a request too long reads as
				// one. Words magpie wrote name none, as namedStatusOf
				// says (#4855): a peer's loop guard quotes the looped
				// text, which may say "rate limit"
				if st := eventStatus(ev); st == http.StatusTooManyRequests || st >= 500 {
					s.failedNamed = st
				}
			}
		}
	}
	s.found.see(s.proto, b)
	if up := upstreamOf(b); up != "" {
		s.u.Upstream = up
	}
	if st := upstreamStopIn(b, &s.stop); st != "" {
		s.u.Stop = st
	}
	if t := upstreamTier(b); t != "" {
		s.u.Tier = t
	}
	switch s.proto {
	case provider.Gemini:
		// a Gemini stream names no type and sends no [DONE]: its end is a
		// candidate's finishReason (geminiEnds, #1644)
		if s.sse && geminiEnds(b) {
			s.ended = true
		}
		// Factory's generateContent chunks, the same usageMetadata Code
		// Assist wraps. Relaying one used to count nothing.
		v, ok := one.Gemini, whole
		if !ok {
			v, ok = sniffSlow[sniffGemini](b)
		}
		if ok {
			s.saw(v.ModelVersion)
			s.u.add(Usage{ResponseID: kept(s.u.ResponseID, v.ResponseID)})
			if u := v.UsageMetadata; u != nil {
				s.u.add(s.prompt.fit(Usage{CacheRead: u.Cached, Output: u.Candidates + u.Thoughts, Reasoning: u.Thoughts}, u.Prompt))
			}
		}
	case provider.Chat:
		s.tail.see(b)
		v, ok := one.Chat, whole
		if !ok {
			v, ok = sniffSlow[sniffChat](b)
		}
		if ok {
			s.saw(v.Model)
			if v.Error == nil {
				s.u.add(Usage{ResponseID: kept(s.u.ResponseID, v.ID)})
			}
			if v.Usage != nil {
				s.u.add(v.Usage.streamed(&s.prompt))
			}
		}
	case provider.Responses:
		v, ok := one.Responses, whole
		if !ok {
			v, ok = sniffSlow[sniffResponses](b)
		}
		if ok {
			// what the reply's response says of the reasoning its usage
			// counts (reasoning_included.go): a stream's response.* events
			// carry it in their response, a whole reply at its top
			if r := v.Response.Reasoning; s.sse && r != nil {
				s.u.reasoningContext = kept(s.u.reasoningContext, r.context())
			} else if r := v.Reasoning; !s.sse && r != nil {
				s.u.reasoningContext = kept(s.u.reasoningContext, r.context())
			}
			if !s.sse {
				s.u.add(Usage{ResponseID: kept(s.u.ResponseID, v.ID)})
			} else if strings.HasPrefix(v.Type, "response.") {
				s.u.add(Usage{ResponseID: kept(s.u.ResponseID, v.Response.ID)})
				if v.Response.ID != "" {
					s.resp.id = kept(s.resp.id, v.Response.ID)
				}
				if v.Response.Created > 0 {
					s.resp.created = int64(v.Response.Created)
				}
				if n, ok := seqOf(v.Seq); ok && n >= s.resp.next {
					s.resp.next = n + 1
				}
			}
			s.saw(v.Response.Model)
			s.saw(v.Model)
			if s.sse && (v.Type == "response.metadata" || v.Type == "response.created") {
				if m := servedInEvent(b); m != "" {
					s.servedHead = kept(s.servedHead, m)
				}
			}
			if v.Response.Usage != nil {
				s.u.add(v.Response.Usage.usage())
			} else if v.Usage != nil {
				s.u.add(v.Usage.usage())
			}
		}
	default:
		v, ok := one.Messages, whole
		if !ok {
			v, ok = sniffSlow[sniffMessages](b)
		}
		if ok {
			if !s.sse {
				s.u.add(Usage{ResponseID: kept(s.u.ResponseID, v.ID)})
			} else if v.Type == "message_start" {
				s.u.add(Usage{ResponseID: kept(s.u.ResponseID, v.Message.ID)})
			}
			s.saw(v.Message.Model)
			s.saw(v.Model)
			if v.Message.Usage != nil {
				s.u.add(v.Message.Usage.usage())
			}
			if v.Usage != nil {
				u := v.Usage.usage()
				// a message_delta that counts the prompt counts it in
				// place of message_start's, an estimate there included
				// (deltaCountsPrompt)
				u.restart = s.sse && v.Type == "message_delta" && deltaCountsPrompt(b, *v.Usage)
				s.u.add(u)
			}
		}
	}
}

// sniffOnce is one event of a stream, decoded once for both reads of it
// in parse: its head, and the part its protocol reads. Each event of
// every relayed reply was decoded twice, once for each (a text delta's
// text scanned four times over). decode gives what the two decodes
// give, or false; an event one of them would fail is read in two.
type sniffOnce struct {
	head      sniffHead
	Gemini    sniffGemini
	Chat      sniffChat
	Responses sniffResponses
	Messages  sniffMessages
}

// sniffHead is what parse reads of every streamed event first: its type,
// and the error it may carry.
type sniffHead struct {
	Type     string   `json:"type"`
	Error    any      `json:"error"`
	Response sniffErr `json:"response"`
}

type sniffErr struct {
	Error any `json:"error"`
}

// sniffGemini is a Gemini chunk: Factory's generateContent chunks, the
// same usageMetadata Code Assist wraps.
type sniffGemini struct {
	ResponseID    string            `json:"responseId"`
	ModelVersion  string            `json:"modelVersion"`
	UsageMetadata *sniffGeminiUsage `json:"usageMetadata"`
}

type sniffGeminiUsage struct {
	Prompt     int `json:"promptTokenCount"`
	Candidates int `json:"candidatesTokenCount"`
	Thoughts   int `json:"thoughtsTokenCount"`
	Cached     int `json:"cachedContentTokenCount"`
}

type sniffChat struct {
	ID    string  `json:"id"`
	Error any     `json:"error"`
	Model string  `json:"model"`
	Usage *cUsage `json:"usage"`
}

type sniffResponses struct {
	ID    string  `json:"id"`
	Type  string  `json:"type"`
	Model string  `json:"model"`
	Usage *rUsage `json:"usage"`
	// numbers read as float64: a vendor's odd one (a fractional
	// created_at) must not cost the usage in the same event. Seq is read
	// when it is used (seqOf): as a *float64 it was an allocation in
	// every event of every Responses stream
	Seq       json.RawMessage `json:"sequence_number"`
	Reasoning *replyReasoning `json:"reasoning"`
	Response  sniffResponse   `json:"response"`
}

type sniffResponse struct {
	ID        string          `json:"id"`
	Model     string          `json:"model"`
	Created   float64         `json:"created_at"`
	Usage     *rUsage         `json:"usage"`
	Reasoning *replyReasoning `json:"reasoning"`
}

type sniffMessages struct {
	ID      string       `json:"id"`
	Type    string       `json:"type"`
	Model   string       `json:"model"`
	Usage   *aUsage      `json:"usage"`
	Message sniffMessage `json:"message"`
}

type sniffMessage struct {
	ID    string  `json:"id"`
	Model string  `json:"model"`
	Usage *aUsage `json:"usage"`
}

// sniffUnion is where sniffOnce.decode reads an event: one union per
// protocol, holding every key the head and the protocol's part read, once,
// of the same type (fields flat: decodeJSON leaves an embedded one to
// encoding/json); a key both read (an error, a type, a Responses event's
// response) is one field given to both. A reply's sniffer keeps one and
// zeroes the union before each event: a union of its own each event went
// to the heap, its address given to decodeJSON.
type sniffUnion struct {
	gemini    sniffGeminiUnion
	chat      sniffChatUnion
	responses sniffResponsesUnion
	messages  sniffMessagesUnion
}

type sniffGeminiUnion struct {
	Type          string            `json:"type"`
	Error         any               `json:"error"`
	Response      sniffErr          `json:"response"`
	ResponseID    string            `json:"responseId"`
	ModelVersion  string            `json:"modelVersion"`
	UsageMetadata *sniffGeminiUsage `json:"usageMetadata"`
}

type sniffChatUnion struct {
	ID       string   `json:"id"`
	Error    any      `json:"error"`
	Model    string   `json:"model"`
	Usage    *cUsage  `json:"usage"`
	Type     string   `json:"type"`
	Response sniffErr `json:"response"`
}

type sniffResponsesUnion struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Model     string          `json:"model"`
	Usage     *rUsage         `json:"usage"`
	Seq       json.RawMessage `json:"sequence_number"`
	Reasoning *replyReasoning `json:"reasoning"`
	Error     any             `json:"error"`
	Response  struct {
		ID        string          `json:"id"`
		Model     string          `json:"model"`
		Created   float64         `json:"created_at"`
		Usage     *rUsage         `json:"usage"`
		Reasoning *replyReasoning `json:"reasoning"`
		Error     any             `json:"error"`
	} `json:"response"`
}

type sniffMessagesUnion struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Model    string       `json:"model"`
	Usage    *aUsage      `json:"usage"`
	Message  sniffMessage `json:"message"`
	Error    any          `json:"error"`
	Response sniffErr     `json:"response"`
}

// decode reads b once for proto into its union in un (sniffUnion),
// through decodeJSONFacts: a text delta's text is stepped over, not
// decoded, and no encoding/json state is made for it. A string of plain
// ASCII is b's own bytes, not a copy: an event's type, its reply's id and
// model were copied out of every event. parse keeps what it holds past
// the event through kept.
func (o *sniffOnce) decode(proto provider.Protocol, b []byte, un *sniffUnion) bool {
	switch proto {
	case provider.Gemini:
		u := &un.gemini
		*u = sniffGeminiUnion{}
		if decodeJSONFacts(b, u) != nil {
			return false
		}
		o.head = sniffHead{Type: u.Type, Error: u.Error, Response: u.Response}
		o.Gemini = sniffGemini{ResponseID: u.ResponseID, ModelVersion: u.ModelVersion, UsageMetadata: u.UsageMetadata}
	case provider.Chat:
		u := &un.chat
		*u = sniffChatUnion{}
		if decodeJSONFacts(b, u) != nil {
			return false
		}
		o.head = sniffHead{Type: u.Type, Error: u.Error, Response: u.Response}
		o.Chat = sniffChat{ID: u.ID, Error: u.Error, Model: u.Model, Usage: u.Usage}
	case provider.Responses:
		u := &un.responses
		*u = sniffResponsesUnion{}
		if decodeJSONFacts(b, u) != nil {
			return false
		}
		r := u.Response
		o.head = sniffHead{Type: u.Type, Error: u.Error, Response: sniffErr{r.Error}}
		o.Responses = sniffResponses{ID: u.ID, Type: u.Type, Model: u.Model, Usage: u.Usage, Seq: u.Seq, Reasoning: u.Reasoning,
			Response: sniffResponse{ID: r.ID, Model: r.Model, Created: r.Created, Usage: r.Usage, Reasoning: r.Reasoning}}
	default:
		u := &un.messages
		*u = sniffMessagesUnion{}
		if decodeJSONFacts(b, u) != nil {
			return false
		}
		o.head = sniffHead{Type: u.Type, Error: u.Error, Response: u.Response}
		o.Messages = sniffMessages{ID: u.ID, Type: u.Type, Model: u.Model, Usage: u.Usage, Message: u.Message}
	}
	return true
}

// sniffSlow is json.Unmarshal of b into a new T: the two decodes of an
// event sniffOnce couldn't read whole. Its own value, so the value parse
// holds isn't moved to the heap for every event by an address taken only
// on this path.
func sniffSlow[T any](b []byte) (T, bool) {
	var v T
	err := json.Unmarshal(b, &v)
	return v, err == nil
}

// replyReasoning is a Responses reply's reasoning object.
type replyReasoning struct {
	Context string `json:"context"`
}

// context is what it names, "-" for none.
func (r *replyReasoning) context() string {
	if r.Context == "" {
		return "-"
	}
	return r.Context
}

// saw keeps a model the reply named.
func (s *usageSniffer) saw(model string) {
	if model != "" {
		s.served = kept(s.served, model)
	}
}

// seqOf is a Responses event's sequence_number, read as encoding/json
// reads a float64 and cut to an int64. One left out, null, not a number
// or out of float64's range is none.
func seqOf(raw json.RawMessage) (int64, bool) {
	if len(raw) == 0 || raw[0] != '-' && (raw[0] < '0' || raw[0] > '9') {
		return 0, false
	}
	f, err := strconv.ParseFloat(unsafe.String(&raw[0], len(raw)), 64)
	if err != nil {
		return 0, false
	}
	return int64(f), true
}

// kept is v to hold past the event it was read from: sniffOnce.decode
// leaves a string as the event's own bytes, which the next write writes
// over, so one not held already is copied. The id and model a reply
// names in each event are copied once.
func kept(held, v string) string {
	if v == held {
		return held
	}
	return strings.Clone(v)
}

// lastEvent reports whether an event of this type ends a stream.
func lastEvent(t string) bool {
	switch t {
	case "message_stop", "error", "response.completed", "response.incomplete", "response.failed":
		return true
	}
	return false
}

// whole reports whether the stream got to its last event; call it once
// the body has ended.
func (s *usageSniffer) whole() bool {
	s.drain()
	return s.ended
}

func (s *usageSniffer) drain() {
	if s.sse {
		if len(s.buf) > 0 {
			s.line(bytes.TrimSuffix(s.buf, []byte{'\r'}))
			s.buf = nil
		}
		s.flushEvent()
	}
}

// settleWhole reads a reply that came whole, once it has ended, for an
// error it carried under its success status (errorReply): told as failed,
// with what it said, not counted as an answer.
func (s *usageSniffer) settleWhole() {
	if s.sse || s.over || s.failed != "" {
		return
	}
	if _, msg, ok := errorReply(s.buf); ok {
		s.failed = msg
		s.u.ErrType = provider.ErrorType(bytes.TrimSpace(s.buf))
	}
}

// usage is what the reply reported, the model it named in Served; call it
// once the body has ended.
func (s *usageSniffer) usage() Usage {
	s.drain()
	if !s.sse && !s.over && len(s.buf) > 0 {
		s.parse(bytes.TrimSpace(s.buf))
		s.buf = nil
	}
	u := s.u
	u.Served = cmp.Or(s.servedHead, s.served)
	u.searches = s.found.count()
	return u
}
