package agent

// Feynman (Companion-Inc/feynman, npm's @companion-ai/feynman, the feynman
// command) is a research agent built on Pi: it runs its bundled Pi
// (@earendil-works/pi-coding-agent) with PI_CODING_AGENT_DIR set to its own
// agent folder (buildPiEnv in src/pi/runtime.ts), so Pi's settings.json,
// models.json and auth.json live in ~/.feynman/agent, not ~/.pi/agent, and
// a PI_CODING_AGENT_DIR of the user's doesn't move it. magpie wires it as
// it does Pi: defaultProvider/defaultModel/defaultThinkingLevel in
// settings.json and magpie as the provider "magpie" in models.json.
// Feynman's settings check (ensureFeynmanSettings in src/pi/settings.ts)
// picks a model only while defaultProvider or defaultModel is missing, and
// adds its own keys (theme, packages, subagents) beside magpie's.
//
// Its requests say pi/<version>, as Pi's do (pi-ai formatUserAgent; Feynman
// sets no User-Agent of its own), so the key magpie gives it names it
// (magpie-feynman): that is how the gateway counts its requests as
// Feynman's and not Pi's.
//
// Its memory, sessions and state (~/.feynman/memory, sessions, .state) are
// Feynman's own and are left alone.

import "path/filepath"

func feynman(home string) *Agent { return feynmanIn(here(home)) }

// feynmanIn is Feynman at a place: this machine's home, where FEYNMAN_HOME
// moves it, or a WSL distro's, whose variables magpie can't read.
func feynmanIn(at place) *Agent {
	return piLikeKeyed(at, "feynman", "Feynman", feynmanDir(at), func() string { return agentKeyAt("feynman", at.gw()) })
}

// feynmanDir is Feynman's agent folder at a place, as getFeynmanAgentDir
// in src/config/paths.ts finds it: agent/ in .feynman under $FEYNMAN_HOME
// ("~" in it standing for home, as expandHomePath reads it), else under
// home. FEYNMAN_HOME names the folder .feynman goes in, not .feynman
// itself. A relative one is its working directory's, which magpie can't
// know, so it is not taken.
func feynmanDir(at place) string {
	if d := homeDir(at.home, at.getenv("FEYNMAN_HOME")); d != "" {
		return filepath.Join(d, ".feynman", "agent")
	}
	return at.join(".feynman", "agent")
}
