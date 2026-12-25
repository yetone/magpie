package library

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"
)

// A hook's command line is a shell's: the path goes in as that shell reads
// it, or not at all.
func TestCtxHookNode(t *testing.T) {
	for _, c := range []struct{ kind, goos, node, want string }{
		{"claude", "darwin", "/opt/homebrew/bin/node", "/opt/homebrew/bin/node"},
		{"claude", "darwin", "/Users/a b/.nvm/node", `"/Users/a b/.nvm/node"`},
		{"codex", "linux", "/home/(x)/node", `"/home/(x)/node"`},
		{"codex", "linux", "/home/$x/node", ""},
		{"gemini", "linux", "/home/`x`/node", ""},
		{"claude", "windows", `C:\nvm4w\nodejs\node.exe`, "C:/nvm4w/nodejs/node.exe"},
		{"gemini", "windows", `C:\nvm4w\nodejs\node.exe`, "C:/nvm4w/nodejs/node.exe"},
		{"codex", "windows", `C:\nvm4w\nodejs\node.exe`, `C:\nvm4w\nodejs\node.exe`},
		{"zcode", "windows", `C:/PROGRA~1/nodejs/node.exe`, `C:\PROGRA~1\nodejs\node.exe`},
		{"codex", "windows", `C:\a b\no-such\node.exe`, ""},
		{"claude", "windows", `C:\a&b\node.exe`, ""},
		{"codex", "windows", "node", "node"},
	} {
		if got := ctxHookNode(c.kind, c.goos, c.node); got != c.want {
			t.Errorf("%s on %s, %s: %q, want %q", c.kind, c.goos, c.node, got, c.want)
		}
	}
}

// Only the commands that run Node.js change, and only that word of them.
func TestCtxWithNode(t *testing.T) {
	abs, my := "/n/24/bin/node", "/my node/bin/node"
	if runtime.GOOS == "windows" {
		abs, my = "C:/n/24/node.exe", "C:/my node/node.exe"
	}
	raw := `{"a":{"command": "node", "args":["node","command"]},
 "b":{"command" : "node \"${X}/hook.mjs\" --agent <a&b>"},
 "c":{"command":"nodemon hook.mjs"}, "d":{"command":"bash -c node"}, "e":{"command":"./node"},
 "f":{"command":"\"MY\" \"${X}/hook.mjs\""}, "g":{"command":"\"/broken hook.mjs"}, "h":{"command":["node"]}}`
	raw = strings.Replace(raw, "MY", my, 1)
	want := strings.NewReplacer(`"command": "node"`, `"command": "`+abs+`"`, `"node \"$`, `"`+abs+` \"$`, `\"`+my+`\"`, abs).Replace(raw)
	got := string(ctxWithNode([]byte(raw), "claude", func(string) (string, bool) { return abs, true }))
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if !json.Valid([]byte(got)) {
		t.Error("not JSON")
	}
	back := string(ctxWithNode([]byte(got), "claude", func(n string) (string, bool) {
		if n != abs {
			t.Errorf("read back %q", n)
		}
		return "node", true
	}))
	if want := strings.Replace(raw, `\"`+my+`\"`, "node", 1); back != want {
		t.Errorf("back\n%s\nwant\n%s", back, want)
	}
}
