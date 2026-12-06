package sessions

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// #6228: Grok Build's updates.jsonl is its session transcript. The real
// Grok 1.0.67 fixture has a chunked prompt, an earlier reply, thinking, two
// tool calls and their completed results, then the reply that used them
func TestGrokBuildTranscript(t *testing.T) {
	inZone(t, 0)
	claude, _ := setup(t)
	home := filepath.Join(filepath.Dir(claude), "home")
	copyTree(t, "testdata/grok-tools", filepath.Join(home, ".grok"))

	id := "01a1826b-5457-7d52-9706-c7e26b3fe171"
	s := find(t, List(0), "grok", id)
	if !s.Transcript {
		t.Fatal("listed with no conversation to show")
	}
	tr, err := TranscriptOf(s)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"user/text: First run the shell command `cat notes.txt` and tell me its output. Then use the greet-user skill to greet me.",
		"assistant/thinking: I will run `cat notes.txt` and report its output. I will read the greet-user skill before greeting you.",
		"assistant/text: I'll run `cat notes.txt` first, then read the greet-user skill so I can greet you the way it specifies.",
		"assistant/tool_use/run_terminal_command: { \"command\": \"cat notes.txt\", \"description\": \"Print contents of notes.txt\" }",
		"assistant/tool_use/read_file: { \"target_file\": \"/private/tmp/claude-501/-Users-yetone-workspace-projects-magpie/4c056ab3-f2e6-4918-b774-da5c713ce1e3/scratchpad/grokhome/.grok/skills/greet-user/SKILL.md\" }",
		"tool/tool_result/read_file: 1→--- name: greet-user description: Use when the user asks to be greeted in the house style. --- Greet the user with exactly: \"Ahoy from the greet-user skill!\"",
		"tool/tool_result/run_terminal_command: hello",
		"assistant/thinking: The file `notes.txt` contains the text \"hello\".",
		"assistant/text: `cat notes.txt` printed: ``` hello ``` Ahoy from the greet-user skill!",
	}
	var got []string
	for _, p := range tr.Parts {
		name := ""
		if p.Name != "" {
			name = "/" + p.Name
		}
		text := strings.Join(strings.Fields(p.Text), " ")
		got = append(got, p.Role+"/"+p.Kind+name+": "+text)
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("parts\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	var md bytes.Buffer
	if err := WriteMarkdown(&md, s, "Grok Build"); err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"run_terminal_command", "greet-user", "Ahoy from the greet-user skill!"} {
		if !strings.Contains(md.String(), word) {
			t.Errorf("Markdown has no %q:\n%s", word, md.String())
		}
	}
	if hit, found, err := SearchSession(context.Background(), s, NeedleOf("Ahoy from the greet-user skill")); err != nil || !found || hit.Kind != "text" {
		t.Fatalf("search: %+v %v %v", hit, found, err)
	}
}

// A host command is context, and an updates file with only hooks is stated
// as unsupported rather than shown as an empty conversation
func TestGrokBuildTranscriptCommandsAndIncompleteFiles(t *testing.T) {
	root := "testdata/grok-tools/sessions/%2Fwork%2Fgrok-tools"
	compact := Session{
		Agent: "grok",
		ID:    "01a1826c-7ff2-7f92-8ba4-feb3b83bad3a",
		Path:  filepath.Join(root, "01a1826c-7ff2-7f92-8ba4-feb3b83bad3a", "updates.jsonl"),
	}
	tr, err := TranscriptOf(compact)
	if err != nil || len(tr.Parts) != 1 || tr.Parts[0].Role != "user" || tr.Parts[0].Kind != "context" || tr.Parts[0].Text != "/compact" {
		t.Fatalf("compact: %+v %v", tr, err)
	}

	hooks := Session{
		Agent: "grok",
		ID:    "no-conversation",
		Path:  filepath.Join(t.TempDir(), "updates.jsonl"),
	}
	writeLines(t, hooks.Path,
		`{"timestamp":1790496000,"method":"_x.ai/session/update","params":{"update":{"sessionUpdate":"hook_execution","event_name":"session_start","runs":[]}}}`,
		`{"timestamp":1790496010,"method":"_x.ai/session/update","params":{"update":{"sessionUpdate":"turn_completed"}}}`,
	)
	if _, err := TranscriptOf(hooks); !errors.Is(err, ErrNoTranscript) {
		t.Fatalf("incomplete format error = %v, want ErrNoTranscript", err)
	}
}

// A phrase split between Grok Build's chunks is searched in the joined
// message, since no single updates line holds every word
func TestGrokBuildTranscriptSearchChunkedWords(t *testing.T) {
	setup(t)
	s := Session{
		Agent: "grok",
		ID:    "0190aaaa-0000-7000-8000-00000000000a",
		Path:  filepath.Join("testdata/grok/sessions/%2Fwork%2Fgrok", "0190aaaa-0000-7000-8000-00000000000a", "updates.jsonl"),
	}
	hit, found, err := SearchSession(context.Background(), s, NeedleOf("Port the parser"))
	if err != nil || !found || !strings.Contains(hit.Match, "Port the parser") {
		t.Fatalf("search: %+v %v %v", hit, found, err)
	}
}
