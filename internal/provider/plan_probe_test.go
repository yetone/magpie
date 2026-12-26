package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// planChats are the models planRelay holds a conversation with. Every
// other one of planList's has an API of its own.
var planChats = []string{"qwen3.8-max", "qwen3.6-flash", "deepseek-v4.1-flash"}

// planOthers are a plan's models for pictures, videos, speech, words and
// decisions, listed before the ones that chat.
var planOthers = []string{"decision-model", "happyhorse-1.1-r2v", "happyhorse-1.1-t2v", "happywan", "wan3.0-video",
	"wan2.7-image", "qwen-image-3.0-pro", "qwen-audio-3.0-tts-plus", "qwen-audio-3.0-asr-flash"}

// planRelay lists planOthers and planChats, answers a conversation with
// one of planChats, and turns any other model away as DashScope does one
// asked at an API it isn't on. asked are the models asked, by path.
func planRelay(t *testing.T, chats []string) (*httptest.Server, func() map[string][]string) {
	t.Helper()
	var mu sync.Mutex
	got := map[string][]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			var list struct {
				Data []map[string]string `json:"data"`
			}
			for _, id := range append(slices.Clone(planOthers), planChats...) {
				list.Data = append(list.Data, map[string]string{"id": id, "object": "model"})
			}
			_ = json.NewEncoder(w).Encode(list)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var in struct{ Model string }
		_ = json.Unmarshal(b, &in)
		mu.Lock()
		got[r.URL.Path] = append(got[r.URL.Path], in.Model)
		mu.Unlock()
		if !slices.Contains(chats, in.Model) {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":{"message":"url error, please check url! For details, see: https://help.example/error-code","type":"invalid_request_error","code":"InvalidParameter"}}`)
			return
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			io.WriteString(w, `{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`)
		case strings.HasSuffix(r.URL.Path, "/messages"):
			io.WriteString(w, `{"id":"m","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn"}`)
		default:
			io.WriteString(w, `{"id":"r","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"hi"}]}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() map[string][]string {
		mu.Lock()
		defer mu.Unlock()
		out := map[string][]string{}
		for k, v := range got {
			out[k] = slices.Clone(v)
		}
		return out
	}
}

// planAt is the preset's provider with its APIs at srv.
func planAt(t *testing.T, preset string, srv *httptest.Server) Provider {
	t.Helper()
	pr := Preset(preset)
	if pr == nil {
		t.Fatalf("no preset %s", preset)
	}
	p := Provider{ID: preset, Preset: preset, Name: pr.Name, Key: "sk-plan", Catalog: pr.Catalog,
		Chat: srv.URL + "/v1", Anthropic: srv.URL}
	if pr.Responses != "" {
		p.Responses = srv.URL + "/v1"
	}
	if pr.Decide != "" {
		p.Decide = srv.URL + "/v1"
	}
	return p
}

// Test asks a plan's endpoints for a model that chats, never for one of
// its image, video, speech or decision models, which the vendor turns
// away with a 400 that reads as a wrong address (wumengkang1989 on X:
// Qwen's Token Plan said "url error, please check url!" on both of its
// endpoints, the key and the addresses being right).
func TestPlanTestAsksAModelThatChats(t *testing.T) {
	for _, preset := range []string{"qwen-token-plan", "bailian-token-plan", "alibaba-token-plan", "qwencloud-token-plan"} {
		t.Run(preset, func(t *testing.T) {
			detectHome(t)
			catalog.Reset()
			t.Cleanup(catalog.Reset)
			srv, asked := planRelay(t, planChats)
			rs := planAt(t, preset, srv).Test(context.Background())
			if len(rs) < 2 {
				t.Fatalf("results %+v, want one for each endpoint", rs)
			}
			for _, r := range rs {
				if r.Protocol != Chat && r.Protocol != Responses && r.Protocol != Anthropic {
					continue // the decision API's own test
				}
				if !r.OK {
					t.Errorf("%s failed on %q: %d %s", r.Protocol, r.Model, r.Status, r.Error)
				}
			}
			for path, ms := range asked() {
				if !strings.HasSuffix(path, "/chat/completions") && !strings.HasSuffix(path, "/responses") && !strings.HasSuffix(path, "/messages") {
					continue
				}
				if len(ms) != 1 || !slices.Contains(planChats, ms[0]) {
					t.Errorf("%s asked %v, want one model that chats", path, ms)
				}
			}
		})
	}
}

// A model the vendor turns away with that 400 says nothing of the key or
// the address: the next one is asked, three at most.
func TestPlanTestAsksTheNextAfterAURLError(t *testing.T) {
	detectHome(t)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	last := planChats[len(planChats)-1:]
	srv, asked := planRelay(t, last)
	for _, r := range planAt(t, "qwen-token-plan", srv).Test(context.Background()) {
		if !r.OK || r.Model != last[0] {
			t.Errorf("%s: %+v, want %s to answer", r.Protocol, r, last[0])
		}
	}
	none, askedNone := planRelay(t, nil)
	for _, r := range planAt(t, "qwen-token-plan", none).Test(context.Background()) {
		if r.OK || r.Status != http.StatusBadRequest || !strings.Contains(r.Error, "url error") {
			t.Errorf("%s: %+v, want the vendor's own refusal", r.Protocol, r)
		}
	}
	for _, m := range []map[string][]string{asked(), askedNone()} {
		for path, ms := range m {
			if len(ms) > testModels {
				t.Errorf("%s asked %v, want %d models at most", path, ms, testModels)
			}
		}
	}
}

// A provider with nothing that chats is asked one of what it has, as
// before, and a model that chats is asked before one the user marked.
func TestPlanTestLastResort(t *testing.T) {
	p := Provider{ID: "only", Key: "sk", Chat: "https://relay.example/v1", Models: []string{"wan2.7-image", "decision-model"}}
	detectHome(t)
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	if got := p.testModel(p, Chat); got == "" {
		t.Error("nothing to ask of a provider whose models all have an API of their own")
	}
	p.Models = append(p.Models, "some-chat")
	for _, proto := range []Protocol{Chat, Anthropic} {
		if got := p.testModel(p, proto); got != "some-chat" {
			t.Errorf("%s asks %q, want some-chat", proto, got)
		}
	}
	for id, want := range map[string]bool{"decision-model": true, "decision-model-preview": true, "Decision-Model-2026-10-01": true,
		"qwen/decision-model": true, "decision-models": false, "qwen3.8-max": false, "my-decision-model": false} {
		if got := isBailianDecision(id); got != want {
			t.Errorf("isBailianDecision(%q) = %v", id, got)
		}
	}
}
