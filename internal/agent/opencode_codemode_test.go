package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// codeModeHome is a sandbox home with OpenCode at version v installed and
// its own config as given ("" for none).
func codeModeHome(t *testing.T, v, config string) (dir, system string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	dir, system = filepath.Join(home, ".config", "opencode"), filepath.Join(home, "system", "opencode")
	was, sys := openCodeVersion, openCodeSystemDir
	openCodeVersion = func() string { return v }
	openCodeSystemDir = func() string { return system }
	hubSearchForget()
	t.Cleanup(func() { openCodeVersion, openCodeSystemDir = was, sys; hubSearchForget() })
	if config != "" {
		writeFile(t, filepath.Join(dir, "opencode.json"), config)
	}
	return dir, system
}

// OpenCode 2 searches the router's tools itself in its code mode, so the
// router gives it every tool (gateway.HubFindsFrom; samwei12, #6200). An
// OpenCode 1 sends every tool whole, as does an OpenCode 2 whose settings
// turn code mode off, for the router's server or by denying execute, and
// both are given them on demand, as is one whose version or settings can't
// be read. The rules are read as OpenCode 2.6.7 reads them.
func TestHubFindsFromReadsOpenCode(t *testing.T) {
	const router = `"mcp":{"magpie":{"type":"remote","url":"http://127.0.0.1:3425/mcp/magpie/hub/opencode","enabled":true}}`
	for v, want := range map[string]bool{
		"2.6.7": true, "2.0.0": true, "v2.5.1": true, "3.0.0": true, "2.7.0-beta.1": true, "0.0.0-dev-1431": true,
		"1.19.6": false, "1.0.0": false, "0.9.4": false, "0.0.0-dev-202611170722": false, "": false, "nightly": false,
	} {
		codeModeHome(t, "", `{`+router+`}`)
		if got := HubFindsFrom("opencode", v); got != want {
			t.Errorf("HubFindsFrom(opencode, %q) = %v, want %v", v, got, want)
		}
		if HubFindsFrom("mimocode", v) || HubFindsFrom("claude", v) || HubFindsFrom("opencode#work", v) {
			t.Errorf("%q: an agent that isn't OpenCode searches", v)
		}
	}

	for _, c := range []struct {
		name, config string
		off          bool
	}{
		{"nothing set", `{` + router + `}`, false},
		{"empty", `{}`, false},
		{"comments and commas", "{\n// mine\n" + router + ",\n}", false},
		{"on for the router", `{"mcp":{"magpie":{"type":"remote","url":"http://x/mcp/magpie/hub/opencode","codemode":true}}}`, false},
		{"off for the router", `{"mcp":{"magpie":{"type":"remote","url":"http://x/mcp/magpie/hub/opencode","codemode":false}}}`, true},
		{"off for the router, 2's words", `{"mcp":{"servers":{"magpie":{"url":"http://x/mcp/magpie/hub/opencode","codemode":false}}}}`, true},
		{"off for the router by another name", `{"mcp":{"router":{"type":"remote","url":"http://x/mcp/magpie/hub/opencode","codemode":false}}}`, true},
		{"off for another server", `{"mcp":{"executor":{"type":"remote","url":"http://127.0.0.1:4788/mcp","codemode":false}}}`, false},
		{"not JSON", `{"mcp":`, true},

		{"execute off", `{"tools":{"execute":false}}`, true},
		{"execute on", `{"tools":{"execute":true}}`, false},
		{"every tool off", `{"tools":{"*":false}}`, true},
		{"every tool off but execute", `{"tools":{"*":false,"execute":true}}`, false},
		{"another tool off", `{"tools":{"bash":false}}`, false},
		{"all denied", `{"permission":"deny"}`, true},
		{"all asked", `{"permission":"ask"}`, false},
		{"execute denied", `{"permission":{"execute":"deny"}}`, true},
		{"execute denied by a pattern", `{"permission":{"exec*":"deny"}}`, true},
		{"by one letter", `{"permission":{"e?ecute":"deny"}}`, true},
		{"by a last word", `{"permission":{"execute *":"deny"}}`, true},
		{"a dot is a dot", `{"permission":{"execut.":"deny"}}`, false},
		{"denied, then asked", `{"permission":{"*":"deny","execute":"ask"}}`, false},
		{"asked, then denied", `{"permission":{"execute":"ask","*":"deny"}}`, true},
		{"denied on everything", `{"permission":{"execute":{"*":"deny"}}}`, true},
		{"denied on some", `{"permission":{"execute":{"rm*":"deny"}}}`, false},
		{"denied but on some", `{"permission":{"execute":{"*":"deny","ls":"allow"}}}`, false},
		{"denied on everything, then on some", `{"permission":{"execute":{"*":"deny","rm":"deny"}}}`, true},
		{"a rule", `{"permissions":[{"action":"execute","resource":"*","effect":"deny"}]}`, true},
		{"a rule after another", `{"permissions":[{"action":"execute","resource":"*","effect":"deny"},{"action":"*","resource":"*","effect":"allow"}]}`, false},
		{"2's rule after 1's", `{"permission":{"execute":"deny"},"permissions":[{"action":"execute","resource":"*","effect":"allow"}]}`, false},
		{"a word it doesn't know", `{"permission":{"execute":"never"}}`, false},
		{"another agent's own", `{"agent":{"plan":{"permission":{"execute":"deny"}}}}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			codeModeHome(t, "2.6.7", c.config)
			if got := HubFindsFrom("opencode", "2.6.7"); got == c.off {
				t.Errorf("searches: %v\n%s", got, c.config)
			}
			// the one installed, for the Library to name
			hubSearchForget()
			if got := HubFindsFrom("opencode", ""); got == c.off {
				t.Errorf("the one installed searches: %v", got)
			}
		})
	}
}

// Every config each project reads counts, in the order OpenCode reads them;
// one that can't be read, or none at all, is not known, and so off.
func TestHubFindsFromReadsEveryOpenCodeConfig(t *testing.T) {
	is := func(want bool, what string) {
		t.Helper()
		hubSearchForget()
		if got := HubFindsFrom("opencode", "2.6.7"); got != want {
			t.Errorf("%s: searches %v, want %v", what, got, want)
		}
	}
	dir, system := codeModeHome(t, "", "")
	is(false, "no config")
	writeFile(t, filepath.Join(dir, "opencode.jsonc"), "\xef\xbb\xbf{ // mine\n \"permission\": {\"bash\": \"ask\"}, }")
	is(true, "opencode.jsonc")
	writeFile(t, filepath.Join(system, "opencode.json"), `{"permission":{"execute":"deny"}}`)
	is(false, "denied for the whole computer")
	writeFile(t, filepath.Join(dir, "opencode.json"), `{"permission":{"execute":"allow"}}`)
	is(true, "the user's own over the computer's")
	writeFile(t, filepath.Join(dir, "opencode.jsonc"), `{"permission":{"execute":"deny"}}`)
	is(false, "opencode.jsonc over opencode.json")
	os.Remove(filepath.Join(dir, "opencode.jsonc"))
	if err := os.Mkdir(filepath.Join(dir, "opencode.jsonc"), 0o755); err != nil {
		t.Fatal(err)
	}
	is(false, "one that can't be read")
	os.Remove(filepath.Join(dir, "opencode.jsonc"))
	is(true, "it is gone again")

	os.Remove(filepath.Join(system, "opencode.json"))
	moved := t.TempDir()
	t.Setenv("OPENCODE_CONFIG_DIR", moved)
	is(false, "none in the folder OPENCODE_CONFIG_DIR names")
	writeFile(t, filepath.Join(moved, "opencode.json"), `{}`)
	is(true, "OPENCODE_CONFIG_DIR")
	writeFile(t, filepath.Join(moved, "opencode.json"), `{"mcp":{"magpie":{"codemode":false}}}`)
	is(false, "off for the router there")
}

// What was read of its settings is kept for hubSearchFor, as a Claude
// Code's is: the router asks on every tools/list.
func TestHubFindsFromKeptAWhile(t *testing.T) {
	dir, _ := codeModeHome(t, "", `{}`)
	if !HubFindsFrom("opencode", "2.6.7") {
		t.Fatal("doesn't search")
	}
	writeFile(t, filepath.Join(dir, "opencode.json"), `{"permission":"deny"}`)
	if !HubFindsFrom("opencode", "2.6.7") {
		t.Fatal("read again at once")
	}
	hubSearch.Lock()
	s, ok := hubSearch.seen["opencode"]
	if ok {
		s.at = s.at.Add(-hubSearchFor)
		hubSearch.seen["opencode"] = s
	}
	hubSearch.Unlock()
	if !ok {
		t.Fatal("what was read isn't kept")
	}
	if HubFindsFrom("opencode", "2.6.7") {
		t.Fatal("not read again after hubSearchFor")
	}
}

// An OpenCode in a WSL distro is judged by the config in that distro, and
// one in a distro that isn't running can't be.
func TestHubFindsFromReadsWSL(t *testing.T) {
	codeModeHome(t, "", `{"permission":"deny"}`)
	deb, arch := t.TempDir(), t.TempDir()
	probe := "home:/home/me\ndir:.config/opencode\n"
	fakeWSL(t, "Debian\r\nArch\r\nStopped\r\n", "Debian\r\nArch\r\n",
		map[string]string{"Debian": probe, "Arch": probe}, map[string]string{"Debian": deb, "Arch": arch})
	wslDistros()
	writeFile(t, filepath.Join(deb, "home", "me", ".config", "opencode", "opencode.json"), `{}`)
	writeFile(t, filepath.Join(arch, "home", "me", ".config", "opencode", "opencode.json"), `{"mcp":{"magpie":{"codemode":false}}}`)
	for id, want := range map[string]bool{"opencode@wsl:Debian": true, "opencode@wsl:Arch": false, "opencode@wsl:Stopped": false, "opencode": false} {
		if got := HubFindsFrom(id, "2.6.7"); got != want {
			t.Errorf("HubFindsFrom(%s) = %v, want %v", id, got, want)
		}
	}
	if HubFindsFrom("opencode@wsl:Debian", "1.19.6") {
		t.Error("OpenCode 1 in WSL searches")
	}
}
