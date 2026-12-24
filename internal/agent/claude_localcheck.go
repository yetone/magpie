package agent

import (
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/yetone/magpie/internal/desktopdir"
)

// Claude Code's own auto mode check, the one claudeReviewEnv "0" asks for
// and claudeAutoModeEnv names the model of, ends at claudeLocalCheckEnds in
// claudeLocalCheckEndsIn and later, whichever provider serves the model:
// from then on they ignore the "0" and ask the server alone
// (code.claude.com/docs/en/auto-mode-classifier-billing, seen in 2.1.345 and 2.1.357 run a
// minute before it and just after). An older one goes on checking for
// itself. A date or version Anthropic moves is moved here only.
var claudeLocalCheckEnds = time.Date(2027, time.February, 16, 18, 0, 0, 0, time.UTC)

const claudeLocalCheckEndsIn = "2.1.345"

// claudeNow is the clock claudeLocalCheckEnds is held against; a var so
// tests can stand on either side of it.
var claudeNow = time.Now

// claudeChecksLocally reports whether a Claude Code of one of versions still
// has the check of its own. Until the date each does, and versions isn't
// asked. After it one older than claudeLocalCheckEndsIn does, and one whose
// version isn't known counts as older: what magpie writes for it is
// nothing to a newer one.
func claudeChecksLocally(versions func() []string) bool {
	if claudeNow().Before(claudeLocalCheckEnds) {
		return true
	}
	vs := versions()
	return len(vs) == 0 || slices.ContainsFunc(vs, func(v string) bool {
		return v == "" || Newer(claudeLocalCheckEndsIn, v)
	})
}

// claudeCLIVersion is the version of the claude a terminal here runs, ""
// when not known; a var so tests can say.
var claudeCLIVersion = func() string { return (&Agent{ID: "claude", Bin: "claude"}).InstalledVersion() }

// claudeVersionsAt are the versions of the Claude Codes that read the
// settings.json at a place: the distro's own in WSL, else the terminal's,
// and with desktop the newest Claude Desktop keeps for its Code tab. nil
// for a place on another computer (gen), whose version magpie can't ask.
func claudeVersionsAt(at place, desktop bool) []string {
	switch {
	case at.gen:
		return nil
	case at.sys != nil:
		return []string{at.version}
	}
	out := []string{claudeCLIVersion()}
	if desktop {
		newest := ""
		for _, v := range desktopdir.ClaudeCode(desktopdir.OS, at.home, os.Getenv) {
			if newest == "" || Newer(v, newest) {
				newest = v
			}
		}
		if newest != "" {
			out = append(out, newest)
		}
	}
	return out
}

// t3ClaudeVersions is the version of the Claude Code T3 Code runs for
// magpie's instance: its binaryPath's, else the terminal's.
func t3ClaudeVersions(binaryPath string) []string {
	switch {
	case binaryPath == "" || binaryPath == "claude":
		return []string{claudeCLIVersion()}
	case filepath.IsAbs(binaryPath):
		return []string{installedVersion(binaryPath)}
	}
	return nil
}
