package provider

import (
	"testing"
	"time"
)

// The GLM Coding Plan's peak hours are 14:00 to 18:00 UTC+8, Monday to
// Friday, whatever zone the computer is in (docs.z.ai/devpack/overview):
// told at the plan's own endpoints, Z.ai's and Zhipu's, and by a key said
// to be for the plan; never at their pay-as-you-go API, a relay, a
// lookalike host or another vendor's plan. Command Code's plan is in its
// DeepSeek V4 models' peak hours (01:00 to 04:00 and 06:00 to 10:00 UTC
// on weekdays), its other models never.
func TestPlanPeakUntil(t *testing.T) {
	preset := func(id string) Provider {
		p, err := FromPreset(id)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	zaiPlan := Provider{ID: "zai", Preset: "zai", Chat: "https://api.z.ai/api/coding/paas/v4", Responses: "https://api.z.ai/api/v1", Anthropic: "https://api.z.ai/api/anthropic"}
	zhipuPlan := Provider{ID: "glm", Preset: "zhipu", Chat: "https://open.bigmodel.cn/api/coding/paas/v4", Anthropic: "https://open.bigmodel.cn/api/anthropic"}
	custom := Provider{ID: "my-glm", Chat: "https://api.z.ai/api/coding/paas/v4"}
	responsesOnly := Provider{ID: "codex-glm", Responses: "https://open.bigmodel.cn/api/v1"}
	keyOnPlan := preset("zai").WithKey(KeyAccount{Key: "k", Plan: "coding"})
	keyOnAPI := preset("zai").WithKey(KeyAccount{Key: "k", Plan: "api"})

	utc8 := time.FixedZone("UTC+8", 8*3600)
	// Thursday 2026-12-10 and Saturday 2026-12-12, in UTC+8
	thu := func(h, m int) time.Time { return time.Date(2026, 12, 10, h, m, 0, 0, utc8) }
	sat := func(h, m int) time.Time { return time.Date(2026, 12, 12, h, m, 0, 0, utc8) }
	thuEnd := thu(18, 0)
	utc := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, time.UTC) }

	for _, c := range []struct {
		name  string
		p     Provider
		model string
		at    time.Time
		want  time.Time
	}{
		{"zai plan before", zaiPlan, "glm-5.3", thu(13, 59), time.Time{}},
		{"zai plan at 14:00", zaiPlan, "glm-5.3", thu(14, 0), thuEnd},
		{"zai plan at 17:59", zaiPlan, "glm-5.4", thu(17, 59), thuEnd},
		{"zai plan at 18:00", zaiPlan, "glm-5.3", thu(18, 0), time.Time{}},
		{"zai plan, every model", zaiPlan, "glm-5.3-flash", thu(15, 30), thuEnd},
		{"zai plan saturday", zaiPlan, "glm-5.3", sat(15, 0), time.Time{}},
		{"zai plan sunday", zaiPlan, "glm-5.3", sat(15, 0).AddDate(0, 0, 1), time.Time{}},
		{"zai plan friday", zaiPlan, "glm-5.3", thu(14, 0).AddDate(0, 0, 1), thuEnd.AddDate(0, 0, 1)},
		// the same instant told in another zone: 06:30 UTC is 14:30 UTC+8
		{"zai plan, a UTC clock", zaiPlan, "glm-5.3", utc(10, 6, 30), thuEnd},
		{"zai plan, a Los Angeles clock", zaiPlan, "glm-5.3", thu(16, 0).In(mustZone(t, "America/Los_Angeles")), thuEnd},
		// 23:30 Sunday in Los Angeles is Monday 15:30 in UTC+8
		{"zai plan, Sunday in Los Angeles", zaiPlan, "glm-5.3", time.Date(2026, 12, 13, 23, 30, 0, 0, mustZone(t, "America/Los_Angeles")), time.Date(2026, 12, 14, 18, 0, 0, 0, utc8)},
		{"zhipu plan", zhipuPlan, "glm-5.3", thu(16, 0), thuEnd},
		{"custom at the plan's url", custom, "glm-5.3", thu(16, 0), thuEnd},
		{"the plan's responses url", responsesOnly, "glm-5.3", thu(16, 0), thuEnd},
		{"a key on the plan", keyOnPlan, "glm-5.3", thu(16, 0), thuEnd},
		{"a key on pay as you go", keyOnAPI, "glm-5.3", thu(16, 0), time.Time{}},
		{"zai pay as you go", preset("zai"), "glm-5.3", thu(16, 0), time.Time{}},
		{"zhipu pay as you go", preset("zhipu"), "glm-5.3", thu(16, 0), time.Time{}},
		{"anthropic url alone", Provider{ID: "a", Anthropic: "https://api.z.ai/api/anthropic"}, "glm-5.3", thu(16, 0), time.Time{}},
		{"relay", Provider{ID: "r", Chat: "https://relay.example/api/coding/paas/v4"}, "glm-5.3", thu(16, 0), time.Time{}},
		{"lookalike host", Provider{ID: "x", Chat: "https://api.z.ai.evil.example/api/coding/paas/v4"}, "glm-5.3", thu(16, 0), time.Time{}},
		{"ollama cloud's glm", preset("ollama-cloud"), "glm-5.3", thu(16, 0), time.Time{}},
		{"kimi code", preset("kimi-code"), "kimi-k3", thu(16, 0), time.Time{}},
		{"deepseek's api, billed by the hour, no plan", preset("deepseek"), "deepseek-v4-pro", utc(10, 2, 0), time.Time{}},
		{"command code's api, no plan", preset("commandcode"), "deepseek-v4-pro", utc(10, 2, 0), time.Time{}},
		// Command Code's plan: 01:00 to 04:00 and 06:00 to 10:00 UTC
		{"command code plan in", ccPlugin, "deepseek/deepseek-v4-pro", utc(10, 2, 15), utc(10, 4, 0)},
		{"command code plan at 06:00", ccPlugin, "deepseek/deepseek-v4.1-flash", utc(10, 6, 0), utc(10, 10, 0)},
		{"command code plan between", ccPlugin, "deepseek/deepseek-v4-pro", utc(10, 4, 30), time.Time{}},
		{"command code plan after", ccPlugin, "deepseek/deepseek-v4-pro", utc(10, 10, 0), time.Time{}},
		{"command code plan saturday", ccPlugin, "deepseek/deepseek-v4-pro", utc(12, 2, 0), time.Time{}},
		{"command code plan flat model", ccPlugin, "deepseek/deepseek-v4-flash-fast", utc(10, 2, 0), time.Time{}},
		{"command code plan other model", ccPlugin, "moonshotai/kimi-k3", utc(10, 2, 0), time.Time{}},
		{"zero time", zaiPlan, "glm-5.3", time.Time{}, time.Time{}},
	} {
		got := c.p.PlanPeakUntil(c.model, c.at)
		if !got.Equal(c.want) {
			t.Errorf("%s at %s: %v, want %v", c.name, c.at, got, c.want)
		}
	}
}

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return l
}
