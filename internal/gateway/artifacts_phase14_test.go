package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/magpie/internal/artifact"
)

type fakeStatefulReplSession struct {
	mu     sync.Mutex
	count  int
	closed atomic.Bool
}

func (f *fakeStatefulReplSession) Eval(_ context.Context, expr string, _ int, _ *artifactOut) (*replResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.Contains(expr, "inc()") {
		f.count++
	}
	return &replResult{Value: map[string]any{"count": f.count, "expr": expr}}, nil
}

func (f *fakeStatefulReplSession) Close() {
	f.closed.Store(true)
}

func TestPhase14StatefulReplPoolReuseResetVersionEvictionAndClose(t *testing.T) {
	fresh(t)
	CloseAllReplSessions()
	t.Cleanup(CloseAllReplSessions)

	prevLegacy := artifactReplCDP
	prevFactory := artifactReplNewSession
	artifactReplCDP = nil
	t.Cleanup(func() {
		artifactReplCDP = prevLegacy
		artifactReplNewSession = prevFactory
	})

	var created []*fakeStatefulReplSession
	var mu sync.Mutex
	artifactReplNewSession = func(_ context.Context, _ string, _ int, _ string) (replSession, error) {
		s := &fakeStatefulReplSession{}
		mu.Lock()
		created = append(created, s)
		mu.Unlock()
		return s, nil
	}

	art, err := artifact.PublishPage(artifact.Publish{
		Page: []byte("<!doctype html><title>Repl14</title><p>v1</p>"),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Step 1: creates a new session (reused=false, steps=1, count=1).
	out1, err := artifactReplToolCall(context.Background(), &artifactCaller{}, json.RawMessage(`{"id":"`+art.ID+`","action":"eval","expression":"inc()"}`))
	if err != nil {
		t.Fatalf("step 1 failed: %v", err)
	}
	var r1 struct {
		SessionID string `json:"session_id"`
		Reused    bool   `json:"reused"`
		Steps     int    `json:"steps"`
		Result    struct {
			Value map[string]any `json:"value"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out1), &r1); err != nil {
		t.Fatal(err)
	}
	if r1.Reused || r1.Steps != 1 || r1.Result.Value["count"] != float64(1) {
		t.Fatalf("unexpected step 1: %+v", r1)
	}

	// Step 2: reuses the SAME stateful session (reused=true, steps=2, count=2!).
	out2, err := artifactReplToolCall(context.Background(), &artifactCaller{}, json.RawMessage(`{"id":"`+art.ID+`","action":"eval","expression":"inc()"}`))
	if err != nil {
		t.Fatalf("step 2 failed: %v", err)
	}
	var r2 struct {
		SessionID string `json:"session_id"`
		Reused    bool   `json:"reused"`
		Steps     int    `json:"steps"`
		Result    struct {
			Value map[string]any `json:"value"`
		} `json:"result"`
	}
	_ = json.Unmarshal([]byte(out2), &r2)
	if !r2.Reused || r2.SessionID != r1.SessionID || r2.Steps != 2 || r2.Result.Value["count"] != float64(2) {
		t.Fatalf("expected stateful reuse with count=2, got %+v", r2)
	}
	if len(created) != 1 {
		t.Fatalf("expected 1 browser session created, got %d", len(created))
	}

	// Step 3: reset=true closes the old session and starts fresh (count=1, reused=false).
	out3, err := artifactReplToolCall(context.Background(), &artifactCaller{}, json.RawMessage(`{"id":"`+art.ID+`","action":"eval","expression":"inc()","reset":true}`))
	if err != nil {
		t.Fatalf("step 3 reset failed: %v", err)
	}
	var r3 struct {
		SessionID string `json:"session_id"`
		Reused    bool   `json:"reused"`
		Steps     int    `json:"steps"`
		Result    struct {
			Value map[string]any `json:"value"`
		} `json:"result"`
	}
	_ = json.Unmarshal([]byte(out3), &r3)
	if r3.Reused || r3.SessionID == r1.SessionID || r3.Steps != 1 || r3.Result.Value["count"] != float64(1) {
		t.Fatalf("expected fresh session after reset, got %+v", r3)
	}
	if !created[0].closed.Load() {
		t.Fatal("expected first session to be closed on reset")
	}

	// Step 4: publishing v2 invalidates v1's session automatically.
	if _, err := artifact.PublishPage(artifact.Publish{
		ID:   art.ID,
		Page: []byte("<!doctype html><title>Repl14</title><p>v2</p>"),
	}); err != nil {
		t.Fatal(err)
	}
	out4, err := artifactReplToolCall(context.Background(), &artifactCaller{}, json.RawMessage(`{"id":"`+art.ID+`","action":"eval","expression":"inc()"}`))
	if err != nil {
		t.Fatalf("step 4 v2 failed: %v", err)
	}
	if !strings.Contains(out4, `"version": 2`) || !strings.Contains(out4, `"reused": false`) {
		t.Fatalf("expected fresh v2 session, got %s", out4)
	}
	if !created[1].closed.Load() {
		t.Fatal("expected v1 session to be closed on version bump")
	}

	// Step 5: action="close" shuts down the live session cleanly.
	outClose, err := artifactReplToolCall(context.Background(), &artifactCaller{}, json.RawMessage(`{"id":"`+art.ID+`","action":"close"}`))
	if err != nil || !strings.Contains(outClose, `"closed": 1`) {
		t.Fatalf("expected close=1, got err=%v out=%s", err, outClose)
	}
	if !created[2].closed.Load() {
		t.Fatal("expected v2 session to be closed by action=close")
	}
}

func TestPhase14CallWSHoldTurnTogglesServerVADAndCommitRestores(t *testing.T) {
	v := callVoiceServe(t, callVoiceOpenAISays)
	c := v.open(t, callVoiceOpenAI, nil)
	defer c.CloseNow()

	var jpegBuf bytes.Buffer
	if err := jpeg.Encode(&jpegBuf, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	frameB64 := base64.StdEncoding.EncodeToString(jpegBuf.Bytes())

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for _, msg := range []string{
		`{"type":"holdTurn","held":true}`,
		`{"type":"frame","mime":"image/jpeg","data":"` + frameB64 + `"}`,
		`{"type":"commit"}`,
	} {
		if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatal(err)
		}
	}

	v.u.waitSent(t, `"input_audio_buffer.commit"`)
	v.u.waitTaken(t, 3) // none refused
	var sawNullVAD, sawRestoredVAD, sawFrame, sawCommit bool
	for _, raw := range v.u.sent() {
		var ev map[string]any
		if json.Unmarshal([]byte(raw), &ev) != nil {
			continue
		}
		if ev["type"] == "session.update" {
			if sess, ok := ev["session"].(map[string]any); ok {
				audio, _ := sess["audio"].(map[string]any)
				in, _ := audio["input"].(map[string]any)
				if vad, said := in["turn_detection"]; said && vad == nil {
					sawNullVAD = true
				} else if sawNullVAD {
					sawRestoredVAD = true
				}
			}
		}
		if ev["type"] == "conversation.item.create" && strings.Contains(raw, "data:image/jpeg;base64,"+frameB64) {
			sawFrame = true
		}
		if ev["type"] == "input_audio_buffer.commit" {
			sawCommit = true
		}
	}
	if !sawNullVAD || !sawRestoredVAD || !sawFrame || !sawCommit {
		t.Fatalf("holdTurn/frame/commit mismatch: nullVAD=%v restoredVAD=%v frame=%v commit=%v sent=%q", sawNullVAD, sawRestoredVAD, sawFrame, sawCommit, v.u.sent())
	}
}
