package sessions

import (
	"strings"
	"testing"
)

// A Claude Code file in a WSL distro names the distro in its CallSource,
// so the Context tab advises a distro's Claude Code on its own card, from
// its own settings (#7460), not as this computer's.
func TestWSLCallSourcesNameTheDistro(t *testing.T) {
	home, _ := wslDistro(t)
	List(0)
	wslSettle()
	var seen bool
	for _, s := range CallSources() {
		in := strings.HasPrefix(s.Path, home)
		if in != (s.WSL == "Ubuntu") {
			t.Fatalf("%s: WSL %q", s.Path, s.WSL)
		}
		seen = seen || in && s.Agent == "claude"
	}
	if !seen {
		t.Fatalf("no Claude Code file from the distro in %+v", CallSources())
	}
}
