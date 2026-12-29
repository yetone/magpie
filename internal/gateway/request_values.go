package gateway

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
)

// What a body costs goes by its JSON values as much as by its bytes. Each
// element of a conversation becomes an item, a message or a part of a few
// hundred bytes on its way, so `"input":[0,0,0,…]`, two bytes an element,
// took ~650 bytes of memory for each: 32 MiB of them held 12.5 GiB, and
// compressed they are a few KB on the wire. So the values are counted
// before anything reads the body: more than valuesMost are refused, and
// the rest take room by their number (bodyCost).

const (
	// valuesMost is the most values a body holds. A value is at least a
	// token of the model's and a separator, so a context window of a
	// million tokens holds no more; a long session has tens of thousands.
	valuesMost = 1 << 19
	// retrievedMost is it for /embeddings and /rerank, whose lists are
	// passed on as they came, not read into a conversation: a batch of
	// texts sent as token ids is a value a token.
	retrievedMost = 1 << 23
	// valueCost is what a value takes of the body room, in a body's bytes:
	// a body whose values average more is counted by its length alone, as
	// an agent's is.
	valueCost = 64
)

// valuesHint is what such a refusal says to do, in place of
// requestBytesHint, whose limit is another.
const valuesHint = "compact the conversation, or send it in parts"

// valuesIn is about how many JSON values body holds: exact where that
// matters to bodyCost or valuesMost, over it by what its strings hold
// otherwise. A body that isn't JSON, a form or a sound, has none.
func valuesIn(body []byte) int {
	if i := skipJSONSpace(body, 0); i >= len(body) || body[i] != '{' && body[i] != '[' {
		return 0
	}
	n := bytes.Count(body, []byte{','}) + bytes.Count(body, []byte{'['}) + bytes.Count(body, []byte{'{'})
	if n <= valuesMost && n <= len(body)/valueCost {
		return n
	}
	return valuesCounted(body)
}

// valuesCounted is how many JSON values raw holds, its strings passed over.
func valuesCounted(raw []byte) int {
	n := 0
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '"':
			i = skipJSONString(raw, i) - 1
		case ',', '[', '{':
			n++
		}
	}
	return n
}

// bodyCost is what body takes of the body room.
func bodyCost(body []byte) int64 {
	return max(int64(len(body)), int64(valuesIn(body))*valueCost)
}

// tooManyValues is the refusal of a body of more values than most, nil for any
// other.
func tooManyValues(body []byte, most int) error {
	return overValues(valuesIn(body), most)
}

// overValues is tooManyValues of a body whose values were counted, n.
func overValues(n, most int) error {
	if n <= most {
		return nil
	}
	return fmt.Errorf("the request holds %d JSON values, over magpie's gateway limit of %d; the provider was not asked — %s", n, most, valuesHint)
}

// valuesMostOf is the most values r's body may hold.
func valuesMostOf(r *http.Request) int {
	if p := r.URL.Path; strings.HasSuffix(p, "/embeddings") || strings.HasSuffix(p, "/rerank") {
		return retrievedMost
	}
	return valuesMost
}
