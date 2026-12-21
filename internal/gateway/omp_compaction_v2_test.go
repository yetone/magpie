package gateway

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// ompV2Turn is omp 19.8.6's V2 remote compaction as it sent it, from a
// real omp run against a stand-in on openai-responses with magpie's
// remoteCompaction written (pi-agent-core compaction-v2-streaming.ts):
// its turn's Responses body, the system prompt as a developer message in
// input carrying Codex's internal_chat_message_metadata_passthrough, a
// compaction_trigger last, store false and stream true, posted to
// baseUrl/responses with Bun's User-Agent. ompV2After is its next turn:
// the user's messages kept, then the compaction item in place of the rest.
// Long texts are cut and two of its eleven tools kept; the rest is as sent.
func ompV2Turn(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/omp-19.8.6-v2-compaction.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func ompV2After(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/omp-19.8.6-v2-after.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ompV2Compactions counts what omp's collectCompactionV2Output counts in
// a V2 reply: the compaction items among the output_item.done events, and
// whether the stream completed. omp takes a reply with exactly one, then
// response.completed (or response.done), and throws on any other.
func ompV2Compactions(body string) (items []map[string]any, completed bool) {
	for _, e := range events(body) {
		switch e["type"] {
		case "response.output_item.done":
			if it, _ := e["item"].(map[string]any); it != nil && it["type"] == "compaction" {
				items = append(items, it)
			}
		case "response.completed", "response.done":
			completed = true
		}
	}
	return items, completed
}

// OipsAnthony on X: magpie writes remoteCompaction.v2StreamingEnabled for
// omp on a provider that compacts natively, so omp's V2 request reaches
// the gateway's /v1/responses as above, from an agent that isn't Codex.
// The trigger goes to the provider as omp sent it, and its sealed
// compaction comes back as the one compaction item omp waits for; the next
// turn, carrying it, goes back to the provider that sealed it.
func TestOmpRemoteCompactionV2Served(t *testing.T) {
	f := &fake{t: t, reply: nativeSealedReply("gAAAAB-sealed-v2")}
	setup(t, provider.Responses, f)
	nativeOn(t, "fake")
	code, body := post(t, "/v1/responses", ompV2Turn(t))
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	var asked struct {
		Input []map[string]any `json:"input"`
	}
	_ = json.Unmarshal(f.got, &asked)
	if f.path != "/v1/responses" || len(asked.Input) == 0 || asked.Input[len(asked.Input)-1]["type"] != "compaction_trigger" {
		t.Errorf("the provider wasn't asked omp's trigger: %s %s", f.path, f.got)
	}
	if strings.Contains(string(f.got), "CONTEXT CHECKPOINT COMPACTION") {
		t.Errorf("magpie summarised in the provider's place: %s", f.got)
	}
	items, completed := ompV2Compactions(body)
	if len(items) != 1 || !completed {
		t.Fatalf("omp would throw: %d compaction items, completed %v\n%s", len(items), completed, body)
	}
	if items[0]["encrypted_content"] != "gAAAAB-sealed-v2" {
		t.Errorf("omp got %v, not the provider's sealed compaction", items[0])
	}

	// omp's next turn replays the compaction item in place of the history
	f.reply = sse(`data: {"type":"response.completed","response":{"id":"resp_n","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}}`)
	f.got = nil
	code, body = post(t, "/v1/responses", ompV2After(t))
	var next struct {
		Input []map[string]any `json:"input"`
	}
	_ = json.Unmarshal(f.got, &next)
	if code != 200 || !slices.ContainsFunc(next.Input, func(it map[string]any) bool {
		return it["type"] == "compaction" && it["encrypted_content"] == "gAAAAB-sealed-v2"
	}) {
		t.Errorf("next turn: %d %s\nprovider got %s", code, body, f.got)
	}
}

// A models.yml written while the provider compacted natively still asks V2
// after the user turns it off (until magpie writes the file again): magpie
// then makes the summary itself, and it too comes back as the one
// compaction item omp takes.
func TestOmpRemoteCompactionV2AfterNativeOff(t *testing.T) {
	f := &fake{t: t, reply: sse(
		`data: {"type":"response.output_item.done","output_index":0,"item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"SUMMARY"}]}}`,
		`data: {"type":"response.completed","response":{"id":"resp_s","status":"completed","output":[],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}}`)}
	setup(t, provider.Responses, f)
	code, body := post(t, "/v1/responses", ompV2Turn(t))
	if code != 200 || strings.Contains(string(f.got), "compaction_trigger") {
		t.Fatalf("%d %s\nprovider got %s", code, body, f.got)
	}
	items, completed := ompV2Compactions(body)
	if len(items) != 1 || !completed {
		t.Fatalf("omp would throw: %d compaction items, completed %v\n%s", len(items), completed, body)
	}
	if enc, _ := items[0]["encrypted_content"].(string); !strings.HasPrefix(enc, magpieCompaction) {
		t.Errorf("omp got %v, not magpie's summary", items[0])
	}
}
