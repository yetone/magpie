package gateway

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The search blocks an upstream's own server tools wrote in one round of
// a translated turn (ServerBlock) go back verbatim in the next only to
// DeepSeek's own Anthropic API (#9689), whose fetch path needs them.
// Another vendor or relay speaking Messages, Anthropic's own API among
// them, gets the request it got before: the blocks left out.
func TestServerBlocksGoBackToDeepSeekOnly(t *testing.T) {
	use := json.RawMessage(`{"type":"server_tool_use","id":"srvtoolu_scope1","name":"web_search","input":{"query":"q"}}`)
	res := json.RawMessage(`{"type":"web_search_tool_result","tool_use_id":"srvtoolu_scope1","content":[{"type":"web_search_result","title":"T","url":"https://docs.example/","encrypted_content":"ENC_SCOPE"}]}`)
	req := func(blocks bool) *Request {
		said := []Part{{Kind: Text, Text: "Looking it up."}}
		if blocks {
			said = append([]Part{
				{Kind: ServerBlock, Sealed: use, SealedBy: sealAnthropic},
				{Kind: ServerBlock, Sealed: res, SealedBy: sealAnthropic},
			}, said...)
		}
		return &Request{MaxTokens: 1024, Messages: []Message{
			{Role: "user", Parts: []Part{{Kind: Text, Text: "Check the docs"}}},
			{Role: "assistant", Parts: said},
			{Role: "user", Parts: []Part{{Kind: Text, Text: "Go on"}}},
		}}
	}

	ds := dsPresetProvider(false)
	got, err := buildFor(ds, provider.Anthropic, req(true), "deepseek-flash")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `"srvtoolu_scope1"`) || !strings.Contains(string(got), `"ENC_SCOPE"`) {
		t.Fatalf("DeepSeek's own Anthropic API: server blocks not carried into the next round:\n%s", got)
	}

	for _, p := range []provider.Provider{
		{ID: "anthropic-key", Key: "k", Anthropic: "https://api.anthropic.com"},
		{ID: "kimi", Key: "k", Anthropic: "https://api.moonshot.ai/anthropic"},
		{ID: "relay", Key: "k", Anthropic: "https://relay.example/deepseek/anthropic"},
	} {
		got, err := buildFor(p, provider.Anthropic, req(true), "some-model")
		if err != nil {
			t.Fatal(err)
		}
		want, err := buildFor(p, provider.Anthropic, req(false), "some-model")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: the request changed by server blocks of an earlier round\n got: %s\nwant: %s", p.ID, got, want)
		}
	}
}
