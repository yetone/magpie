package gateway

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// zhenghaojia1 on X: their relay's video model takes aspect_ratio and no
// size, and generate_video dropped an aspect_ratio given to it without a
// word. What it is given for the vendor reaches the vendor as it is, and no
// size goes unless one is given.
func TestImageMCPVideoVendorParams(t *testing.T) {
	fresh(t)
	up := newOpenAIVideos(t)
	saveFetched(t, provider.Provider{ID: "relay", Name: "Relay", Chat: up.URL + "/v1", Key: "sk-relay", Models: []string{"clip-1"}})
	if err := provider.SetModelKind("relay/clip-1", "video"); err != nil {
		t.Fatal(err)
	}
	was, wasPoll := imageMCPWithin, imageMCPPoll
	t.Cleanup(func() { imageMCPWithin, imageMCPPoll = was, wasPoll })
	imageMCPWithin, imageMCPPoll = 0, 1
	h := lanGuard(New().Handler())
	asked := map[string]any{"model": "clip-1", "prompt": "a kite"}
	for _, c := range []struct {
		name string
		args map[string]any
		sent map[string]any // beside asked
	}{
		{"nothing of the vendor's", nil, nil},
		{"size null", map[string]any{"size": nil, "vendor_params": nil}, nil},
		{"in vendor_params", map[string]any{"vendor_params": map[string]any{"aspect_ratio": "9:16", "cfg": 7, "camera": map[string]any{"pan": "left"}, "seed": nil}},
			map[string]any{"aspect_ratio": "9:16", "cfg": 7.0, "camera": map[string]any{"pan": "left"}}},
		{"in vendor_params, as text", map[string]any{"vendor_params": `{"aspect_ratio":"9:16"}`}, map[string]any{"aspect_ratio": "9:16"}},
		{"in vendor_params, with a null size", map[string]any{"vendor_params": map[string]any{"aspect_ratio": "9:16", "size": nil}}, map[string]any{"aspect_ratio": "9:16"}},
		{"beside the arguments", map[string]any{"aspect_ratio": "9:16", "seed": 4, "resolution": nil, "wait_for_previous": true}, map[string]any{"aspect_ratio": "9:16", "seed": 4.0}},
		{"both", map[string]any{"aspect_ratio": "1:1", "vendor_params": map[string]any{"aspect_ratio": "9:16"}}, map[string]any{"aspect_ratio": "9:16"}},
		{"with a size", map[string]any{"size": "1280x720", "vendor_params": map[string]any{"fps": 24}}, map[string]any{"size": "1280x720", "fps": 24.0}},
	} {
		n := len(up.bodies)
		args := map[string]any{"prompt": "a kite", "model": "relay/clip-1"}
		maps.Copy(args, c.args)
		m := readImageReply(t, imagePost(h, "127.0.0.1:5000", imageToolCall(GenerateVideoTool, args)))
		if m.Result.IsError || len(up.bodies) != n+1 {
			t.Errorf("%s: %+v", c.name, m)
			continue
		}
		var got map[string]any
		json.Unmarshal([]byte(up.bodies[n]), &got)
		want := maps.Clone(asked)
		maps.Copy(want, c.sent)
		if g, w := jsonOf(got), jsonOf(want); g != w {
			t.Errorf("%s: sent %s, want %s", c.name, g, w)
		}
	}
	for name, v := range map[string]any{
		"what the tool takes itself": map[string]any{"prompt": "another"},
		"the model":                  map[string]any{"model": "relay/clip-2"},
		"the size":                   map[string]any{"Size": "1280x720"},
		"a list":                     []any{"aspect_ratio"},
		"words":                      "16:9",
	} {
		n := len(up.bodies)
		m := readImageReply(t, imagePost(h, "127.0.0.1:5000", imageToolCall(GenerateVideoTool, map[string]any{"prompt": "a kite", "model": "relay/clip-1", "vendor_params": v})))
		if !m.Result.IsError || !strings.Contains(m.Result.Content[0].Text, "vendor_params") || len(up.bodies) != n {
			t.Errorf("%s: asked %d times, %+v", name, len(up.bodies)-n, m)
		}
	}
}

