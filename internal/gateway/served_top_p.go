package gateway

import (
	"bytes"
	"cmp"
	"io"
	"net/http"
	"sync"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/jsonread"
)

// The top_p a ChatGPT account's reply names, in a check of a model on each
// account (#9435, zyh6036 on X).
//
// A Responses reply says the settings it ran at, top_p among them. magpie
// sends none, so what the reply names is the backend's own. Users compare
// it between their accounts: one that answers at another top_p than the
// others on the same model may be served by another setup of it
// (github.com/ninehills/codex-probe looks at the same field). That is
// what users have seen, not OpenAI's word.
//
// The value alone says nothing: in public captures and magpie's own it
// goes by the model (0.98 for gpt-5.2-codex to gpt-6.1-sol, 1 for gpt-6.2
// and 6.3), whatever the effort and tier. So no value is called the usual
// one, and an account is told only beside the others in the same check
// (tellTopP).
//
// Only a check the user started reads it, from the replies that check
// gets anyway: no request is made for it, nothing of it is kept, and no
// other call's reply is looked at.

// topPReplyMost is how much of a reply is kept to read it from: a check's
// is a few KB.
const topPReplyMost = 1 << 20

// topPHearing hears the replies the ChatGPT backend gives one check call.
type topPHearing struct {
	mu   sync.Mutex
	last *topPReply // the last answer's, nil when it isn't the backend's
}

// topPReply is a reply's body, what is read of it kept.
type topPReply struct {
	io.ReadCloser
	h    *topPHearing
	head string // the model its header named (servedHeader)
	own  bool   // the request named a top_p itself, or can't be read
	got  []byte
}

func (r *topPReply) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.h.mu.Lock()
	r.got = append(r.got, p[:min(n, topPReplyMost-len(r.got))]...)
	r.h.mu.Unlock()
	return n, err
}

// answered is told of each answer to the call (headerLog.hear). One whose
// request named a top_p itself says that back, and one whose request can't
// be read may: neither's top_p is read.
func (h *topPHearing) answered(req *http.Request, res *http.Response) {
	if req.Method != http.MethodPost || res.Body == nil {
		return
	}
	var r *topPReply
	if atChatGPT(req.URL) {
		r = &topPReply{ReadCloser: res.Body, h: h, head: servedHeader(res.Header), own: true}
		if req.GetBody != nil {
			body, ok := codexSocketMessage(req)
			r.own = !ok || topValue(body, "top_p").Exists()
		}
		res.Body = r
	}
	h.mu.Lock()
	h.last = r
	h.mu.Unlock()
}

// topP is the top_p the reply named, 0 for not known: none named, or no
// number in (0, 1].
func (h *topPHearing) topP() float64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.last == nil || h.last.own {
		return 0
	}
	var p float64
	for line := range bytes.Lines(h.last.got) {
		data, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok || !bytes.Contains(data, []byte(`"top_p"`)) || !jsonread.ValidBytes(data) {
			continue
		}
		if v := gjson.GetBytes(data, "response.top_p"); v.Type == gjson.Number && v.Num > 0 && v.Num <= 1 {
			p = v.Num
		}
	}
	return p
}

// named is the model the backend said it ran the call on, in its header or
// a stream event's headers (servedInEvent), "" when it said none. The
// reply's own model field is not that: it repeats the model asked for.
func (h *topPHearing) named() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.last == nil {
		return ""
	}
	m := h.last.head
	for line := range bytes.Lines(h.last.got) {
		data, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok || !bytes.Contains(data, []byte(`"headers"`)) || !jsonread.ValidBytes(data) {
			continue
		}
		// the events a call's record reads it in (sniff.go)
		if k := gjson.GetBytes(data, "type").String(); k == "response.metadata" || k == "response.created" {
			m = cmp.Or(servedInEvent(data), m)
		}
	}
	return m
}

// tellTopP sets OthersTopP on each probe whose reply named another top_p
// than the other accounts' did: more than half of the others name that one
// value, and more accounts than name the probe's own. So it takes three
// that named one: of two that differ, neither is the odd one. The calls set
// beside each other went at one tier and effort.
func tellTopP(ps []ServedProbe) {
	for i := range ps {
		me := &ps[i]
		if me.TopP == 0 {
			continue
		}
		say, all := map[float64]int{}, 0
		for _, o := range ps {
			if o.TopP > 0 && o.tier == me.tier && o.effort == me.effort {
				say[o.TopP]++
				all++
			}
		}
		for p, n := range say {
			if 2*n > all-1 && n > say[me.TopP] {
				me.OthersTopP = p
			}
		}
	}
}
