package provider

import "testing"

// Flex applies where Ark serves it alone: its pay as you go (/api/v3, and
// /api/compatible for Messages), on Volcengine's and BytePlus' hosts or a
// Volcengine provider's own; never its Coding or Agent Plan, another
// vendor, or a relay at the same path.
func TestArkFlexAt(t *testing.T) {
	payg := Provider{ID: "ark", Preset: "volcengine", Chat: "https://ark.cn-beijing.volces.com/api/v3", Responses: "https://ark.cn-beijing.volces.com/api/v3/", Anthropic: "https://ark.cn-beijing.volces.com/api/compatible"}
	for _, to := range []Protocol{Chat, Responses, Anthropic} {
		if !payg.ArkFlexAt(to) {
			t.Errorf("pay as you go on %s: no Flex", to)
		}
	}
	if payg.ArkFlexAt(Gemini) {
		t.Error("Flex on Gemini")
	}
	for _, c := range []struct {
		name string
		p    Provider
		want bool
	}{
		{"custom at Ark", Provider{ID: "x", Chat: "https://ark.cn-beijing.volces.com/api/v3"}, true},
		{"BytePlus", Provider{ID: "x", Chat: "https://ark.ap-southeast.bytepluses.com/api/v3"}, true},
		{"Volcengine at a mirror", Provider{ID: "x", Preset: "volcengine", Chat: "http://127.0.0.1:9/api/v3"}, true},
		{"Coding Plan", Provider{ID: "x", Preset: "volcengine", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3"}, false},
		{"Agent Plan", Provider{ID: "x", Preset: "volcengine", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3"}, false},
		{"relay at /api/v3", Provider{ID: "x", Chat: "https://relay.example.com/api/v3"}, false},
		{"DeepSeek", Provider{ID: "x", Chat: "https://api.deepseek.com/v1"}, false},
		{"System One", Provider{ID: "x", Chat: "https://ark.cn-beijing.volces.com/api/v1"}, false},
		{"remote magpie", Provider{ID: "x", Preset: "remote-magpie", Chat: "https://ark.cn-beijing.volces.com/api/v3"}, false},
	} {
		if got := c.p.ArkFlexAt(Chat); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// The editor offers Flex for a Volcengine provider with a key at its pay
// as you go, whichever plan the provider's first key is on, and for none
// whose every key is on a plan.
func TestTakesFlex(t *testing.T) {
	coding := Provider{ID: "ark", Preset: "volcengine", Key: "k1", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3", Responses: "https://ark.cn-beijing.volces.com/api/coding/v3", Anthropic: "https://ark.cn-beijing.volces.com/api/coding"}
	if coding.TakesFlex() {
		t.Error("Coding Plan alone takes Flex")
	}
	both := coding
	both.Keys = []KeyAccount{{Key: "k2", Plan: "api"}}
	if !both.TakesFlex() {
		t.Error("a pay as you go key beside the Coding Plan's: no Flex")
	}
	if !ptrTo(both.WithKey(both.Keys[0])).ArkFlexAt(Chat) {
		t.Error("the pay as you go key not asked at Flex")
	}
	if ptrTo(both.WithKey(KeyAccount{Key: "k1"})).ArkFlexAt(Chat) {
		t.Error("the Coding Plan key asked at Flex")
	}
	if (&Provider{ID: "ds", Chat: "https://api.deepseek.com/v1"}).TakesFlex() {
		t.Error("DeepSeek takes Flex")
	}
}
