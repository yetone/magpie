package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/yetone/magpie/internal/artifact"
)

func TestPhase11CallRealtimeOpenAIAndBargeInAndTools(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := artifact.ParseCapabilities(json.RawMessage(`{"call": {"voice": "buttery", "canShare": true}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>Voice11</title><p>rt</p>"),
		Capabilities: caps,
	})
	if err != nil {
		t.Fatal(err)
	}
	ptok, err := artifact.PageToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	stok, err := artifact.ShellToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Mock OpenAI Realtime upstream server recording received client frames and
	// emitting audio, transcripts, barge-in speech_started, and function calls.
	var upMu sync.Mutex
	var upSeen []map[string]any
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		send := func(v map[string]any) {
			b, _ := json.Marshal(v)
			_ = c.Write(ctx, websocket.MessageText, b)
		}
		for {
			_, raw, err := c.Read(ctx)
			if err != nil {
				return
			}
			var m map[string]any
			if json.Unmarshal(raw, &m) != nil {
				continue
			}
			upMu.Lock()
			upSeen = append(upSeen, m)
			upMu.Unlock()
			switch m["type"] {
			case "input_audio_buffer.append":
				send(map[string]any{"type": "input_audio_buffer.speech_started"})
				send(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "transcript": "check Tokyo weather"})
				send(map[string]any{"type": "response.function_call_arguments.done", "call_id": "fc_1", "name": "weather", "arguments": `{"city":"Tokyo"}`})
			case "conversation.item.create":
				item, _ := m["item"].(map[string]any)
				if item["type"] == "function_call_output" {
					send(map[string]any{"type": "response.audio.delta", "delta": base64.StdEncoding.EncodeToString([]byte{1, 0, 2, 0})})
					send(map[string]any{"type": "response.audio_transcript.delta", "delta": "Sunny 22C"})
					send(map[string]any{"type": "response.done"})
				}
			}
		}
	}))
	defer upSrv.Close()

	prevProbe := artifactCallRealtimeProbe
	prevDial := artifactCallRealtimeDial
	t.Cleanup(func() {
		artifactCallRealtimeProbe = prevProbe
		artifactCallRealtimeDial = prevDial
	})
	upWSURL := "ws" + strings.TrimPrefix(upSrv.URL, "http")
	artifactCallRealtimeProbe = func(_ *http.Request, _ string) *realtimeCallTarget {
		return &realtimeCallTarget{
			Protocol: callProtoOpenAIRealtime,
			Model:    "gpt-realtime",
			Display:  "openai/gpt-realtime",
			URL:      upWSURL,
		}
	}
	artifactCallRealtimeDial = func(ctx context.Context, _ *Server, _ *http.Request, target *realtimeCallTarget) (*websocket.Conn, error) {
		conn, _, err := websocket.Dial(ctx, target.URL, nil)
		return conn, err
	}

	srv := New()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Start call via HTTP POST -> reports mode="realtime" + wsPath.
	startBody := `{"t":"` + stok + `","op":"start","prompt":"Be helpful","voice":"airy","tools":[{"name":"weather","description":"Get weather","inputSchema":{"type":"object","properties":{"city":{"type":"string"}}}}]}`
	resp, err := http.Post(ts.URL+"/a/"+a.ID+"/_api/call", "application/json", strings.NewReader(startBody))
	if err != nil {
		t.Fatalf("POST start: %v", err)
	}
	defer resp.Body.Close()
	var started struct {
		CallID   string `json:"callId"`
		Mode     string `json:"mode"`
		Protocol string `json:"protocol"`
		WSPath   string `json:"wsPath"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	if started.Mode != "realtime" || started.Protocol != callProtoOpenAIRealtime || !strings.HasSuffix(started.WSPath, "/_api/call/ws") {
		t.Fatalf("unexpected start response: %+v", started)
	}

	// 2. PageToken MUST be rejected on /_api/call/ws!
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, r, err := websocket.Dial(ctx, wsBase+started.WSPath+"?t="+ptok+"&callId="+started.CallID, nil); err == nil || (r != nil && r.StatusCode != http.StatusForbidden) {
		t.Fatalf("expected 403 for PageToken on call/ws, err=%v resp=%v", err, r)
	}

	// 3. Connect with ShellToken -> receives ready, exchanges audio, barge-in, tool call, tool result, audio delta, words, and reply!
	client, _, err := websocket.Dial(ctx, wsBase+started.WSPath+"?t="+stok+"&callId="+started.CallID, nil)
	if err != nil {
		t.Fatalf("dial call/ws: %v", err)
	}
	defer client.CloseNow()

	readEv := func() map[string]any {
		_, raw, err := client.Read(ctx)
		if err != nil {
			t.Fatalf("client read: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("bad json: %v", err)
		}
		return m
	}
	writeClient := func(v map[string]any) {
		b, _ := json.Marshal(v)
		if err := client.Write(ctx, websocket.MessageText, b); err != nil {
			t.Fatalf("client write: %v", err)
		}
	}

	ready := readEv()
	if ready["type"] != "ready" || ready["protocol"] != callProtoOpenAIRealtime {
		t.Fatalf("expected ready event, got %+v", ready)
	}

	// Send PCM16 audio chunk + explicit barge-in interrupt
	writeClient(map[string]any{"type": "audio", "data": base64.StdEncoding.EncodeToString([]byte{0, 0, 1, 0})})
	writeClient(map[string]any{"type": "interrupt"})

	var sawInterrupt, sawUser, sawTool, sawAudio, sawWord, sawReply bool
	for !(sawInterrupt && sawUser && sawTool) {
		ev := readEv()
		switch ev["type"] {
		case "interrupt":
			sawInterrupt = true
		case "user":
			if ev["text"] == "check Tokyo weather" {
				sawUser = true
			}
		case "tool":
			if ev["id"] == "fc_1" && ev["name"] == "weather" {
				sawTool = true
			}
		}
	}

	// Send tool result -> expect streaming audio, word deltas, and final reply.
	writeClient(map[string]any{"type": "toolResult", "id": "fc_1", "name": "weather", "content": `{"tempC":22}`})
	for !(sawAudio && sawWord && sawReply) {
		ev := readEv()
		switch ev["type"] {
		case "audio":
			if ev["data"] != "" {
				sawAudio = true
			}
		case "word":
			if ev["word"] == "Sunny" {
				sawWord = true
			}
		case "reply":
			if ev["text"] == "Sunny 22C" {
				sawReply = true
			}
		}
	}

	// Verify upstream received session.update with mapped voice ("shimmer" for "airy") and response.cancel on interrupt.
	upMu.Lock()
	var sawSessionUpdate, sawCancel bool
	for _, m := range upSeen {
		if m["type"] == "session.update" {
			if sess, ok := m["session"].(map[string]any); ok && sess["voice"] == "shimmer" {
				sawSessionUpdate = true
			}
		}
		if m["type"] == "response.cancel" {
			sawCancel = true
		}
	}
	upMu.Unlock()
	if !sawSessionUpdate || !sawCancel {
		t.Fatalf("upstream missing expected frames: sessionUpdate=%v cancel=%v", sawSessionUpdate, sawCancel)
	}
}

func TestPhase11CallRealtimeGeminiLiveAndPipelineFallback(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caps, err := artifact.ParseCapabilities(json.RawMessage(`{"call": {"voice": "buttery"}}`))
	if err != nil {
		t.Fatal(err)
	}
	a, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>GeminiLive11</title><p>live</p>"),
		Capabilities: caps,
	})
	if err != nil {
		t.Fatal(err)
	}
	stok, err := artifact.ShellToken(a.ID)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Pipeline fallback when no realtime model is configured.
	prevProbe := artifactCallRealtimeProbe
	prevDial := artifactCallRealtimeDial
	t.Cleanup(func() {
		artifactCallRealtimeProbe = prevProbe
		artifactCallRealtimeDial = prevDial
	})
	artifactCallRealtimeProbe = func(_ *http.Request, _ string) *realtimeCallTarget { return nil }

	srv := New()
	rr := postLocalJSON(t, srv.Handler(), "/a/"+a.ID+"/_api/call", map[string]any{
		"t": stok, "op": "start", "prompt": "Be concise",
	})
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"mode":"pipeline"`) {
		t.Fatalf("expected pipeline fallback, got %d %s", rr.Code, rr.Body.String())
	}

	// 2. Gemini Live BidiGenerateContent protocol bridge.
	upSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx := r.Context()
		send := func(v map[string]any) {
			b, _ := json.Marshal(v)
			_ = c.Write(ctx, websocket.MessageText, b)
		}
		for {
			_, raw, err := c.Read(ctx)
			if err != nil {
				return
			}
			var m map[string]any
			if json.Unmarshal(raw, &m) != nil {
				continue
			}
			if _, isSetup := m["setup"]; isSetup {
				continue
			}
			if _, isClient := m["clientContent"]; isClient {
				send(map[string]any{
					"serverContent": map[string]any{
						"modelTurn": map[string]any{
							"parts": []map[string]any{
								{"text": "Hello Gemini Live"},
								{"inlineData": map[string]any{"mimeType": "audio/pcm;rate=24000", "data": base64.StdEncoding.EncodeToString([]byte{5, 0, 6, 0})}},
							},
						},
						"turnComplete": true,
					},
				})
			}
		}
	}))
	defer upSrv.Close()

	upWSURL := "ws" + strings.TrimPrefix(upSrv.URL, "http")
	artifactCallRealtimeProbe = func(_ *http.Request, _ string) *realtimeCallTarget {
		return &realtimeCallTarget{
			Protocol: callProtoGeminiLive,
			Model:    "gemini-2.5-flash-native-audio-preview",
			Display:  "google/gemini-2.5-flash-native-audio-preview",
			URL:      upWSURL,
		}
	}
	artifactCallRealtimeDial = func(ctx context.Context, _ *Server, _ *http.Request, target *realtimeCallTarget) (*websocket.Conn, error) {
		conn, _, err := websocket.Dial(ctx, target.URL, nil)
		return conn, err
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	resp, err := http.Post(ts.URL+"/a/"+a.ID+"/_api/call", "application/json", strings.NewReader(`{"t":"`+stok+`","op":"start","prompt":"Hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var started struct {
		CallID   string `json:"callId"`
		Protocol string `json:"protocol"`
		WSPath   string `json:"wsPath"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&started)
	if started.Protocol != callProtoGeminiLive {
		t.Fatalf("expected gemini-live protocol, got %+v", started)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+started.WSPath+"?t="+stok+"&callId="+started.CallID, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseNow()

	// Consume ready, send text, expect audio + word + reply.
	_, _, _ = client.Read(ctx)
	b, _ := json.Marshal(map[string]any{"type": "text", "text": "ping"})
	_ = client.Write(ctx, websocket.MessageText, b)

	var sawAudio, sawReply bool
	for !(sawAudio && sawReply) {
		_, raw, err := client.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var ev map[string]any
		_ = json.Unmarshal(raw, &ev)
		if ev["type"] == "audio" {
			sawAudio = true
		}
		if ev["type"] == "reply" && ev["text"] == "Hello Gemini Live" {
			sawReply = true
		}
	}
}
