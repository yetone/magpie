package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/memory"
)

func instrOut(t *testing.T, args ...string) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() { b, _ := io.ReadAll(r); done <- string(b) }()
	err = libraryCmd(append([]string{"library", "instructions"}, args...))
	w.Close()
	os.Stdout = old
	out := <-done
	r.Close()
	return out, err
}

func instrRowOf(t *testing.T, id string) library.AgentInstructions {
	t.Helper()
	v, err := library.ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range v.Agents {
		if r.Agent == id || slices.Contains(r.Same, id) {
			return r
		}
	}
	t.Fatalf("no instructions row for %s: %+v", id, v.Agents)
	return library.AgentInstructions{}
}

func extraFiles(t *testing.T) []string {
	t.Helper()
	es, err := os.ReadDir(filepath.Join(library.Dir(), "instructions"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

// magpie library instructions extra <agent> sets, shows and clears what
// one agent gets besides the shared text, and writes it into its file
// once the agent is switched on.
func TestLibraryInstructionsExtraCmd(t *testing.T) {
	projectSandbox(t)
	if _, err := instrOut(t, "agents", "claude"); err != nil {
		t.Fatal(err)
	}
	out, err := instrOut(t, "extra", "claude", "--", "Answer", "-briefly-", "in", "Chinese")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "claude gets this besides") || strings.Contains(out, "isn't switched on") {
		t.Errorf("set said: %s", out)
	}
	r := instrRowOf(t, "claude")
	if r.Extra != "Answer -briefly- in Chinese" {
		t.Fatalf("extra: %q", r.Extra)
	}
	if b, err := os.ReadFile(r.Path); err != nil || !strings.Contains(string(b), "Answer -briefly- in Chinese") {
		t.Fatalf("claude's file: %q %v", b, err)
	}
	if out, err = instrOut(t, "extra", "claude"); err != nil || !strings.Contains(out, "Answer -briefly- in Chinese") {
		t.Errorf("show: %q %v", out, err)
	}
	if out, err = instrOut(t, "extra", "claude", "--json"); err != nil {
		t.Fatal(err)
	}
	var one map[string]any
	if err := json.Unmarshal([]byte(out), &one); err != nil || one["agent"] != "claude" || one["text"] != "Answer -briefly- in Chinese" || one["on"] != true {
		t.Errorf("show --json: %s %v", out, err)
	}
	if out, err = instrOut(t, "extra", "--json"); err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) != 1 || list[0]["agent"] != "claude" {
		t.Errorf("list --json: %s %v", out, err)
	}
	// --json is refused on a form that writes, which writes nothing
	if _, err := instrOut(t, "extra", "claude", "other", "--json"); err == nil {
		t.Error("--json taken with a text")
	}
	// a word starting with - outside -- is refused
	if _, err := instrOut(t, "extra", "claude", "be", "-x"); err == nil {
		t.Error("an unknown switch was taken as text")
	}
	if r := instrRowOf(t, "claude"); r.Extra != "Answer -briefly- in Chinese" {
		t.Errorf("a refused form changed it: %q", r.Extra)
	}
	if out, err = instrOut(t, "extra", "claude", "none"); err != nil || !strings.Contains(out, "nothing besides") {
		t.Fatalf("clear: %q %v", out, err)
	}
	r = instrRowOf(t, "claude")
	if r.Extra != "" {
		t.Errorf("cleared, still %q", r.Extra)
	}
	if b, _ := os.ReadFile(r.Path); strings.Contains(string(b), "Answer -briefly-") {
		t.Errorf("cleared, the file still has it: %q", b)
	}
	if fs := extraFiles(t); slices.Contains(fs, "claude.md") {
		t.Errorf("cleared, its file stays: %v", fs)
	}
}

// One not switched on for instructions keeps the text, and is told how to
// get it written.
func TestLibraryInstructionsExtraNotOn(t *testing.T) {
	projectSandbox(t)
	out, err := instrOut(t, "extra", "codex", "Use tabs")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "isn't switched on") || !strings.Contains(out, "magpie library instructions agents") {
		t.Errorf("no warning: %s", out)
	}
	r := instrRowOf(t, "codex")
	if r.Extra != "Use tabs" || r.On {
		t.Errorf("row: %+v", r)
	}
	if b, _ := os.ReadFile(r.Path); strings.Contains(string(b), "Use tabs") {
		t.Errorf("written while off: %q", b)
	}
}

