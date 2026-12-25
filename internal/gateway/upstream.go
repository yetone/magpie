package gateway

import (
	"bytes"
	"cmp"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unsafe"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// quotaModel is the model a reply's usage.quota says the request was
// counted against (Usage.Counted): WorkBuddy's, which may name another than
// the reply's chunks do (deepseek-v4.1-flash-economy for deepseek-v4.1-flash,
// suspen on Discord). Only the usage's own quota counts, never the content;
// "" when it names none, or what it names is not a model's name.
func quotaModel(raw json.RawMessage) string {
	if len(raw) == 0 || raw[0] != '{' {
		return ""
	}
	var q struct {
		Model json.RawMessage `json:"model"`
	}
	var s string
	if json.Unmarshal(raw, &q) != nil || json.Unmarshal(q.Model, &s) != nil {
		return ""
	}
	if s = strings.TrimSpace(s); len(s) > 128 || strings.ContainsFunc(s, unicode.IsControl) {
		return ""
	}
	return s
}

// upstreamOf is the provider an aggregator's reply (a JSON body, or one
// event of its stream) says answered behind it, "" when it says none.
// OpenRouter names it in a top-level "provider" — a Chat body and every
// chunk of its stream, an Anthropic Messages body — and in a Messages
// stream's message_start, as message.provider (seen 2026-10-05: DeepInfra,
// StreamLake). Its Responses replies name none. ClinePass (api.cline.bot)
// names it in a Chat choice's provider_metadata, as
// gateway.routing.finalProvider: under delta in a stream's chunk, under
// message in one body (#2847, smart-lty). Only those places count: a
// choice's content is the model's, and providerAttempts inside routing
// lists every provider tried, not the one that answered.
func upstreamOf(b []byte) string {
	if !bodyHas(b, `"provider"`) && !bodyHas(b, `"finalProvider"`) {
		return ""
	}
	type routed struct {
		ProviderMetadata struct {
			Gateway struct {
				Routing struct {
					FinalProvider json.RawMessage `json:"finalProvider"`
				} `json:"routing"`
			} `json:"gateway"`
		} `json:"provider_metadata"`
	}
	var v struct {
		Provider json.RawMessage `json:"provider"`
		Message  struct {
			Provider json.RawMessage `json:"provider"`
		} `json:"message"`
		Response struct {
			Provider json.RawMessage `json:"provider"`
		} `json:"response"`
		Choices []struct {
			Delta   routed `json:"delta"`
			Message routed `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	raws := []json.RawMessage{v.Provider, v.Message.Provider, v.Response.Provider}
	for _, c := range v.Choices {
		raws = append(raws, c.Delta.ProviderMetadata.Gateway.Routing.FinalProvider, c.Message.ProviderMetadata.Gateway.Routing.FinalProvider)
	}
	for _, raw := range raws {
		var s string // a request's provider options echoed back are an object
		if json.Unmarshal(raw, &s) == nil {
			if s = strings.TrimSpace(s); s != "" && len(s) <= 64 {
				return s
			}
		}
	}
	return ""
}

// upstreamStop is why a reply (a JSON body, or one event of its stream)
// says it ended, in the upstream's own words: an Anthropic stop_reason, a
// Chat finish_reason, a Responses reply's status and the reason it was
// incomplete. Kept with the request, so a reply that ended too soon shows
// what the upstream said of it — a relay's "end_turn" after a few words,
// or nothing at all (蓝猫 on Discord). "" when this one says none.
func upstreamStop(b []byte) string {
	if !mayStop(b) {
		return "" // v, which escapes to the decode, made only for a stop
	}
	var v stopFacts
	return upstreamStopIn(b, &v)
}

// eventBytes is an event's data as bytes for the readers of every event
// that take them, its own bytes, not a copy: each reads them and none
// writes them (chatTail.see, searchTally.see, upstreamStop, upstreamOf,
// upstreamTier). A copy for each was five allocations an event of every
// translated reply.
func eventBytes(data string) []byte {
	return unsafe.Slice(unsafe.StringData(data), len(data))
}

// mayStop says whether b may name a stop upstreamStop reads, without
// decoding it: a stop_reason; a Responses event's status (its type starts
// "response.", but only an event with its response carries one, not each
// delta); or a finish_reason that is not null (a Chat stream names one,
// null, in every chunk till the last). Each delta of a Responses or Chat
// stream was decoded for it, a Responses one by encoding/json, since its
// "delta" is text where stopFacts reads an object.
func mayStop(b []byte) bool {
	if bodyHas(b, `stop_reason"`) || bodyHas(b, `"response.`) && bodyHas(b, `status"`) {
		return true
	}
	const key = `finish_reason"`
	for i := 0; ; {
		j := bodyIndex(b[i:], key)
		if j < 0 {
			return false
		}
		i += j + len(key)
		k := skipJSONSpace(b, i)
		if k < len(b) && b[k] == ':' {
			k = skipJSONSpace(b, k+1)
		}
		if !bytes.HasPrefix(b[k:], []byte("null")) {
			return true
		}
	}
}

// stopFacts is what upstreamStop reads of an event.
type stopFacts struct {
	Type       string `json:"type"`
	StopReason string `json:"stop_reason"`
	Delta      struct {
		StopReason string `json:"stop_reason"`
	} `json:"delta"`
	Choices []struct {
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Response struct {
		Status            string `json:"status"`
		IncompleteDetails *struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
	} `json:"response"`
}

// upstreamStopIn is upstreamStop reading into v, which it zeroes first: a
// stream's reader keeps one for its events.
func upstreamStopIn(b []byte, v *stopFacts) string {
	if !mayStop(b) {
		return ""
	}
	*v = stopFacts{}
	if decodeJSON(b, v) != nil {
		return ""
	}
	return v.stop()
}

// stop is the stop an event read into v names.
func (v *stopFacts) stop() string {
	switch {
	case v.Delta.StopReason != "":
		return v.Delta.StopReason
	case v.StopReason != "":
		return v.StopReason
	case strings.HasPrefix(v.Type, "response.") && v.Response.Status != "" && v.Response.Status != "in_progress" && v.Response.Status != "queued":
		if d := v.Response.IncompleteDetails; d != nil && d.Reason != "" {
			return v.Response.Status + ": " + d.Reason
		}
		return v.Response.Status
	}
	for _, c := range v.Choices {
		if c.FinishReason != "" {
			return c.FinishReason
		}
	}
	return ""
}

// replyEnds says whether an upstream's event ends the reply, read as the
// protocol it was asked in, stop being what upstreamStop read of it: an
// Anthropic message_stop or error, or a message_delta's stop_reason; a
// Responses response.completed, response.incomplete, response.failed or
// error; a Gemini chunk's finishReason (geminiEnds); a Chat
// finish_reason. Another protocol's end, or Anthropic's events with their
// type left out, end nothing: the decoder reads nothing of them, and a
// stream told whole on one became a completed reply that said nothing,
// which the agent took as its turn's end and didn't ask again (#1933).
func replyEnds(proto provider.Protocol, data, stop string) bool {
	switch {
	case proto == provider.Anthropic:
		t := eventType(data)
		return t == "message_stop" || t == "error" || t == "message_delta" && stop != ""
	case proto == provider.Responses:
		t := eventType(data)
		return t == "error" || strings.HasPrefix(t, "response.") && (lastEvent(t) || stop != "")
	case geminiKin(proto):
		return stop != "" || geminiEnds([]byte(data))
	}
	return stop != ""
}

// eventType is an event's own "type", "" when it names none.
//
// It is read as decoding the event into a struct with a Type field
// reads it (eventTypeDecoded): any valid JSON object, its member named
// "type" in any case, the last of them, a string. A translated stream
// asks it of every event, twice (saidOver, replyEnds), and the decode
// allocated six times an event; this reads data in place, and a plain
// type is data's own bytes.
func eventType(data string) string {
	if len(data) >= validMemoMin {
		return eventTypeDecoded(data)
	}
	b := unsafe.Slice(unsafe.StringData(data), len(data)) // read, never written
	if !jsonCheck(b) {
		return ""
	}
	lead := skipJSONSpace(b, 0)
	if b[lead] != '{' {
		return ""
	}
	v0, v1 := -1, -1
	eachMemberAt(b[lead:], func(k0, k1, s, e int) bool {
		if typeKey(b[lead+k0 : lead+k1]) {
			v0, v1 = lead+s, lead+e
		}
		return true
	})
	if v0 < 0 || b[v0] != '"' {
		return "" // none, null, or not a string
	}
	if plainASCII(b[v0+1 : v1-1]) {
		return data[v0+1 : v1-1]
	}
	t, _ := unquoteJSON(b[v0:v1])
	return t
}

// typeKey tells whether a quoted key names "type" as encoding/json
// matches a field's name to it: in any case. No rune outside ASCII folds
// to t, y, p or e.
func typeKey(quoted []byte) bool {
	if len(quoted) == 6 {
		k := quoted[1:5]
		return k[0]|0x20 == 't' && k[1]|0x20 == 'y' && k[2]|0x20 == 'p' && k[3]|0x20 == 'e'
	}
	if bytes.IndexByte(quoted, '\\') < 0 {
		return false
	}
	s, _ := unquoteJSON(quoted)
	return strings.EqualFold(s, "type")
}

// eventTypeDecoded is eventType by decoding: a long event's, which the
// validity memo would remember for nothing.
func eventTypeDecoded(data string) string {
	var v struct {
		Type json.RawMessage `json:"type"`
	}
	var t string
	if json.Unmarshal([]byte(data), &v) != nil || json.Unmarshal(v.Type, &t) != nil {
		return ""
	}
	return t
}

// carriedError is the error an upstream's event carries where its
// protocol's decoder can't read it: an error that is a string,
// {"type":"error","error":"…"} (#1933), or one whose other fields aren't
// the shape the protocol gives them. Read as nothing, the stream went on
// to end as a whole reply with nothing in it, and the agent didn't try
// again. ok is false for an event that carries no error.
func carriedError(data string) (ev Event, ok bool) {
	var v struct {
		Type     json.RawMessage `json:"type"`
		Error    json.RawMessage `json:"error"`
		Response json.RawMessage `json:"response"`
	}
	if json.Unmarshal([]byte(data), &v) != nil {
		return Event{}, false
	}
	var t string
	json.Unmarshal(v.Type, &t)
	var r struct {
		Error json.RawMessage `json:"error"`
	}
	json.Unmarshal(v.Response, &r)
	if t != "error" && t != "response.failed" && !carries(v.Error) && !carries(r.Error) {
		return Event{}, false
	}
	code, status, said := filterRefused(data)
	if status == 0 {
		// the status the error names for itself (#4855), else the one
		// its code and words stand for (#9421)
		status = cmp.Or(namedStatusOf(r.Error), namedStatusOf(v.Error), eventStatus(data))
	}
	return Event{Kind: KError, Text: provider.SaidTyped(streamErrorText(data, r.Error, v.Error), []byte(data)), Code: code, Status: status, Said: said,
		Resets: saidResets(data, time.Now()), VendorCode: streamErrorCode(data, code), ErrType: streamErrType(data)}, true
}

// eventStatus is the status an upstream's error event (its data) stands
// for, as the hold reads the same event relayed untranslated (eventOf):
// the status it names for itself (namedEventStatus), else the one its
// code, type and words stand for (streamStatus). A decoder keeps only the
// error's message, so a translated reply was read by its message alone:
// a Responses stream's server_is_overloaded, its message not saying
// overloaded, failed as a 502 and was rested as any failure, where the
// same stream relayed to a Responses client was a 529 (#9421). 0 when the
// event is no error, a refusal (the decoder's filterRefused reads those),
// or an error of no status of its own (eventOf's 502).
func eventStatus(data string) int {
	if s := namedEventStatus(data); s != 0 {
		return s
	}
	kind, status, _ := eventOf("", []byte(data))
	if kind != eventError || status == http.StatusBadGateway {
		return 0
	}
	return status
}

// streamErrorCode is the vendor's own code for an upstream's error event (its
// data), a string: its response's error's, its error's, or a Responses
// error event's own. "" when it names none, or when the event is a
// refusal (refused, filterRefused's code), whose code is the Event's own.
// A client is told it as the vendor said it (#9421): a Responses client's
// response.failed said server_error for every upstream error.
func streamErrorCode(data, refused string) string {
	if refused != "" {
		return ""
	}
	// OpenRouter's canonical type, where it is a code clients know: its
	// Responses error says invalid_prompt or server_error for a
	// conversation too long, and its Chat error a number
	switch name, _ := provider.TypedError([]byte(data)); name {
	case "context_length_exceeded", "rate_limit_exceeded":
		return name
	}
	paths := []string{"response.error.code", "error.code"}
	if gjson.Get(data, "type").String() == "error" {
		paths = append(paths, "code")
	}
	for _, path := range paths {
		// a code is a word: a relay's sentence there is its message's
		if c := gjson.Get(data, path); c.Type == gjson.String && c.String() != "" && len(c.String()) <= 128 && !strings.ContainsFunc(c.String(), unicode.IsSpace) {
			return c.String()
		}
	}
	return ""
}

// streamErrType is what an upstream's error event (its data) calls the
// error, as a relayed stream's is noted (usageSniffer): the usage row of a
// translated reply said none.
func streamErrType(data string) string {
	b := []byte(data)
	if gjson.GetBytes(b, "type").String() == "response.failed" {
		e := gjson.GetBytes(b, "response.error")
		if !e.IsObject() {
			return ""
		}
		b = append(append([]byte(`{"error":`), withErrorType(json.RawMessage(e.Raw), b)...), '}')
	}
	return provider.ErrorType(b)
}

// streamErrorText is what an upstream's error event says: the message of
// the first of errs that has one (an object's message or type, or a
// string), else the event as provider.APIError reads it. Never "": an
// error said with no words is still told as one.
func streamErrorText(data string, errs ...json.RawMessage) string {
	for _, raw := range errs {
		if !carries(raw) {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil {
			if s = strings.TrimSpace(s); s != "" {
				return s
			}
			continue
		}
		var e struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		}
		if json.Unmarshal(raw, &e) == nil {
			if m := strings.TrimSpace(e.Message); m != "" {
				return m
			}
			if e.Type != "" {
				return e.Type
			}
		}
	}
	return provider.APIError([]byte(data), "the upstream reported an error")
}

// saidResets is when the limit an upstream's error event refused the
// request for renews, as the event says it: resets_at (unix seconds) or
// resets_in_seconds on its error, as ChatGPT's usage_limit_reached and
// doubao-work's doubao_quota carry them. Zero when it says neither. Kept
// as the event's Resets, the account rests till then (resetsOn), and the
// error magpie writes in the client's own shape says it too (resetsSaid):
// read from neither, doubao-work's monthly allowance, said in its stream
// after reasoning, rested a quarter of an hour (aaron0x10 on X).
func saidResets(data string, now time.Time) time.Time {
	var v struct {
		Error    json.RawMessage `json:"error"`
		Response json.RawMessage `json:"response"`
	}
	if json.Unmarshal([]byte(data), &v) != nil {
		return time.Time{}
	}
	var r struct {
		Error json.RawMessage `json:"error"`
	}
	json.Unmarshal(v.Response, &r)
	for _, raw := range []json.RawMessage{v.Error, r.Error} {
		var e struct {
			At int64 `json:"resets_at"`
			In int64 `json:"resets_in_seconds"`
		}
		if !carries(raw) || json.Unmarshal(raw, &e) != nil {
			continue
		}
		if t := time.Unix(e.At, 0); e.At > 0 && t.After(now) {
			return t
		}
		if e.In > 0 {
			return now.Add(time.Duration(e.In) * time.Second)
		}
	}
	return time.Time{}
}

// carries says whether a JSON value is there and not null.
func carries(raw json.RawMessage) bool {
	s := bytes.TrimSpace(raw)
	return len(s) > 0 && string(s) != "null"
}
