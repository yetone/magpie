package agent

import (
	"testing"
)

// magpie leaves no "env": {} behind in a settings.json that had none: its
// last variable taken out, the env it made goes too. One the user had,
// empty as it was, stays.
func TestClaudeLeavesNoEmptyEnv(t *testing.T) {
	disconnect := func(t *testing.T, home string) {
		t.Helper()
		if err := claude(home).Disconnect(); err != nil {
			t.Fatal(err)
		}
	}
	noModel := func(t *testing.T, home string) {
		t.Helper()
		if err := claude(home).Apply("model", ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, body string
		off        func(*testing.T, string)
	}{
		{"none", "{\n  \"theme\": \"dark\",\n  \"model\": \"opus\"\n}\n", disconnect},
		{"an empty one", "{\n  \"env\": {},\n  \"theme\": \"dark\"\n}\n", disconnect},
		{"the user's own", "{\n  \"env\": {\n    \"FOO\": \"1\"\n  },\n  \"theme\": \"dark\"\n}\n", disconnect},
		{"their own endpoint", "{\n  \"env\": {\n    \"ANTHROPIC_BASE_URL\": \"https://relay.example\"\n  }\n}\n", disconnect},
		{"none, by the model", "{\n  \"theme\": \"dark\"\n}\n", noModel},
		{"an empty one, by the model", "{\n  \"env\": {},\n  \"theme\": \"dark\"\n}\n", func(t *testing.T, home string) {
			noModel(t, home)
			disconnect(t, home)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home, path := localCheckHome(t, c.body)
			for range 2 { // connected again, it is the same
				if err := claude(home).Apply("model", "v/gpt-x"); err != nil {
					t.Fatal(err)
				}
				if readFile(path) == c.body {
					t.Fatal("magpie wrote nothing")
				}
				c.off(t, home)
				if got := readFile(path); got != c.body {
					t.Fatalf("left:\n%s\nwas:\n%s", got, c.body)
				}
			}
		})
	}
}

// Claude Desktop's window and capabilities, written there for its Code tab
// with Claude Code itself off magpie, leave none either. A poll of a file
// magpie never wrote changes nothing.
func TestClaudeDesktopLeavesNoEmptyEnv(t *testing.T) {
	for name, body := range map[string]string{
		"none":         "{\n  \"theme\": \"dark\"\n}\n",
		"an empty one": "{\n  \"env\": {},\n  \"theme\": \"dark\"\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			home, path := desktopWindowSandbox(t)
			writeFile(t, path, body)
			same := func(when string) {
				t.Helper()
				if got := readFile(path); got != body {
					t.Fatalf("%s:\n%s\nwas:\n%s", when, got, body)
				}
			}
			if err := claude(home).Sync(); err != nil {
				t.Fatal(err)
			}
			same("never on magpie")
			for _, v := range []string{"magpie", ""} {
				if err := claudeDesktop(home).Field("provider").Set(v); err != nil {
					t.Fatal(err)
				}
				if v != "" && readFile(path) == body {
					t.Fatal("magpie wrote nothing")
				}
			}
			same("Desktop off magpie")
		})
	}
}
