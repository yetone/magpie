package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// #10851: a Gemini client sending an explicit serviceTier gets the same
// upstream field on both generateContent (rebuilt for streaming) and
// streamGenerateContent (relayed), and the usage record distinguishes
// asked, sent and served tiers (usageMetadata.serviceTier).
func TestGeminiServiceTierPreservedAndRecorded(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var bodies []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"hello"}]}}],"modelVersion":"gemini-2.5-pro"}`,
			`data: {"candidates":[{"content":{"role":"model","parts":[{"text":" world"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":3,"totalTokenCount":8,"serviceTier":"standard"}}`,
		))
	}))
	t.Cleanup(up.Close)

	if err := provider.Save(provider.Provider{
		ID: "gem", Name: "Gemini", Key: "k",
		Gemini: up.URL + "/v1beta",
		Models: []string{"gemini-2.5-pro"},
	}); err != nil {
		t.Fatal(err)
	}

	reqBody := `{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"serviceTier":"priority"}`
	for _, tc := range []struct {
		name string
		path string
	}{
		{"generateContent", "/v1beta/models/gem/gemini-2.5-pro:generateContent"},
		{"streamGenerateContent", "/v1beta/models/gem/gemini-2.5-pro:streamGenerateContent?alt=sse"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mu.Lock()
			bodies = nil
			mu.Unlock()
			before := len(usage.Load(time.Time{}))
			code, resp := post(t, tc.path, reqBody)
			if code != 200 {
				t.Fatalf("%s: status %d body %s", tc.name, code, resp)
			}
			mu.Lock()
			got := append([]string(nil), bodies...)
			mu.Unlock()
			if len(got) != 1 {
				t.Fatalf("%s: upstream got %d requests, want 1", tc.name, len(got))
			}
			if tier := gjson.Get(got[0], "serviceTier").String(); tier != "priority" {
				t.Errorf("%s: outgoing body serviceTier = %q, want %q; body=%s", tc.name, tier, "priority", got[0])
			}
			recs := usage.Load(time.Time{})
			if len(recs) <= before {
				t.Fatalf("%s: no usage record written", tc.name)
			}
			rec := recs[len(recs)-1]
			if rec.TierAsked != "priority" || rec.TierSent != "priority" || rec.TierServed != "standard" {
				t.Errorf("%s: usage tiers = (%q, %q, %q), want (%q, %q, %q)",
					tc.name, rec.TierAsked, rec.TierSent, rec.TierServed, "priority", "priority", "standard")
			}
			if tc.name == "generateContent" {
				if served := gjson.Get(resp, "usageMetadata.serviceTier").String(); served != "standard" {
					t.Errorf("generateContent response usageMetadata.serviceTier = %q, want %q; resp=%s", served, "standard", resp)
				}
			}
		})
	}
}

// A provider that exposes both Chat and Gemini endpoints still keeps a
// non-streaming generateContent request with serviceTier on its Gemini API,
// instead of jumping to Chat and losing the field.
func TestGeminiDualEndpointKeepsServiceTierOnGeminiAPI(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var gotPath, gotBody string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotPath, gotBody = r.URL.Path, string(b)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":1,"totalTokenCount":6,"serviceTier":"priority"}}`,
		))
	}))
	t.Cleanup(up.Close)

	if err := provider.Save(provider.Provider{
		ID: "dual", Name: "Dual", Key: "k",
		Chat:   up.URL + "/v1",
		Gemini: up.URL + "/v1beta",
		Models: []string{"gemini-2.5-pro"},
	}); err != nil {
		t.Fatal(err)
	}
	code, resp := post(t, "/v1beta/models/dual/gemini-2.5-pro:generateContent",
		`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"serviceTier":"priority"}`)
	if code != 200 {
		t.Fatalf("status %d body %s", code, resp)
	}
	mu.Lock()
	path, body := gotPath, gotBody
	mu.Unlock()
	if !strings.Contains(path, ":streamGenerateContent") {
		t.Fatalf("expected Gemini API path, got %q", path)
	}
	if tier := gjson.Get(body, "serviceTier").String(); tier != "priority" {
		t.Errorf("outgoing body serviceTier = %q, want priority; body=%s", tier, body)
	}
}

// Service tier never leaks across protocols: a Gemini serviceTier is not
// sent onto translated Chat/Responses/Anthropic/Code Assist bodies, and an
// OpenAI service_tier is not sent onto a built Gemini body.
func TestGeminiServiceTierDoesNotLeakAcrossProtocols(t *testing.T) {
	gemReq, err := parseGemini([]byte(`{"model":"gemini-2.5-pro","contents":[{"role":"user","parts":[{"text":"hi"}]}],"serviceTier":"priority"}`))
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string][]byte{
		"chat":       buildChat(gemReq, "m", "", false),
		"responses":  buildResponses(gemReq, "m", "", false),
		"anthropic":  buildAnthropic(gemReq, "m"),
		"codeassist": buildCodeAssist(gemReq, "gemini-2.5-pro", "gemini"),
	} {
		if strings.Contains(string(out), "service_tier") || strings.Contains(string(out), "serviceTier") {
			t.Errorf("%s leaked Gemini serviceTier: %s", name, out)
		}
	}
	builtGem, err := buildGemini(gemReq, "gemini-2.5-pro")
	if err != nil {
		t.Fatal(err)
	}
	if gjson.GetBytes(builtGem, "serviceTier").String() != "priority" {
		t.Errorf("buildGemini dropped serviceTier: %s", builtGem)
	}

	chatReq, err := parseChat([]byte(`{"model":"m","service_tier":"priority","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	builtFromChat, err := buildGemini(chatReq, "gemini-2.5-pro")
	if err != nil {
		t.Fatal(err)
	}
	if gjson.GetBytes(builtFromChat, "serviceTier").Exists() || gjson.GetBytes(builtFromChat, "service_tier").Exists() {
		t.Errorf("buildGemini leaked OpenAI service_tier: %s", builtFromChat)
	}
}