// An agent magpie writes no instructions for is refused, and no file is
// left in the library for it.
func TestLibraryInstructionsExtraUnknownAgent(t *testing.T) {
	projectSandbox(t)
	before := extraFiles(t)
	for _, a := range []string{"nosuchagent", "../evil"} {
		if _, err := instrOut(t, "extra", a, "hello"); err == nil {
			t.Errorf("%s was taken", a)
		}
		if _, err := instrOut(t, "extra", a); err == nil {
			t.Errorf("%s shown", a)
		}
	}
	if after := extraFiles(t); !slices.Equal(before, after) {
		t.Errorf("files %v, were %v", after, before)
	}
}

// Two agents reading one file are one row: naming the one that isn't the
// row's agent keeps the text for the row's agent, and says so.
func TestLibraryInstructionsExtraTwinGoesToOwner(t *testing.T) {
	projectSandbox(t)
	h := os.Getenv("HOME")
	p := filepath.Join(h, ".claude", "cc-haha", "providers.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"schemaVersion": 11, "activeId": null, "providers": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := instrRowOf(t, "claude")
	if len(r.Same) == 0 {
		t.Fatalf("no twin: %+v", r)
	}
	twin := r.Same[0]
	out, err := instrOut(t, "extra", twin, "Be terse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "kept for "+r.Agent) {
		t.Errorf("no note naming the owner: %s", out)
	}
	if got := instrRowOf(t, twin); got.Agent != r.Agent || got.Extra != "Be terse" {
		t.Errorf("row: %+v", got)
	}
	if fs := extraFiles(t); !slices.Contains(fs, r.Agent+".md") || slices.Contains(fs, twin+".md") {
		t.Errorf("files: %v", fs)
	}
	// the owner itself named: no note
	if out, err = instrOut(t, "extra", r.Agent, "Be terse"); err != nil || strings.Contains(out, "kept for") {
		t.Errorf("owner: %q %v", out, err)
	}
}

// memory on|off and memory why on|off switch what the Memory page's
// switches do.
func TestLibraryInstructionsMemoryCmd(t *testing.T) {
	projectSandbox(t)
	if _, err := instrOut(t, "agents", "claude"); err != nil {
		t.Fatal(err)
	}
	text, kind := "The user prefers short answers", memory.Preference
	if _, _, err := memory.Save(memory.Input{Text: &text, Kind: &kind}, memory.FromUser, nil, nil); err != nil {
		t.Fatal(err)
	}
	// on first, so off below has a summary in the file to take out
	if _, err := instrOut(t, "memory", "on"); err != nil {
		t.Fatal(err)
	}
	path := instrRowOf(t, "claude").Path
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), "short answers") {
		t.Fatalf("on, the file has no memory: %q %v", b, err)
	}
	if _, err := instrOut(t, "memory", "off"); err != nil {
		t.Fatal(err)
	}
	if on, _, err := library.MemoryInInstructions(); err != nil || on {
		t.Fatalf("off: %v %v", on, err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "short answers") {
		t.Errorf("off, the file still has memory: %q", b)
	}
	out, err := instrOut(t, "memory")
	if err != nil || !strings.Contains(out, "instructions: off") {
		t.Errorf("show: %q %v", out, err)
	}
	if _, err := instrOut(t, "memory", "on"); err != nil {
		t.Fatal(err)
	}
	if on, _, err := library.MemoryInInstructions(); err != nil || !on {
		t.Fatalf("on: %v %v", on, err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), "short answers") {
		t.Errorf("on, the file has no memory: %q", b)
	}

	if _, err := instrOut(t, "memory", "why", "off"); err != nil {
		t.Fatal(err)
	}
	if omit, err := memory.DigestOmitWhy(); err != nil || !omit {
		t.Errorf("why off: omit %v %v", omit, err)
	}
	if out, err := instrOut(t, "memory", "why"); err != nil || !strings.Contains(out, "why: off") {
		t.Errorf("why show: %q %v", out, err)
	}
	if _, err := instrOut(t, "memory", "why", "on"); err != nil {
		t.Fatal(err)
	}
	if omit, err := memory.DigestOmitWhy(); err != nil || omit {
		t.Errorf("why on: omit %v %v", omit, err)
	}
	for _, bad := range [][]string{{"memory", "maybe"}, {"memory", "why", "x"}, {"memory", "on", "off"}} {
		if _, err := instrOut(t, bad...); err == nil {
			t.Errorf("%v taken", bad)
		}
	}
}

