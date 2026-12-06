package gateway

import "testing"

// A route kept with a try marked swapped for Antigravity's
// gemini-3.8-flash answered as gemini-3.8-flash-n (Google's name for the
// deployment serving it, dumplings on Discord) is read as not swapped;
// gpt-5 answered by gpt-5-mini stays swapped.
func TestRouteKeptGeminiServingNameNotSwapped(t *testing.T) {
	r := &Route{Swapped: true, Served: "gemini-3.8-flash-n", Tries: []Try{{Model: "gemini-3.8-flash", Served: "gemini-3.8-flash-n", Swapped: true}}}
	r.routedAgain()
	if r.Swapped || r.Tries[0].Swapped {
		t.Fatalf("still swapped: %+v", r)
	}
	r = &Route{Swapped: true, Served: "gpt-5-mini", Tries: []Try{{Model: "gpt-5", Served: "gpt-5-mini", Swapped: true}}}
	r.routedAgain()
	if !r.Swapped || !r.Tries[0].Swapped {
		t.Fatalf("a real swap was cleared: %+v", r)
	}
}

// A route kept with a try marked swapped for grok-4.7 answered as
// grok-4.7-build (xAI's name for the build serving it, #1455) is read as
// not swapped; grok-4.7 answered by grok-4.7-build-fast stays swapped.
func TestRouteKeptGrokServingNameNotSwapped(t *testing.T) {
	r := &Route{Swapped: true, Served: "grok-4.7-build", Tries: []Try{{Model: "grok-4.7", Served: "grok-4.7-build", Swapped: true}}}
	r.routedAgain()
	if r.Swapped || r.Tries[0].Swapped {
		t.Fatalf("still swapped: %+v", r)
	}
	r = &Route{Swapped: true, Served: "grok-4.7-build-fast", Tries: []Try{{Model: "grok-4.7", Served: "grok-4.7-build-fast", Swapped: true}}}
	r.routedAgain()
	if !r.Swapped || !r.Tries[0].Swapped {
		t.Fatalf("a real swap was cleared: %+v", r)
	}
}

// A route kept with a try marked swapped for ClinePass's
// cline-pass/deepseek-v4.1-flash-1017 answered as
// vmc/deepseek-v4p1-flash-1017 (its virtual model config's name, zRain on
// Discord) is read as not swapped; deepseek-v4-pro answered by
// vmc/deepseek-v4p1-flash stays swapped.
func TestRouteKeptClineServingNameNotSwapped(t *testing.T) {
	r := &Route{Swapped: true, Served: "vmc/deepseek-v4p1-flash-1017", Tries: []Try{{Model: "cline-pass/deepseek-v4.1-flash-1017", Served: "vmc/deepseek-v4p1-flash-1017", Swapped: true, Upstream: "deepseek"}}}
	r.routedAgain()
	if r.Swapped || r.Tries[0].Swapped {
		t.Fatalf("still swapped: %+v", r)
	}
	r = &Route{Swapped: true, Served: "vmc/deepseek-v4p1-flash", Tries: []Try{{Model: "cline-pass/deepseek-v4-pro", Served: "vmc/deepseek-v4p1-flash", Swapped: true}}}
	r.routedAgain()
	if !r.Swapped || !r.Tries[0].Swapped {
		t.Fatalf("a real swap was cleared: %+v", r)
	}
	// ClinePass's config names say nothing of who served: a
	// contributor-fallbacks one came from DeepSeek too (#3713), and from
	// 11-30 every reply names a cw-…-fallbacks one (leon38998 on Discord)
	for _, c := range [][2]string{
		{"cline-pass/deepseek-v4.1-flash-1017", "vmc/deepseek-v4p1-flash-1017-contributor-fallbacks"},
		{"cline-pass/deepseek-v4.1-flash-1017", "vmc/cw-deepseek-v41-flash-1017-fallbacks"},
		{"cline-pass/glm-5.3", "vmc/cw-glm-53-fallbacks"},
	} {
		r = &Route{Swapped: true, Served: c[1], Tries: []Try{{Model: c[0], Served: c[1], Swapped: true}}}
		r.routedAgain()
		if r.Swapped || r.Tries[0].Swapped {
			t.Fatalf("%s answered as %s still swapped: %+v", c[0], c[1], r)
		}
	}
	// glm-5.3 answered by glm-5.3-flash's config stays swapped
	r = &Route{Swapped: true, Served: "vmc/cw-glm-53-flash-fallbacks", Tries: []Try{{Model: "cline-pass/glm-5.3", Served: "vmc/cw-glm-53-flash-fallbacks", Swapped: true}}}
	r.routedAgain()
	if !r.Swapped || !r.Tries[0].Swapped {
		t.Fatalf("a real swap was cleared: %+v", r)
	}
}
