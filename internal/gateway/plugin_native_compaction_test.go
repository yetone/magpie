package gateway

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The final item arrives before completed, whose output is empty in Codex's capture.
func TestPluginNativeCompactionRoundTrip(t *testing.T) {
	t.Setenv("FAKE_COMPACTION", "1")
	reply := sse(
		`data: {"type":"response.output_item.added","item":{"type":"compaction","encrypted_content":"initial"}}`,
		`data: {"type":"response.output_item.done","item":{"id":"cmp_fixture","type":"compaction","encrypted_content":"sealed-final"}}`,
		`data: {"type":"response.completed","response":{"status":"completed","output":[],"usage":{"input_tokens":9,"output_tokens":2}}}`)
	pid, seen := asSentFake(t, true, "text/event-stream", reply)
	p, err := provider.Find(pid)
	if err != nil || !p.CarriesCompaction() {
		t.Fatalf("plugin capability missing: %v", err)
	}
	if p.NativeCompaction {
		t.Fatal("enabled without user setting")
	}
	nativeOn(t, pid)
	code, body := nativeAsk(t, pid+"/fake-resp", compactTurn)
	if code != 200 || !strings.Contains(body, "sealed-final") {
		t.Fatalf("compact: %d %s", code, body)
	}
	asks := seen()
	if len(asks) != 1 || !strings.Contains(asks[0].body, "compaction_trigger") {
		t.Fatalf("trigger missing: %+v", asks)
	}
	if _, ok := checkpointFor("sealed-final"); !ok {
		t.Fatal("final sealed item was not recorded")
	}
	code, body = nativeAsk(t, pid+"/fake-resp", `{"model":"%s","stream":true,"input":[{"type":"compaction","id":"cmp_fixture","encrypted_content":"sealed-final"},{"role":"user","content":"continue"}]}`)
	asks = seen()
	if code != 200 || len(asks) != 2 || !strings.Contains(asks[1].body, "sealed-final") {
		t.Fatalf("replay: %d %s %+v", code, body, asks)
	}
	if New().compactsUnary(*p, "fake-resp") {
		t.Fatal("trigger capability enabled unary endpoint")
	}
}

func TestPluginCompactionOffSummarises(t *testing.T) {
	t.Setenv("FAKE_COMPACTION", "1")
	pid := besideFake(t, "fakeco", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "compaction_trigger") {
			t.Error("disabled trigger reached upstream")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"SUMMARY"}]}}`, `data: {"type":"response.completed","response":{"status":"completed","output":[]}}`))
	}))
	code, body := nativeAsk(t, pid+"/fake-resp", compactTurn)
	if code != 200 || !strings.Contains(body, magpieCompaction) {
		t.Fatalf("off: %d %s", code, body)
	}
}

// A declared capability never turns an upstream refusal into a local summary.
func TestPluginNativeCompactionRefusalGoesBack(t *testing.T) {
	t.Setenv("FAKE_COMPACTION", "1")
	var calls atomic.Int32
	pid := besideFake(t, "fakeco", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), "compaction_trigger") {
			t.Error("upstream received a summary request instead of the trigger")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":{"message":"Invalid value: 'compaction_trigger'. Supported values are: 'message', 'reasoning'.","type":"invalid_request_error","param":"input[1].type"}}`)
	}))
	nativeOn(t, pid)
	code, body := nativeAsk(t, pid+"/fake-resp", compactTurn)
	if code != http.StatusBadRequest || !strings.Contains(body, "Invalid value: 'compaction_trigger'") || strings.Contains(body, magpieCompaction) {
		t.Fatalf("refusal: %d %s", code, body)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("upstream called %d times, want 1", got)
	}
}
