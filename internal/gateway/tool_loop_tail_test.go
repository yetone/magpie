package gateway

import (
	"fmt"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
)

// tailOf keeps only its newest tailItems items while it walks a list, and
// cuts the same tail as when it listed every item first.
func TestTailOfAsListed(t *testing.T) {
	protos := []provider.Protocol{provider.Responses, provider.Chat, provider.Anthropic, provider.Gemini}
	for _, proto := range protos {
		for _, n := range []int{0, 1, tailItems - 1, tailItems, tailItems + 1, 2*tailItems - 1, 2 * tailItems, 3*tailItems + 7, 1000} {
			items := make([]string, n)
			for i := range items {
				items[i] = fmt.Sprintf(`{"role":"user","content":"turn %d %s"}`, i, strings.Repeat("x", i%13))
			}
			for _, sep := range []string{",", " , ", ",\n  "} {
				key := conversationKey[proto]
				body := []byte(`{"model":"m", "` + key + `" : [ ` + strings.Join(items, sep) + ` ] ,"stream":true}`)
				if got, want := tailOf(proto, body), tailOfListed(proto, body); string(got) != string(want) {
					t.Fatalf("%s, %d items: tail\n%.300s\nlisted\n%.300s", proto, n, got, want)
				}
			}
		}
	}
	for _, body := range []string{`{}`, `{"input":"hi"}`, `{"input":null}`, `[]`, `{"messages":{"a":1}}`, `not json`} {
		for _, proto := range protos {
			if got, want := tailOf(proto, []byte(body)), tailOfListed(proto, []byte(body)); string(got) != string(want) {
				t.Fatalf("%s %s: %s, listed %s", proto, body, got, want)
			}
		}
	}
}

// A long list of small items costs its tail's bytes, not a list of every
// item.
func TestTailOfListsNoItems(t *testing.T) {
	items := make([]string, 2000)
	for i := range items {
		items[i] = fmt.Sprintf(`{"type":"function_call_output","call_id":"c%d","output":"ok"}`, i)
	}
	body := []byte(`{"model":"m","input":[` + strings.Join(items, ",") + `],"stream":true}`)
	var tail []byte
	n := allocated(func() { tail = tailOf(provider.Responses, body) })
	if n > uint64(len(tail))+8<<10 {
		t.Fatalf("%d bytes allocated for a %d byte tail of %d items", n, len(tail), len(items))
	}
}

// tailOfListed is tailOf as it was before the ring: every item listed.
func tailOfListed(from provider.Protocol, body []byte) []byte {
	list := getIn(body, conversationKey[from])
	if !list.IsArray() || list.Index <= 0 {
		return body
	}
	var items []gjson.Result
	list.ForEach(func(_, v gjson.Result) bool {
		items = append(items, v)
		return true
	})
	if len(items) <= tailItems {
		return body
	}
	b := make([]byte, 0, len(body)-list.Index-len(list.Raw)+items[len(items)-1].Index+len(items[len(items)-1].Raw)-items[len(items)-tailItems].Index+list.Index+2)
	b = append(b, body[:list.Index]...)
	b = append(b, '[')
	for i, v := range items[len(items)-tailItems:] {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, v.Raw...)
	}
	b = append(b, ']')
	return append(b, body[list.Index+len(list.Raw):]...)
}
