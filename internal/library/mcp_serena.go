package library

// Serena (oraios/serena) is told which client starts it by --context:
// each context leaves out the tools the client has of its own (Claude
// Code's Read, Edit and shell; Codex's) and words its prompt for that
// client (src/serena/resources/config/contexts, and the clients page,
// oraios.github.io/serena/02-usage/030_clients.html). One Library server
// is given to every agent, so a line written for one, `serena
// start-mcp-server --context claude-code --project-from-cwd` as Serena's
// docs give it for Claude Code, told Codex it was Claude Code
// (wifibaby4u on X). Each agent is given the line with its own context:
// with none written, or with one named for another client, which is
// wrong for this one by its name. A generic or custom context the user
// wrote (ide, agent, a file of their own) stays as written, and so does
// the line for an agent Serena has no context for. library.json keeps
// the line as written.

import (
	"path/filepath"
	"slices"
	"strings"
)

// serenaContexts is the context Serena names for each agent, by the
// agent's kind (its id without a profile or a WSL distro). Contexts
// newer than a few months (zcode, 2026-10) aren't given, so a Serena
// installed a while ago doesn't stop on a context it doesn't have.
var serenaContexts = map[string]string{
	"claude":         "claude-code",
	"codex":          "codex",
	"grok":           "grok",
	"codebuddy":      "codebuddy",
	"copilot":        "copilot-cli",
	"antigravity":    "antigravity",
	"agy":            "antigravity",
	"claude-desktop": "desktop-app",
	// "Other terminal-based clients and MCP-enabled IDEs (Cline,
	// Roo-Code, Cursor, Windsurf…)": ide, the clients page says
	"cursor":   "ide",
	"cline":    "ide",
	"zoo-code": "ide",
}

// serenaClientContexts are Serena's contexts named for one client:
// written for another agent, each is wrong for this one. desktop-app,
// Claude Desktop's and Serena's default, is what the market's line
// writes.
var serenaClientContexts = []string{
	"claude-code", "codex", "grok", "codebuddy", "copilot-cli", "antigravity",
	"zcode", "vscode", "junie", "jb-ai-assistant", "jb-copilot-plugin",
	"chatgpt", "desktop-app",
}

// serenaAt is where Serena's start-mcp-server is in s's args, or -1 for
// a server that isn't Serena: its own `serena` program, or a runner
// (uvx, uv, pipx, docker) starting the serena-agent package, Serena's
// repository or its image.
func serenaAt(s *Server) int {
	if s == nil || s.Remote() {
		return -1
	}
	at := slices.Index(s.Args, "start-mcp-server")
	if at < 0 {
		return -1
	}
	if serenaWord(s.Command) {
		return at
	}
	for _, a := range s.Args[:at] {
		if serenaWord(a) {
			return at
		}
	}
	return -1
}

func serenaWord(w string) bool {
	w = strings.ToLower(strings.TrimSpace(w))
	if strings.Contains(w, "oraios/serena") {
		return true
	}
	b := strings.TrimSuffix(filepath.Base(strings.ReplaceAll(w, `\`, "/")), ".exe")
	for _, name := range []string{"serena", "serena-agent"} {
		if b == name || strings.HasPrefix(b, name+"=") || strings.HasPrefix(b, name+"@") || strings.HasPrefix(b, name+"[") {
			return true
		}
	}
	return false
}

// serenaContextOf is the context the agents ids are given: theirs when
// they all have the same one, else "" (a file two agents read, such as a
// project's .mcp.json for Claude Code and CodeBuddy, holds one line).
func serenaContextOf(ids ...string) string {
	want := ""
	for _, id := range ids {
		kind, _, _ := strings.Cut(id, "@")
		kind, _, _ = strings.Cut(kind, "#")
		c := serenaContexts[kind]
		if c == "" || want != "" && c != want {
			return ""
		}
		want = c
	}
	return want
}

// forSerena is s as the agents ids are given it: Serena with their own
// --context (above). s itself is never changed.
func forSerena(s *Server, ids ...string) *Server {
	at := serenaAt(s)
	if at < 0 {
		return s
	}
	want := serenaContextOf(ids...)
	if want == "" {
		return s
	}
	args := slices.Clone(s.Args)
	for i := at + 1; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		var have string
		var set func(string)
		switch {
		case a == "--context" && i+1 < len(args):
			have, set = args[i+1], func(v string) { args[i+1] = v }
		case strings.HasPrefix(a, "--context="):
			have, set = strings.TrimPrefix(a, "--context="), func(v string) { args[i] = "--context=" + v }
		default:
			continue
		}
		if have == want || !slices.Contains(serenaClientContexts, have) {
			return s
		}
		set(want)
		c := *s
		c.Args = args
		return &c
	}
	if want == "desktop-app" {
		return s // Serena's default, written or not
	}
	c := *s
	c.Args = slices.Insert(args, at+1, "--context", want)
	return &c
}
