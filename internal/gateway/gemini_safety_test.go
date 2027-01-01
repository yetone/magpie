package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

// What a Gemini client lets through (safetySettings) reaches a Gemini API
// however its request goes on: relayed, or built again as one asked whole
// and an Interactions one are. It was dropped there, and the model answered
// under Google's own defaults.
func TestGeminiSafetyReachesGemini(t *testing.T) {
	const answer = `{"candidates":[{"content":{"role":"model","parts":[{"text":"hello"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":3,"totalTokenCount":8}}`
	const want = `[{"category":"HARM_CATEGORY_DANGEROUS_CONTENT","threshold":"BLOCK_LOW_AND_ABOVE"}]`
	const asked = `"contents":[{"role":"user","parts":[{"text":"hi"}]}]`
	for name, c := range map[string]struct{ path, body string }{
		"whole":        {"/v1beta/models/gem/gemini-3.8-flash:generateContent", `{` + asked + `,"safetySettings":` + want + `}`},
		"snake case":   {"/v1beta/models/gem/gemini-3.8-flash:generateContent", `{` + asked + `,"safety_settings":` + want + `}`},
		"streamed":     {"/v1beta/models/gem/gemini-3.8-flash:streamGenerateContent?alt=sse", `{` + asked + `,"safetySettings":` + want + `}`},
		"interactions": {interactionsPath, `{"model":"gem/gemini-3.8-flash","input":"hi","safety_settings":[{"type":"dangerous_content","threshold":"block_low_and_above"}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			up := &geminiUp{replies: [][]string{{answer}}}
			ixGemini(t, up)
			if code, out := post(t, c.path, c.body); code != 200 {
				t.Fatalf("%d %s", code, out)
			}
			up.mu.Lock()
			defer up.mu.Unlock()
			if len(up.bodies) != 1 {
				t.Fatalf("asked %d times", len(up.bodies))
			}
			if got, _ := json.Marshal(up.bodies[0]["safetySettings"]); string(got) != want {
				t.Errorf("sent safetySettings %s, want %s", got, want)
			}
		})
	}
}

// The settings are Gemini's own: no other API is sent them, and a request
// that had none, or an empty list, has none added.
func TestGeminiSafetyStaysWithGemini(t *testing.T) {
	parse := func(safety string) *Request {
		r, err := parseGemini([]byte(`{"model":"gemini-2.5-pro","contents":[{"role":"user","parts":[{"text":"hi"}]}]` + safety + `}`))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := parse(`,"safetySettings":[{"category":"HARM_CATEGORY_HARASSMENT","threshold":"BLOCK_ONLY_HIGH"}]`)
	vertex, err := buildVertex(r, "gemini-2.5-pro")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(vertex), "BLOCK_ONLY_HIGH") {
		t.Errorf("vertex lost them: %s", vertex)
	}
	for name, out := range map[string][]byte{
		"chat":       buildChat(r, "m", "", false),
		"responses":  buildResponses(r, "m", "", false),
		"anthropic":  buildAnthropic(r, "m"),
		"codeassist": buildCodeAssist(r, "gemini-2.5-pro", "gemini"),
	} {
		if strings.Contains(string(out), "BLOCK_ONLY_HIGH") {
			t.Errorf("%s was sent them: %s", name, out)
		}
	}
	for _, none := range []string{"", `,"safetySettings":[]`, `,"safetySettings":null`} {
		out, err := buildGemini(parse(none), "gemini-2.5-pro")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), "safetySettings") {
			t.Errorf("%q was sent some: %s", none, out)
		}
	}
}
