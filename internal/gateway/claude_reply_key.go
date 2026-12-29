package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io"
	"strings"
)

// systemKey is the system prompt a request asks under, without the line
// Claude Code changes in it every turn, as a run keeps it (under).
func systemKey(req *Request) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(withoutBillingHeader(req.System))))
	return hex.EncodeToString(sum[:])
}

// A reply's key is the system prompt it was asked under and its words as
// far as its first tool call. With the conversation before it (historyKey)
// it says whether a reply sent back without its calls is the one a run's
// session has there (branch). The conversation alone doesn't: a client that
// leaves its finished calls out sends the last reply where the first stood,
// and two conversations that begin with the same words are one by it
// (#11896).
//
// replySaid begins one, under system prompt under; sayWords adds the
// reply's words as they come; replySum is the key as far as they came.
func replySaid(under string) hash.Hash {
	h := sha256.New()
	io.WriteString(h, under+"\x00")
	return h
}

// sayWords adds s, its whitespace aside: a client may join a reply's texts
// with other spacing than they were streamed with (messageWords).
func sayWords(h hash.Hash, s string) {
	for f := range strings.FieldsSeq(s) {
		io.WriteString(h, f)
	}
}

func replySum(h hash.Hash) string { return hex.EncodeToString(h.Sum(nil)) }

// replyKey is the key of a reply as req has it, reply being its messages.
func replyKey(req *Request, reply []Message) string {
	h := replySaid(systemKey(req))
	for _, m := range reply {
		for _, p := range m.Parts {
			if p.Kind == Text {
				sayWords(h, withoutContextTag(p.Text))
			}
		}
	}
	return replySum(h)
}