// The same for generate_image, which dropped them all (#11907): what it is
// given for the vendor reaches the vendor, a GIF's frames too (#6775).
func TestImageMCPImageVendorParams(t *testing.T) {
	_, e := easeled(t)
	art, err := provider.Find("art")
	if err != nil {
		t.Fatal(err)
	}
	saveListed(t, provider.Provider{ID: "relay", Name: "Relay", Chat: art.Chat, Key: "key", Models: []string{"seedream-5-pro"}})
	if err := provider.SetModelKind("relay/seedream-5-pro", "image"); err != nil {
		t.Fatal(err)
	}
	const path = "/v1/images/generations"
	h := lanGuard(New().Handler())
	for _, c := range []struct {
		name string
		args map[string]any
		sent string
	}{
		{"nothing of the vendor's", nil, `{}`},
		{"in vendor_params", map[string]any{"vendor_params": map[string]any{"negative_prompt": "text", "cfg": 7, "camera": map[string]any{"pan": "left"}, "seed": nil}},
			`{"camera":{"pan":"left"},"cfg":7,"negative_prompt":"text"}`},
		{"in vendor_params, as text", map[string]any{"vendor_params": `{"seed":42}`}, `{"seed":42}`},
		{"in vendor_params, with a null size", map[string]any{"vendor_params": map[string]any{"seed": 42, "size": nil}}, `{"seed":42}`},
		{"beside the arguments", map[string]any{"negative_prompt": "text", "seed": 4, "watermark": nil, "wait_for_previous": true}, `{"negative_prompt":"text","seed":4}`},
		{"both", map[string]any{"seed": 4, "vendor_params": map[string]any{"seed": 5}}, `{"seed":5}`},
		{"a GIF", map[string]any{"vendor_params": map[string]any{"output_format": "gif", "frame_count": 9}}, `{"frame_count":9,"output_format":"gif"}`},
	} {
		n := len(e.got(path))
		args := map[string]any{"prompt": "a kite", "model": "relay/seedream-5-pro"}
		maps.Copy(args, c.args)
		m := readImageReply(t, imagePost(h, "127.0.0.1:5000", imageToolCall(GenerateImageTool, args)))
		sent := e.got(path)
		if m.Result.IsError || len(sent) != n+1 {
			t.Errorf("%s: %+v", c.name, m)
			continue
		}
		var got map[string]any
		json.Unmarshal([]byte(sent[n]), &got)
		if g := jsonOf(notMagpies(got)); g != c.sent {
			t.Errorf("%s: sent %s, want %s", c.name, g, c.sent)
		}
	}
	for name, v := range map[string]any{
		"what the tool takes itself": map[string]any{"prompt": "another"},
		"the model":                  map[string]any{"model": "relay/other"},
		"the size":                   map[string]any{"Size": "1024x1024"},
		"images":                     map[string]any{"image[]": "x"},
		"a stream":                   map[string]any{"stream": true},
		"a URL for the image":        map[string]any{"response_format": "url"},
		"a list":                     []any{"seed"},
		"words":                      "no text",
	} {
		n := len(e.got(path))
		m := readImageReply(t, imagePost(h, "127.0.0.1:5000", imageToolCall(GenerateImageTool, map[string]any{"prompt": "a kite", "model": "relay/seedream-5-pro", "vendor_params": v})))
		if !m.Result.IsError || !strings.Contains(m.Result.Content[0].Text, "vendor_params") || len(e.got(path)) != n {
			t.Errorf("%s: asked %d times, %+v", name, len(e.got(path))-n, m)
		}
	}
}

// Grok's own names for a video's shape win over what magpie reads out of a
// size, and stand alone without one.
func TestGrokVideoTakesItsOwnFields(t *testing.T) {
	for _, c := range []struct {
		size  string
		extra map[string]any
		ratio any
		res   any
	}{
		{"1280x720", nil, "16:9", "720p"},
		{"", map[string]any{"aspect_ratio": "9:16"}, "9:16", nil},
		{"1280x720", map[string]any{"aspect_ratio": "9:16", "resolution": "480p"}, "9:16", "480p"},
		{"1280x720", map[string]any{"aspect_ratio": " ", "resolution": 3}, "16:9", "720p"},
	} {
		var got map[string]any
		b, err := grokVideoBody("grok-imagine-video", filming{Prompt: "a kite", Size: c.size, Extra: c.extra})
		if err != nil {
			t.Fatal(err)
		}
		json.Unmarshal(b, &got)
		if got["aspect_ratio"] != c.ratio || got["resolution"] != c.res {
			t.Errorf("size %q, extra %v: %v", c.size, c.extra, got)
		}
	}
}
