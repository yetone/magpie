package agent

import (
	"fmt"
	"slices"

	"github.com/yetone/magpie/internal/edit"
)

// piCompatFields are Pi's provider compatibility fields that control prompt
// cache and session-affinity requests. They are fields rather than settings
// only inside models.json, so the Agents part of a sync carries them to
// another computer.
func piCompatFields(at place, modelsPath string, off func() bool) []Field {
	return []Field{
		piCompatField(at, "prompt_cache_key_mode", "prompt cache key mode", modelsPath,
			"promptCacheKeyMode",
			[]Option{
				{Value: "", Label: "auto", Note: "Pi's default, chosen from the endpoint and cache retention"},
				{Value: "enabled", Label: "enabled", Note: "send prompt_cache_key to compatible proxies"},
				{Value: "disabled", Label: "disabled", Note: "never send prompt_cache_key"},
			},
			[]string{"", "auto", "enabled", "disabled"}, off),
		piCompatField(at, "session_affinity_format", "session affinity format", modelsPath,
			"sessionAffinityFormat",
			[]Option{
				{Value: "", Label: "auto", Note: "Pi's default, chosen from the endpoint"},
				{Value: "openai", Label: "openai", Note: "session_id, x-client-request-id and x-session-affinity"},
				{Value: "openai-nosession", Label: "openai without session_id", Note: "x-client-request-id and x-session-affinity"},
				{Value: "openrouter", Label: "OpenRouter", Note: "x-session-id"},
			},
			[]string{"", "openai", "openai-nosession", "openrouter"}, off),
	}
}

// piCompatField is one of them, empty while models.json doesn't set it (Pi's
// own default), so a profile sync never writes Pi's default out as a value.
func piCompatField(at place, key, label, modelsPath, jsonKey string, options []Option, values []string, off func() bool) Field {
	keyPath := "providers." + magpieID + ".compat." + jsonKey
	return Field{
		Key: key, Label: label, Quiet: true, CLI: true,
		Get: func() string {
			if at.cold {
				// a stopped distro's files start it (#3896)
				return ""
			}
			v, _ := edit.GetJSON(modelsPath, keyPath)
			return v
		},
		Set: func(v string) error {
			if !slices.Contains(values, v) {
				return fmt.Errorf("%s is one of %v, or empty for Pi's default, not %q", key, values[1:], v)
			}
			if at.cold {
				return fmt.Errorf("%s is set while the WSL distro runs", key)
			}
			if off() {
				return fmt.Errorf("%s is not written because the pi-magpie extension serves Pi's provider", key)
			}
			if _, ok := edit.GetJSON(modelsPath, "providers."+magpieID); !ok {
				return fmt.Errorf("%s is available after Pi uses a model of magpie's", key)
			}
			if v == "" {
				return edit.DelJSON(modelsPath, keyPath)
			}
			return edit.SetJSON(modelsPath, edit.KV{Path: keyPath, Value: v})
		},
		Options: func(map[string]string) []Option {
			if at.cold || off() {
				return nil
			}
			if _, ok := edit.GetJSON(modelsPath, "providers."+magpieID); !ok {
				return nil
			}
			return options
		},
	}
}