// A write that leaves an agent's file as it was says which, and is an
// error: a script is not told it succeeded.
func TestLibraryInstructionsProblemsAreAnError(t *testing.T) {
	projectSandbox(t)
	if _, err := instrOut(t, "agents", "claude"); err != nil {
		t.Fatal(err)
	}
	path := instrRowOf(t, "claude").Path
	// a folder where the file is: it can't be read, so nothing is written
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := instrOut(t, "extra", "claude", "Be terse")
	if err == nil || !strings.Contains(err.Error(), "claude") {
		t.Errorf("no error naming claude: %v: %s", err, out)
	}
	if !strings.Contains(out, "claude") || !strings.Contains(out, "instructions:") {
		t.Errorf("the problem isn't printed: %s", out)
	}
	for _, args := range [][]string{{"memory", "off"}, {"memory", "on"}} {
		if out, err := instrOut(t, args...); err == nil {
			t.Errorf("%v: no error: %s", args, out)
		}
	}
}

// take puts an agent's edit of its file into the shared text (#12087), and
// rewrite puts the shared text over one; both want an agent named.
func TestLibraryInstructionsTakeAndRewrite(t *testing.T) {
	projectSandbox(t)
	text := "Use tabs."
	if _, err := library.SaveInstructions(library.InstructionsChange{Agents: []string{"claude", "codex"}, Shared: &text}); err != nil {
		t.Fatal(err)
	}
	edit := func(from, to string) {
		t.Helper()
		p := instrRowOf(t, "claude").Path
		b, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(b), from) {
			t.Fatalf("claude's file: %q %v", b, err)
		}
		if err := os.WriteFile(p, []byte(strings.Replace(string(b), from, to, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	said := func(id, want string) {
		t.Helper()
		if b, err := os.ReadFile(instrRowOf(t, id).Path); err != nil || !strings.Contains(string(b), want) {
			t.Errorf("%s's file: %q %v, want %q", id, b, err, want)
		}
	}
	edit("Use tabs.", "Use tabs.\nRun the tests.")
	if _, err := instrOut(t, "take", "claude"); err != nil {
		t.Fatal(err)
	}
	said("codex", "Use tabs.\nRun the tests.")
	edit("Run the tests.", "Run nothing.")
	if _, err := instrOut(t, "rewrite", "claude"); err != nil {
		t.Fatal(err)
	}
	said("claude", "Use tabs.\nRun the tests.")
	if _, err := instrOut(t, "take", "claude"); err == nil {
		t.Error("nothing was changed, and take says nothing of it")
	}
	for _, how := range []string{"take", "rewrite"} {
		if _, err := instrOut(t, how, "none"); err == nil || !strings.Contains(err.Error(), "name an agent") {
			t.Errorf("%s none: %v", how, err)
		}
	}
}

// take-edits turns on that an agent's edit of its file goes into the
// library by itself (AXmake110 on X), says which it is, and takes nothing
// but on and off.
func TestLibraryInstructionsTakeEditsCmd(t *testing.T) {
	projectSandbox(t)
	text := "Use tabs."
	if _, err := library.SaveInstructions(library.InstructionsChange{Agents: []string{"claude", "codex"}, Shared: &text}); err != nil {
		t.Fatal(err)
	}
	p := instrRowOf(t, "claude").Path
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(b), "Use tabs.", "Use tabs.\nRun the tests.", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	codex := func() string {
		b, err := os.ReadFile(instrRowOf(t, "codex").Path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	is := func(on bool, args ...string) {
		t.Helper()
		out, err := instrOut(t, append([]string{"take-edits"}, args...)...)
		if want := "automatically: " + onOff(on); err != nil || !strings.Contains(out, want) {
			t.Errorf("take-edits %v: %q %v, want %q", args, out, err, want)
		}
		if got, err := library.TakesInstrEdits(); err != nil || got != on {
			t.Errorf("after take-edits %v: %v %v", args, got, err)
		}
	}
	is(false)
	for _, args := range [][]string{{"--help"}, {"yes"}, {"on", "off"}} {
		if out, err := instrOut(t, append([]string{"take-edits"}, args...)...); err == nil {
			t.Errorf("take-edits %v: no error: %s", args, out)
		}
	}
	is(false)
	if strings.Contains(codex(), "Run the tests.") {
		t.Error("Codex got an edit no one took")
	}
	is(true, "on")
	if !strings.Contains(codex(), "Use tabs.\nRun the tests.") {
		t.Errorf("Codex's file: %q", codex())
	}
	is(true)
	is(false, "off")
}
