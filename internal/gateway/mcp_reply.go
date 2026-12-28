package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/jsonread"
)

// rawReplyMin is the size of a result writeRawReply writes itself: a tool's
// answer with a picture in it, not one of a line of text.
const rawReplyMin = 32 << 10

// writeReply answers with one JSON-RPC message, as writeJSON does, its
// length said first: who reads it (magpie's own browser server, an agent)
// sets that much aside once, not a buffer grown to it step by step.
func writeReply(w http.ResponseWriter, reply any) {
	m, _ := reply.(map[string]any)
	raw, _ := m["result"].(json.RawMessage)
	id, ok := m["id"].(json.RawMessage)
	if ok && len(m) == 3 && m["jsonrpc"] == "2.0" && len(raw) >= rawReplyMin && writeRawReply(w, id, raw) {
		return
	}
	writeJSON(measured{w}, http.StatusOK, reply)
}

// writeRawReply writes the reply whose result a server of the user's
// answered, in that server's own bytes, which encoding/json would check,
// step through and copy to write the same; false, and nothing written, when
// it would write others (a result that isn't compact).
func writeRawReply(w http.ResponseWriter, id, raw json.RawMessage) bool {
	head, ok := appendRawJSON([]byte(`{"id":`), id, false)
	if !ok || !writtenCompact(raw) {
		return false
	}
	head = append(head, `,"jsonrpc":"2.0","result":`...)
	const tail = "}\n"
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Content-Length", strconv.Itoa(len(head)+len(raw)+len(tail)))
	w.WriteHeader(http.StatusOK)
	w.Write(head)
	w.Write(raw)
	w.Write([]byte(tail))
	return true
}

// writtenCompact is whether raw is valid JSON written as an encoder without
// HTML escaping writes a json.RawMessage of it: no space between its
// tokens.
func writtenCompact(raw []byte) bool {
	if !jsonCheck(raw) {
		return false
	}
	for i := 0; i < len(raw); {
		switch raw[i] {
		case ' ', '\t', '\r', '\n':
			return false
		case '"':
			i = skipJSONString(raw, i)
		default:
			i++
		}
	}
	return !rawPlainEscapesLineSeps ||
		!bytes.Contains(raw, []byte("\u2028")) && !bytes.Contains(raw, []byte("\u2029"))
}

// measured says the length of the one write an encoder makes of a value,
// before the status that writeJSON writes first.
type measured struct{ http.ResponseWriter }

// under is the writer beneath, for what is to be found there (namesUntold).
// It is no Unwrap: what is held here is not to be written past.
func (m measured) under() http.ResponseWriter { return m.ResponseWriter }

func (m measured) WriteHeader(int) {}

func (m measured) Write(b []byte) (int, error) {
	m.Header().Set("Content-Length", strconv.Itoa(len(b)))
	m.ResponseWriter.WriteHeader(http.StatusOK)
	return m.ResponseWriter.Write(b)
}

// rawFailed is whether raw, a tool call's result, may say isError: false
// when it is an object read to its end without one, as the answer of a call
// that worked is, whatever its size.
func rawFailed(raw []byte) bool {
	r := jsonread.Reader{B: raw}
	r.Space()
	return !r.Object(func(name []byte) bool {
		if !strings.EqualFold(jsonread.Text(name), "isError") {
			return r.Skip()
		}
		return r.Word("false")
	})
}
