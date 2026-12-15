package sessions

// Carrying a session on in another agent (#845): only where that agent reads
// the session's own file as it is, so nothing is converted, and the file is
// left as it was.
//
// oh-my-pi grew from Pi and reads Pi's sessions: `omp --fork <file>` loads a
// Pi session (its version-3 entries, messages, tool calls and results,
// thinking; the model from its assistant messages, as omp names models
// provider/id) and writes a new omp session from it, the Pi file untouched.
// The other way Pi can't: it opens a file only when its first line is the
// session header, and omp's first line is its title, so an omp session is
// converted for Pi. Claude Code's, Codex's, OpenCode's, Grok Build's, Pi's
// and omp's sessions are converted for each other (carry_convert.go), and
// Raft's, Cindy's and Qoder's for them. Plain claude and claude-magpie
// read each other's as they are (carry_claude.go).

import (
	"os"
	"runtime"
	"strings"

	"github.com/yetone/magpie/internal/proc"
)

// Carry is another agent a session can be carried on in, and the shell
// line that does it in the session's folder. A Convert one has no line
// yet: the session is converted into a new one of that agent's when the
// user asks (CarryOver, carry_convert.go), and the line opens that.
type Carry struct {
	Agent   string `json:"agent"`
	Command string `json:"command,omitempty"`
	Convert bool   `json:"convert,omitempty"`
}

// ompThere says whether oh-my-pi is installed: its command, or its folder.
// A var so tests can say.
var ompThere = func() bool {
	if _, err := proc.Look("omp"); err == nil {
		return true
	}
	_, err := os.Stat(OmpDir())
	return err == nil
}

// carries are the other agents a session can be carried on in.
func carries(s Session) []Carry {
	if s.WSL != "" || s.Path == "" || s.Gateway {
		return nil
	}
	// Crew can only be copied, never resumed in place. The desktop
	// asks for a project at conversion time if Crew saved none.
	if s.Agent == "kirocrew" {
		if !s.crewHasPrompt {
			return nil
		}
	} else if s.ReadOnly || s.Cwd == "" {
		return nil
	}
	// plain claude's and claude-magpie's the same file (carry_claude.go)
	out := claudeCarry(s)
	// Raft's and Cindy's agents keep Pi's own files
	if (s.Agent == "pi" || s.Agent == "raft" || s.Agent == "cindy") && ompThere() {
		out = append(out, Carry{Agent: "omp", Command: inFolder(s.Cwd, "omp --fork "+argQuote(s.Path))})
	}
	for _, to := range convertsTo[s.Agent] {
		if agentThere(to) {
			out = append(out, Carry{Agent: to, Convert: true})
		}
	}
	return out
}

// inFolder is a shell line running run in the folder cwd.
func inFolder(cwd, run string) string {
	if runtime.GOOS == "windows" {
		return "Set-Location -LiteralPath " + argQuote(cwd) + "; " + run
	}
	return "cd " + argQuote(cwd) + " && " + run
}

// argQuote is s as one argument of this system's shell.
func argQuote(s string) string {
	if runtime.GOOS == "windows" {
		return "'" + strings.ReplaceAll(s, "'", "''") + "'"
	}
	return shellQuote(s)
}
