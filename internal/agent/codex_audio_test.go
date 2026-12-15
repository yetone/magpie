package agent

import (
	"testing"

	"github.com/yetone/magpie/internal/codexcat"
)

// The catalog says a model takes audio only when every Codex reading the
// config knows the word (codexcat.AudioFrom): one Codex before it, or one
// of no known version, would fail its whole config on it, and so would
// none found, as a Codex magpie can't see may read it.
func TestCodexAudioAtEveryReader(t *testing.T) {
	cases := []struct {
		readers []CodexReader
		want    bool
	}{
		{[]CodexReader{{Kind: "cli", Version: "0.177.3"}, {Kind: "app", Version: "0.177.0-alpha.2.1"}, {Kind: "ide", Version: "0.169.0-alpha.11.1"}}, true},
		{[]CodexReader{{Kind: "cli", Version: codexcat.AudioFrom}}, true},
		{[]CodexReader{{Kind: "cli", Version: "0.177.3"}, {Kind: "ide", Version: "0.144.6"}}, false},
		{[]CodexReader{{Kind: "cli", Version: "0.177.3"}, {Kind: "app"}}, false},
		{nil, false},
	}
	was := codexReaders
	t.Cleanup(func() { codexReaders = was })
	for _, c := range cases {
		codexReaders = func(place) []CodexReader { return c.readers }
		if got := codexAudioAt(place{}); got != c.want {
			t.Errorf("readers %+v: %v, want %v", c.readers, got, c.want)
		}
	}
}
