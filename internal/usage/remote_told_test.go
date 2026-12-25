package usage

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// What a call told to another computer's magpie says in its words is no
// key's name, folder, account or address either (#6211): a client that
// goes by its key's name is "other", a model by its file is the file's
// name, and one asked for on an account is told without it.
func TestRemoteCallWordsSayNobody(t *testing.T) {
	was := PluginAgents // the agents magpie knows are package agent's to say
	PluginAgents = func() []Known { return []Known{{ID: "claude"}} }
	t.Cleanup(func() { PluginAgents = was })
	for _, c := range []struct{ agent, key, want string }{
		{"Zoe's-Mac", "Zoe's Mac", "other"},
		{"zoe-laptop", "Zoe laptop", "other"},
		{"zoe-example.org", "zoe@example.org", "other"},
		{strings.Repeat("k", 48), strings.Repeat("k", 60), "other"},
		{"TestApp", "Zoe's Mac", "TestApp"},
		{"claude", "claude", "claude"}, // an agent magpie knows, whatever its key is named
		{"codex@wsl:Ubuntu-24.04", "Work", "codex@wsl:Ubuntu-24.04"},
		{"omp#work", "", "omp#work"},
		{"192.168.1.20:3000", "", "other"},
		{"chat.zoe.example.org", "Work", "other"},
		{"zoe@example.org", "", "other"},
		{"other", "", "other"},
	} {
		r := Row{Record: Record{Agent: c.agent, CallerKeyName: c.key}}
		if got := remoteCallOf(&r).Agent; got != c.want {
			t.Errorf("%s by the key %q is told as %q, want %q", c.agent, c.key, got, c.want)
		}
	}
	for id, want := range map[string]string{
		"claude-opus-5-5":                        "claude-opus-5-5",
		"claude-opus-5-5@20260901":               "claude-opus-5-5@20260901",
		"openrouter/anthropic/claude-opus-5.5":   "openrouter/anthropic/claude-opus-5.5",
		"group/work":                             "group/work",
		"codex/gpt-6-astra:high#zoe@example.org": "codex/gpt-6-astra:high",
		"/Users/zoe/models/qwen-4.gguf":          "qwen-4.gguf",
		"vllm//srv/zoe/Qwen4/":                   "vllm/Qwen4",
		"~/models/a.gguf":                        "a.gguf",
		`C:\Users\zoe\qwen.gguf`:                 "qwen.gguf",
		`lm/C:\Users\zoe\qwen.gguf`:              "lm/qwen.gguf",
		"":                                       "",
	} {
		r := Row{Record: Record{Model: id, Requested: id, Served: id, Wire: id}}
		c := remoteCallOf(&r)
		for what, got := range map[string]string{"model": c.Model, "asked": c.Requested, "served": c.Served, "sent": c.Wire} {
			if got != want {
				t.Errorf("%s %q is told as %q, want %q", what, id, got, want)
			}
		}
	}
}

// No string anywhere in a told call says a key's name, a folder, an
// address or an account, with each in every field of a row it could stand
// in: a field told later is asked too. The ones left out are magpie's own
// words, the vendor's tiers and levels, and the provider's id, which
// usageapi.RemoteDays tells (TestRemoteDaysTellNoAddress).
func TestNoStringOfAToldCallSaysWho(t *testing.T) {
	theirs := []string{"Operation", "Kind", "Effort", "TierSent", "TierServed", "Provider"}
	for what, c := range map[string]struct{ word, model string }{
		"a key's name": {"Zoe Desk", "codex/gpt-6"},
		"a folder":     {"/Users/zoe/work", "/Users/zoe/models/m.gguf"},
		"an address":   {"http://llm.zoe.example.org:8443/v1", "codex/gpt-6"},
		"an account":   {"zoe@example.org", "codex/gpt-6#zoe@example.org"},
	} {
		for _, source := range []string{"", "log"} {
			for _, status := range []int{0, 200, 429} {
				var r Row
				setFields(reflect.ValueOf(&r).Elem(), func(name string) string {
					switch {
					case name == "Agent":
						return ClientWord(c.word)
					case slices.Contains([]string{"Model", "Requested", "Served", "Wire"}, name):
						return c.model
					case slices.Contains(theirs, name):
						return "x"
					}
					return c.word
				})
				r.Source, r.Status = source, status
				b, _ := json.Marshal(remoteCallOf(&r))
				testenv.EachString(t, b, func(at, s string) {
					if strings.Contains(strings.ToLower(s), "zoe") {
						t.Errorf("%s is told at %s: %q", what, at, s)
					}
				})
			}
		}
	}
}

func TestSaysAddress(t *testing.T) {
	for _, s := range []string{"10.0.0.5", "10-0-0-5", "relay-10-0-0-5-2", "Mine 192.168.1.4:8080", "localhost", "localhost:11434", "http://nas", "nas.local", "llm.example.com",
		"LLM.Example.com:8443", "fe80::1", "[::1]:3425", "studio.tail1234.ts.net"} {
		if !SaysAddress(s) {
			t.Errorf("%q isn't seen as an address", s)
		}
	}
	for _, s := range []string{"", "Z.ai", "Kimi.com", "My relay", "relay", "relay-2", "gpt-6.1", "Qwen 4.1.2", "claude-opus-4-8-20260501", "deepseek-3-2-1", "OpenCode Zen", "a:b", "omp#work", "codex@wsl:Ubuntu-24.04"} {
		if SaysAddress(s) {
			t.Errorf("%q is seen as an address", s)
		}
	}
}
