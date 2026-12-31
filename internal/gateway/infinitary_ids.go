package gateway

import (
	"bytes"
	"net/http"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/jsonread"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// Infinitary takes a call's id only as a short name of letters, digits, _
// and -, and throws a whole reply away over any other (customCallId in its
// customApiProtocol.ts, read at v0.8.21-alpha.247; #11235). Some vendors
// give ids it refuses: Kimi's are functions.read:0. The relay passes a
// vendor's id on as it came, and so does a translation, so every turn that
// called a tool was lost on them.
//
// So Infinitary alone is given such an id as safeCallID has it, under a
// mark of its own, and the vendor is sent back exactly the one it gave:
// its id is read out of the one that comes back, and nothing is kept, so a
// chat goes on after a restart. An id Infinitary takes goes as it came, and
// one that comes back without the mark goes on as it is: a chat's earlier
// turns, another vendor's, or one Infinitary cut short on a change of
// model, whose result is under the same cut id.
//
// It is done where the request comes in and the reply goes out, for the
// relay and every translation alike: all between them reads the vendor's
// ids. Infinitary only ever asks for a stream (assertBody).

const (
	// infinitaryIDMark begins an id written anew for Infinitary. It isn't
	// anthropicIDMark, whose ids are read where a Messages turn is.
	infinitaryIDMark = "mpi_"
	// infinitaryIDMost is the longest a call's id may be there, and
	// infinitaryItemMost a Responses item's, which Pi puts after it.
	infinitaryIDMost, infinitaryItemMost = 128, 512
	// thoughtMark begins a signature LiteLLM writes into an id, which
	// Infinitary takes as it is, up to thoughtMost of it.
	thoughtMark = "__thought__"
	thoughtMost = 65536
)

var (
	infinitaryIDs   = lazyre.New(`^[A-Za-z0-9_-]{1,128}(?:\|[A-Za-z0-9_+/=.-]{1,512})?$`)
	infinitaryItems = lazyre.New(`^[A-Za-z0-9_+/=.-]{1,512}$`)
	thoughtSigs     = lazyre.New(`^[A-Za-z0-9_+/=.-]+$`) // no {1,65536}: Go's regexp has 1000 at most
)

// thoughtID is an id with a signature LiteLLM wrote into it, in its parts.
func thoughtID(id string) (own, sig string, ok bool) {
	own, sig, ok = strings.Cut(id, thoughtMark)
	return own, sig, ok && own != "" && len(sig) <= thoughtMost && thoughtSigs.MatchString(sig)
}

// infinitaryTakes says whether Infinitary takes a call's id as it is.
func infinitaryTakes(id string) bool {
	if infinitaryIDs.MatchString(id) {
		return true
	}
	own, _, ok := thoughtID(id)
	return ok && !strings.Contains(own, "|") && infinitaryIDs.MatchString(own)
}

// infinitaryID is a call's id as Infinitary takes it. One too long to be
// written so is left as it came. A Responses call's has its item's id put
// after it there, so it can have no part of its own behind it.
func infinitaryID(from provider.Protocol, id string) string {
	if id == "" {
		return id
	}
	if from != provider.Responses {
		if infinitaryTakes(id) && !strings.HasPrefix(id, infinitaryIDMark) {
			return id
		}
		if own, sig, ok := thoughtID(id); ok {
			return infinitaryID(provider.Responses, own) + thoughtMark + sig
		}
	}
	if safe := safeCallID(infinitaryIDMark, id); len(safe) <= infinitaryIDMost {
		return safe
	}
	return id
}

// vendorCallID is the id infinitaryID was given for id, or id itself when
// it didn't make it.
func vendorCallID(id string) string {
	own, sig, ok := strings.Cut(id, thoughtMark)
	if !ok {
		return rawCallID(infinitaryIDMark, id)
	}
	return rawCallID(infinitaryIDMark, own) + thoughtMark + sig
}

// infinitaryItemID is a Responses call's item id as Infinitary takes it.
// What it begins with stays, since Pi sends back only an id that begins as
// OpenAI's do.
func infinitaryItemID(id string) string {
	kind := itemKind(id)
	if id == "" || infinitaryItems.MatchString(id) && !strings.HasPrefix(id[len(kind):], infinitaryIDMark) {
		return id
	}
	if safe := kind + safeCallID(infinitaryIDMark, id[len(kind):]); len(safe) <= infinitaryItemMost {
		return safe
	}
	return id
}

// vendorItemID is the item id infinitaryItemID was given for id.
func vendorItemID(id string) string {
	kind := itemKind(id)
	return kind + rawCallID(infinitaryIDMark, id[len(kind):])
}

func itemKind(id string) string {
	for _, kind := range []string{"fc_", "ctc_"} {
		if strings.HasPrefix(id, kind) {
			return kind
		}
	}
	return ""
}

// vendorCallIDs is a body of Infinitary's with the ids infinitaryID made
// as the vendor gave them.
func vendorCallIDs(from provider.Protocol, body []byte) []byte {
	if !bodyHas(body, infinitaryIDMark) {
		return body
	}
	return mapCallIDs(from, body, vendorCallID, vendorItemID)
}

// infinitaryReply is a reply on its way to Infinitary, its calls' ids
// written as infinitaryID has them.
type infinitaryReply struct {
	http.ResponseWriter
	from   provider.Protocol
	begun  bool
	stream bool // a stream of events: an error's body has no ids
	buf    stageBuf
}

func (i *infinitaryReply) begin() {
	if !i.begun {
		i.begun = true
		i.stream = strings.HasPrefix(i.Header().Get("Content-Type"), "text/event-stream")
	}
}

func (i *infinitaryReply) WriteHeader(code int) {
	if code >= 200 {
		i.begin()
	}
	i.ResponseWriter.WriteHeader(code)
}

func (i *infinitaryReply) Write(b []byte) (int, error) {
	i.begin()
	if !i.stream {
		return i.ResponseWriter.Write(b)
	}
	i.buf.add(b)
	if out := tidyEvents(&i.buf, i.event); len(out) > 0 {
		if _, err := i.ResponseWriter.Write(out); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

func (i *infinitaryReply) Flush() { _ = http.NewResponseController(i.ResponseWriter).Flush() }

func (i *infinitaryReply) Unwrap() http.ResponseWriter { return i.ResponseWriter }

// end writes what no event's end came for.
func (i *infinitaryReply) end() {
	if rest := i.buf.take(); len(rest) > 0 {
		_, _ = i.ResponseWriter.Write(rest)
		i.Flush()
	}
	i.buf.free()
}

var idWords = [][]byte{[]byte(`"id"`), []byte(`"call_id"`), []byte(`"item_id"`)}

// event is one event with its calls' ids as Infinitary takes them; one
// with nothing to write anew goes byte for byte.
func (i *infinitaryReply) event(ev []byte) []byte {
	has := false
	for _, w := range idWords {
		has = has || bytes.Contains(ev, w)
	}
	if !has {
		return ev
	}
	data := eventData(ev)
	if len(data) == 0 {
		return ev
	}
	var out []byte // data so far, once an id is written anew
	done := 0
	put := func(v gjson.Result, as func(string) string) {
		if v.Type != gjson.String || v.Index < done || v.Index == 0 {
			return
		}
		id := v.String()
		if to := as(id); to != id {
			q, _ := marshalPlain(to)
			out = append(append(out, data[done:v.Index]...), q...)
			done = v.Index + len(v.Raw)
		}
	}
	callID := func(id string) string { return infinitaryID(i.from, id) }
	e := gjson.Parse(bytesStr(data))
	switch i.from {
	case provider.Chat:
		e.Get("choices").ForEach(func(_, c gjson.Result) bool {
			c.Get("delta.tool_calls").ForEach(func(_, call gjson.Result) bool {
				put(call.Get("id"), callID)
				return true
			})
			return true
		})
	case provider.Anthropic:
		if b := e.Get("content_block"); b.Get("type").String() == "tool_use" {
			put(b.Get("id"), callID)
		}
	case provider.Responses:
		item := func(it gjson.Result) {
			if t := it.Get("type").String(); t != "function_call" && t != "custom_tool_call" {
				return
			}
			id, call := it.Get("id"), it.Get("call_id")
			if id.Index < call.Index {
				put(id, infinitaryItemID)
				put(call, callID)
			} else {
				put(call, callID)
				put(id, infinitaryItemID)
			}
		}
		if t := e.Get("type").String(); strings.HasPrefix(t, "response.function_call_arguments.") || strings.HasPrefix(t, "response.custom_tool_call_input.") {
			put(e.Get("item_id"), infinitaryItemID)
		}
		item(e.Get("item"))
		e.Get("response.output").ForEach(func(_, it gjson.Result) bool {
			item(it)
			return true
		})
	}
	// read whole only when something in it is written anew: the last event
	// of a Responses reply is all of it again
	if out == nil || !jsonread.ValidBytes(data) {
		return ev
	}
	return withData(ev, append(out, data[done:]...))
}
