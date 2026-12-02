package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// streamingProbeRelay accepts only the probe shape the gateway sends for
// streamOff: streamed by default, whole when the switch is on.
func streamingProbeRelay(t *testing.T, streamOff bool) (*httptest.Server, func() map[string]bool) {
	t.Helper()
	var mu sync.Mutex
	asked := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			rw.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(rw, `{"data":[{"id":"gpt-6-sol"},{"id":"claude-opus-5"}]}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		var in map[string]json.RawMessage
		if json.Unmarshal(body, &in) != nil {
			http.Error(rw, "request is not a JSON object", http.StatusBadRequest)
			return
		}
		raw, present := in["stream"]
		stream := false
		if present {
			_ = json.Unmarshal(raw, &stream)
		}
		want := !streamOff
		mu.Lock()
		asked[r.URL.Path] = stream
		mu.Unlock()
		if present != want || stream != want {
			t.Errorf("%s: stream=%v present=%v, want stream=%v present=%v", r.URL.Path, stream, present, want, want)
			http.Error(rw, "wrong streaming setting", http.StatusBadRequest)
			return
		}
		if !want {
			rw.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(rw, `{}`)
			return
		}
		rw.Header().Set("Content-Type", "text/event-stream")
		switch r.URL.Path {
		case "/v1/chat/completions":
			_, _ = io.WriteString(rw, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")
		case "/v1/responses":
			_, _ = io.WriteString(rw, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hi\"}\n\n")
		case "/v1/messages":
			_, _ = io.WriteString(rw, "data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"hi\"}}\n\n")
		default:
			http.NotFound(rw, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() map[string]bool {
		mu.Lock()
		defer mu.Unlock()
		out := make(map[string]bool, len(asked))
		for path, stream := range asked {
			out[path] = stream
		}
		return out
	}
}

// #8324 (JinPengGeng): a key provider's endpoint test asks Chat,
// Responses and Messages streamed by default, as the gateway does, and
// whole with Routing's Stream switch off. The stream-only relay used to
// stay red because only the probe omitted stream.
func TestProviderTestFollowsStreamOff(t *testing.T) {
	for _, streamOff := range []bool{false, true} {
		t.Run(map[bool]string{false: "streamed", true: "whole"}[streamOff], func(t *testing.T) {
			sandboxHome(t)
			srv, asked := streamingProbeRelay(t, streamOff)
			p := Provider{
				ID:        "relay",
				Name:      "Relay",
				Chat:      srv.URL + "/v1",
				Responses: srv.URL + "/v1",
				Anthropic: srv.URL,
				Key:       "sk-relay",
				Models:    []string{"gpt-6-sol", "claude-opus-5"},
				StreamOff: streamOff,
			}
			rs := p.Test(context.Background())
			if len(rs) != 3 {
				t.Fatalf("results %+v, want Chat, Responses and Anthropic", rs)
			}
			for _, r := range rs {
				if !r.OK {
					t.Errorf("%s: %+v", r.Protocol, r)
				}
			}
			got := asked()
			for _, path := range []string{"/v1/chat/completions", "/v1/responses", "/v1/messages"} {
				if stream, ok := got[path]; !ok || stream != !streamOff {
					t.Errorf("%s: asked stream=%v present=%v; asked %v", path, stream, ok, got)
				}
			}
		})
	}
}

// A provider tested as Codex asks Responses as the gateway sends it. The
// client wrapper must keep StreamOff's whole request rather than putting
// stream back.
func TestProviderTestAsClientFollowsStreamOff(t *testing.T) {
	sandboxHome(t)
	srv, _ := streamingProbeRelay(t, true)
	p := Provider{
		ID:        "relay",
		Name:      "Relay",
		Responses: srv.URL + "/v1",
		Key:       "sk-relay",
		Models:    []string{"gpt-6-sol"},
		StreamOff: true,
	}
	rs := p.Test(TestAs(context.Background(), ClientCodex))
	if len(rs) != 1 || !rs[0].OK || rs[0].Protocol != Responses {
		t.Fatalf("results %+v", rs)
	}
}

// A key provider whose id is also a subscription's (a Gemini key saved
// as "gemini") has no Streaming switch, and the gateway passes the
// agent's stream through. Tested as Codex it asks streamed, as Codex
// does, not whole.
func TestProviderTestAsClientStreamsWithoutSwitch(t *testing.T) {
	sandboxHome(t)
	srv, asked := streamingProbeRelay(t, false)
	p := Provider{
		ID:     "gemini",
		Name:   "Gemini key",
		Chat:   srv.URL + "/v1",
		Key:    "sk-gemini",
		Models: []string{"gemini-4-pro"},
	}
	if p.TakesStreamOff() {
		t.Fatal("a subscription's id takes the Streaming switch; this test is about one that doesn't")
	}
	rs := p.Test(TestAs(context.Background(), ClientCodex))
	if len(rs) != 1 || !rs[0].OK {
		t.Fatalf("results %+v; asked %v", rs, asked())
	}
	if stream, ok := asked()["/v1/chat/completions"]; !ok || !stream {
		t.Errorf("asked %v, want Chat streamed", asked())
	}
}
