package gateway

import "testing"

// WorkBuddy's GPT Image takes the caller's response_format as OpenAI's
// images API does, while its Hunyuan models keep receiving no OpenAI-only
// field.
func TestWorkBuddyGPTImageTakesResponseFormat(t *testing.T) {
	for _, c := range []struct {
		target, want, got string
	}{
		{"gpt-image-2.5-sunburst", "", "b64_json"},
		{"gpt-image-2.5-sunburst", "b64_json", "b64_json"},
		{"gpt-image-2.5-sunburst", "url", "url"},
	} {
		body := wbImageBody(c.target, drawing{Prompt: "a magpie", N: 1, Want: c.want})
		if body["response_format"] != c.got {
			t.Errorf("%s with %q: sent %v", c.target, c.want, body)
		}
	}
	body := wbImageBody("hunyuan-image-v3.0-art", drawing{Prompt: "a magpie", N: 1, Want: "url"})
	if _, ok := body["response_format"]; ok {
		t.Errorf("Hunyuan was sent OpenAI's response_format: %v", body)
	}
}
