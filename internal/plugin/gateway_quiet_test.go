package plugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestGatewayQuietRunClosesWithoutReply: when no hook of a run has an
// onResponse, the run says so (Quiet), and its Finish only closes it: the
// host's slot is released without a reply sent to be parsed for nothing.
// A hook with an onResponse makes the run not quiet.
func TestGatewayQuietRunClosesWithoutReply(t *testing.T) {
	sandbox(t)
	gatewayFixture(t, `export function onRequest(body){ body.seen = true }`)
	warm, cancelWarm := context.WithTimeout(t.Context(), time.Minute)
	defer cancelWarm()
	if err := Warm(warm); err != nil {
		t.Fatalf("warming the plugin host: %v", err)
	}
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`)
	runs := make([]*GatewayRun, 0, 128)
	t.Cleanup(func() {
		for _, run := range runs {
			run.Close()
		}
	})
	for range 128 {
		run := GatewayBegin(t.Context(), body, GatewayContext{})
		if run == nil {
			t.Fatalf("run capacity exhausted at %d", len(runs))
		}
		if !run.Quiet || string(run.Body) != string(body) {
			t.Fatalf("an onRequest-only run: quiet %v, body %s", run.Quiet, run.Body)
		}
		runs = append(runs, run)
	}
	for _, run := range runs {
		run.Finish(t.Context(), json.RawMessage(`{"answer":"unused"}`), true, run.Body)
	}
	// Finish is asynchronous: the slots come back once the closes arrive
	deadline := time.Now().Add(10 * time.Second)
	for {
		if run := GatewayBegin(t.Context(), body, GatewayContext{}); run != nil {
			run.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("a quiet run's Finish did not release the host's slot")
		}
		time.Sleep(20 * time.Millisecond)
	}

	output := filepath.Join(t.TempDir(), "responses.jsonl")
	fixture := gatewayFixture(t, `import fs from "node:fs";
export function onRequest(body) {}
export function onResponse(reply, ctx) {
  ctx.request.messages.push("changed by the first look")
  fs.appendFileSync(ctx.options.output, JSON.stringify({ reply, request: ctx.request }) + "\n")
}`)
	if err := SetOptions(fixture, map[string]any{"output": output}); err != nil {
		t.Fatal(err)
	}
	second := gatewayFixture(t, `import fs from "node:fs";
export function onRequest(body) {}
export function onResponse(reply, ctx) {
  fs.appendFileSync(ctx.options.output, JSON.stringify({ second: ctx.request }) + "\n")
}`)
	if err := SetOptions(second, map[string]any{"output": output}); err != nil {
		t.Fatal(err)
	}
	run := GatewayBegin(t.Context(), body, GatewayContext{})
	if run == nil {
		t.Fatal("run did not begin")
	}
	if run.Quiet {
		t.Fatal("a run with an onResponse hook is quiet")
	}
	run.Finish(t.Context(), json.RawMessage(`{"answer":"yes"}`), true, run.Body)
	deadline = time.Now().Add(10 * time.Second)
	for {
		b, _ := os.ReadFile(output)
		if strings.Count(string(b), "\n") == 2 {
			lines := strings.Split(strings.TrimSpace(string(b)), "\n")
			if strings.HasPrefix(lines[0], `{"second"`) {
				lines[0], lines[1] = lines[1], lines[0]
			}
			if !strings.Contains(lines[0], `"answer":"yes"`) || !strings.Contains(lines[0], "changed by the first look") {
				t.Fatalf("first hook's look: %s", lines[0])
			}
			// each hook's request is its own copy, whichever ran first
			if strings.Contains(lines[1], "changed") || !strings.Contains(lines[1], `"content":"hi"`) {
				t.Fatalf("second hook saw the first's change: %s", lines[1])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("response hooks did not run: %s", b)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
