package library

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// A command server's start can be written for one system only
// (GenevaVelm7852 on X: one library on Ubuntu and on Windows 11). A
// Windows computer's `C:\tools\x.exe` or `cmd /c npx …` means nothing on
// Linux, and a Linux one's `/usr/local/bin/x` nothing on Windows; a Mac's
// `/Users/me/…` names another computer's home on Linux. So what a sync or
// a backup brings in is fitted to this computer before it can take the
// place of what runs here (keepStart, mcp_here.go):
//
//   - A start written for the other system never replaces one this
//     computer can run: this computer's stays, and what came in is kept
//     as the synced start (Shared), carried on as it came.
//   - Nor does one that is this computer's own written the other system's
//     way (cmd /c npx x, npx.cmd x for npx x).
//   - A path in another computer's home (/home/me/…, C:\Users\me\…) is
//     read in this one's when that is where the file is here and nothing
//     is where it says.
//   - A new server written `cmd /c …` or `x.cmd` comes in as the command
//     inside it on a Mac or Linux. Any other start for the other system
//     comes in as it is: there is nothing here to start instead, and the
//     editor's "start it its own way here" (ServerHere) is how to give it
//     one.
//
// Whatever is fitted, Shared holds what came in, so this computer carries
// on what the others have and a sync never goes back and forth over it.

// startOS is the system a start is written for: "windows", "unix", or ""
// when it reads the same on both (npx x, ~/bin/x, $HOME/x) or mixes them.
func startOS(st *Start) string {
	if st == nil {
		return ""
	}
	if os := cmdOSOf(st.Command); os != "" {
		return os
	}
	found := ""
	for _, v := range st.Args {
		os := pathOS(v)
		if _, after, ok := strings.Cut(v, "="); os == "" && ok {
			os = pathOS(after)
		}
		switch {
		case os == "":
		case found == "":
			found = os
		case found != os:
			return ""
		}
	}
	return found
}

// winExe is a program's name as only Windows starts it.
var winExe = lazyre.New(`(?i)\.(exe|cmd|bat|ps1)$`)

// winVar is a variable cmd.exe reads that isn't the home: one magpie
// puts in on Windows only (cmdvars.go).
var winVar = lazyre.New(`%([A-Za-z_][A-Za-z0-9_()]*)%`)

// cmdOSOf is the system a command is for: a path's, or a program only
// Windows has or starts so.
func cmdOSOf(cmd string) string {
	if os := pathOS(cmd); os != "" {
		return os
	}
	base := strings.ToLower(cmd)
	if winExe.MatchString(base) || base == "cmd" || base == "powershell" {
		return "windows"
	}
	return ""
}

// pathOS is the system a value is a path on: a drive, a UNC share, ~\ or
// a variable only cmd.exe reads for Windows; a path from the root with a
// folder in it for a Mac or Linux.
func pathOS(v string) string {
	switch {
	case len(v) >= 3 && isLetter(v[0]) && v[1] == ':' && (v[2] == '\\' || v[2] == '/'):
		return "windows"
	case strings.HasPrefix(v, `\\`), strings.HasPrefix(v, `~\`):
		return "windows"
	case len(v) > 1 && v[0] == '/' && v[1] != '/' && strings.Contains(v[1:], "/"):
		return "unix"
	}
	for _, m := range winVar.FindAllStringSubmatch(v, -1) {
		if !homeVar(m[1], true) {
			return "windows"
		}
	}
	return ""
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// hereOS is this computer's kind of system, as startOS names them.
func hereOS() string {
	if cmdOS == "windows" {
		return "windows"
	}
	return "unix"
}

// foreignStart says whether st is written for the other system.
func foreignStart(st *Start) bool {
	os := startOS(st)
	return os != "" && os != hereOS()
}

// unwrapped is st as a Mac or Linux runs it: `cmd /c x …` as x …, and
// x.cmd (or .exe, .bat) as x. Any other start is st.
func unwrapped(st *Start) *Start {
	c := *st
	c.Args = slices.Clone(st.Args)
	if b := strings.ToLower(c.Command); (b == "cmd" || b == "cmd.exe") && len(c.Args) >= 2 && strings.EqualFold(c.Args[0], "/c") {
		c.Command, c.Args = c.Args[1], c.Args[2:]
	}
	if m := winExe.FindStringIndex(c.Command); m != nil && pathOS(c.Command) == "" && !strings.ContainsAny(c.Command, `/\`) {
		c.Command = c.Command[:m[0]]
	}
	if len(c.Args) == 0 {
		c.Args = nil
	}
	return &c
}

// sameStart says whether a and b start the same program the same way.
func sameStart(a, b *Start) bool {
	return a.Command == b.Command && slices.Equal(a.Args, b.Args) && maps.Equal(a.Env, b.Env)
}

// sameWritten says whether a and b are one start written each system's
// way (cmd /c npx x and npx x).
func sameWritten(a, b *Start) bool {
	return sameStart(unwrapped(a), unwrapped(b))
}

// unixHome and winHome are a user's home at the start of a path:
// /Users/<name>, /home/<name> or /root on a Mac or Linux,
// <drive>:\Users\<name> on Windows.
var unixHome = lazyre.New(`^(/Users/[^/]+|/home/[^/]+|/root)(/|$)`)
var winHome = lazyre.New(`(?i)^([A-Z]:[\\/]Users[\\/][^\\/]+)([\\/]|$)`)

// homeHere is p read in this computer's home: a path in another user's
// home, on either system, put in this one's, when that is where the file
// or folder is here and nothing is where p says. p itself otherwise, so
// nothing is ever pointed at a path that isn't here.
func homeHere(p string) (string, bool) {
	h := home()
	if h == "" {
		return p, false
	}
	m := unixHome.FindStringSubmatchIndex(p)
	if m == nil {
		m = winHome.FindStringSubmatchIndex(p)
	}
	if m == nil {
		return p, false
	}
	if other := p[m[2]:m[3]]; other == h || strings.EqualFold(filepath.Clean(other), filepath.Clean(h)) {
		return p, false
	}
	// the file system's own separators: a home is a real folder here
	rest := filepath.FromSlash(strings.ReplaceAll(p[m[3]:], `\`, "/"))
	here := strings.TrimRight(h, `/\`) + rest
	if _, err := os.Stat(p); err == nil {
		return p, false
	}
	if _, err := os.Stat(here); err != nil {
		return p, false
	}
	return here, true
}

// startHere is st fitted to this computer, as a server new here comes
// in: paths in another's home read in this one's, and on a Mac or Linux
// one written cmd.exe's way as the command inside it. st itself when
// nothing needs fitting.
func startHere(st *Start) *Start {
	c := *st
	if cmdOS != "windows" && startOS(st) == "windows" {
		if u := unwrapped(st); startOS(u) != "windows" {
			c = *u
		}
	}
	fit := func(v string) string {
		if h, ok := homeHere(v); ok {
			return h
		}
		if k, after, ok := strings.Cut(v, "="); ok {
			if h, ok := homeHere(after); ok {
				return k + "=" + h
			}
		}
		return v
	}
	c.Command = fit(c.Command)
	if c.Args != nil {
		args := make([]string, len(c.Args))
		for i, a := range c.Args {
			args[i] = fit(a)
		}
		c.Args = args
	}
	if c.Env != nil {
		env := make(map[string]string, len(c.Env))
		for k, v := range c.Env {
			env[k] = fit(v)
		}
		c.Env = env
	}
	return &c
}
