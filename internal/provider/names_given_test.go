package provider

import (
	"os"
	"strings"
	"testing"
)

// The names WorkBuddy was given for ids are kept beside each other, the
// last model a name went to its own, and a file that can't be read is left
// as it is: what is in it isn't known to be nothing.
func TestNamesGivenKept(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/.config")
	if err := NoteNamesGiven("workbuddy", map[string]string{"GPT-5.5 · CX": "codex/gpt-5.5", "GPT-5.4": "codex/gpt-5.4"}); err != nil {
		t.Fatal(err)
	}
	if err := NoteNamesGiven("workbuddy", map[string]string{"GPT-5.5 · CY": "codex/gpt-5.5", "GPT-5.4": "copilot/gpt-5.4"}); err != nil {
		t.Fatal(err)
	}
	if err := NoteNamesGiven("workbuddy-ai", map[string]string{"GPT-5.4": "zai/gpt-5.4"}); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]string{"GPT-5.5 · CX": "codex/gpt-5.5", "GPT-5.5 · CY": "codex/gpt-5.5", "GPT-5.4": "copilot/gpt-5.4", "GPT-5.3": ""} {
		if got := NameGiven("workbuddy", name); got != id {
			t.Errorf("%q was given for %q, want %q", name, got, id)
		}
	}
	const half = `{"workbuddy": {"GPT-5.5 · CX": "codex/`
	if err := os.WriteFile(namesGivenPath(), []byte(half), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := NoteNamesGiven("workbuddy", map[string]string{"X": "a/x"}); err == nil || !strings.Contains(err.Error(), "names-given.json") {
		t.Errorf("written over a file that can't be read: %v", err)
	}
	if b, _ := os.ReadFile(namesGivenPath()); string(b) != half {
		t.Errorf("now %s", b)
	}
	if got := NameGiven("workbuddy", "GPT-5.5 · CX"); got != "" {
		t.Errorf("%q from a file that can't be read", got)
	}
}

// Past its most, only the names of models the agent is given now are kept.
func TestNamesGivenBounded(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/.config")
	was := namesGivenMost
	namesGivenMost = 3
	t.Cleanup(func() { namesGivenMost = was })
	for _, names := range []map[string]string{
		{"A · 1": "a/a", "B · 1": "b/b"}, {"A · 2": "a/a"}, {"A · 3": "a/a"},
	} {
		if err := NoteNamesGiven("workbuddy", names); err != nil {
			t.Fatal(err)
		}
	}
	if NameGiven("workbuddy", "B · 1") != "" || NameGiven("workbuddy", "A · 1") != "a/a" || NameGiven("workbuddy", "A · 3") != "a/a" {
		all, _ := readNamesGiven()
		t.Fatalf("kept %v", all)
	}
}
