package library

import (
	"bytes"
	"encoding/json"

	"github.com/yetone/magpie/internal/jsonread"
)

// rpcParts are a JSON-RPC message's members as they are written in it.
type rpcParts struct {
	id, params, result json.RawMessage
	method             string
}

// rpcPartsOf reads a message of id, method, params, result and jsonrpc in one
// pass, the last of a name standing as in encoding/json; what it gives are
// parts of b. A tool's answer with a picture in it is megabytes, which
// encoding/json checks whole, steps through again and copies. Anything else
// (an error, a member named another way, not JSON at all) isn't read here:
// ok is false, and encoding/json decides.
func rpcPartsOf(b []byte) (p rpcParts, ok bool) {
	r := jsonread.Reader{B: b}
	raw := func(into *json.RawMessage) bool {
		at := r.I
		if !r.Skip() {
			return false
		}
		*into = b[at:r.I:r.I]
		return true
	}
	r.Space()
	ok = r.Object(func(name []byte) (ok bool) {
		switch string(name) {
		case "id":
			return raw(&p.id)
		case "params":
			return raw(&p.params)
		case "result":
			return raw(&p.result)
		case "jsonrpc":
			return r.Skip()
		case "method":
			p.method, ok = r.String()
			return ok
		}
		return false
	})
	r.Space()
	if !ok || r.I != len(b) {
		return rpcParts{}, false
	}
	return p, true
}

// view is json.Unmarshal of b into m, a message not read into before, with
// its raw values b's own bytes where they can be: for a reader whose b is
// never written again.
func (m *rpcMsg) view(b []byte) error {
	p, ok := rpcPartsOf(b)
	if !ok {
		return json.Unmarshal(b, m)
	}
	m.ID, m.Method, m.Params, m.Result = p.id, p.method, p.params, p.result
	return nil
}

// read is view of a b that will be written again, a scanner's line: what m
// holds is its own.
func (m *rpcMsg) read(b []byte) error {
	p, ok := rpcPartsOf(b)
	if !ok {
		return json.Unmarshal(b, m)
	}
	m.ID, m.Method = bytes.Clone(p.id), p.method
	m.Params, m.Result = bytes.Clone(p.params), bytes.Clone(p.result)
	return nil
}
