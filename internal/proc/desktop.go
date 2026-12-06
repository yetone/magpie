package proc

import (
	"os"
	"path/filepath"
	"strings"
)

// ClaudeDesktop reports whether the program at path is the Claude
// desktop app's claude.exe rather than Claude Code's: an Electron app's
// executable, with resources\app.asar beside it (Squirrel's
// %LOCALAPPDATA%\AnthropicClaude\app-<version>, the Microsoft Store's
// package), Squirrel's stub in the folder above those, which starts the
// newest app-<version> (Update.exe beside it), or a file of the Store's
// package. Both are named claude.exe, and a folder of the app's on PATH
// (or a cmd.exe run in it, which looks in its own folder first) gave the
// app where Claude Code was asked for: a second app that quit on the
// first one's lock in three seconds, its Chromium log in place of an
// answer (czr on Discord).
func ClaudeDesktop(path string) bool {
	// either slash, so a Windows path reads the same everywhere
	p := strings.ToLower(strings.ReplaceAll(path, `\`, "/"))
	if base := p[strings.LastIndex(p, "/")+1:]; base != "claude" && base != "claude.exe" {
		return false
	}
	if strings.Contains(p, "/windowsapps/claude_") || strings.Contains(p, "/windowsapps/anthropicpbc.claude_") {
		return true
	}
	dir := filepath.Dir(path)
	if isFile(filepath.Join(dir, "resources", "app.asar")) {
		return true
	}
	if !isFile(filepath.Join(dir, "Update.exe")) {
		return false
	}
	apps, _ := filepath.Glob(filepath.Join(dir, "app-*", "resources", "app.asar"))
	return len(apps) > 0
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// notTool reports whether p, found for the command name, is another
// program of that name than the command-line tool: Claude Desktop's
// claude.exe for claude. The lookups here pass over it and keep looking.
func notTool(name, p string) bool {
	n := strings.ToLower(filepath.Base(name))
	n = strings.TrimSuffix(strings.TrimSuffix(n, ".exe"), ".cmd")
	return n == "claude" && ClaudeDesktop(p)
}
