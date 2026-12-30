package usage

import "testing"

// An agent in a WSL distro, or a profile that isn't here, is named after
// its kind where only its id is at hand; an id magpie knows nothing of is
// shown as it is.
func TestShownAgent(t *testing.T) {
	held := PluginAgents
	PluginAgents = func() []Known {
		return []Known{{ID: "codex", Name: "Codex"}, {ID: "omp", Name: "omp"}, {ID: "omp#lab", Name: "omp · Lab"}}
	}
	t.Cleanup(func() { PluginAgents = held })
	for id, want := range map[string]string{
		"codex":              "Codex",
		"codex@wsl:Ubuntu":   "Codex · WSL Ubuntu",
		"omp#lab@wsl:Debian": "omp · Lab · WSL Debian",
		"omp#new@wsl:Debian": "omp · new · WSL Debian",
		"omp#new":            "omp · new",
		"nobody@wsl:Ubuntu":  "nobody@wsl:Ubuntu",
		"codex@wsl:":         "codex@wsl:",
		"python-httpx":       "python-httpx",
		"":                   "",
	} {
		if got := ShownAgent(id); got != want {
			t.Errorf("ShownAgent(%q) = %q, want %q", id, got, want)
		}
	}
}
