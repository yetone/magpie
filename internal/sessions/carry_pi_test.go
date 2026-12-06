package sessions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// The fixtures are real sessions of one folder, made in a sandbox home
// against a fake endpoint: Pi 1.7.0 running bash and read, a pasted image,
// two `!` commands of the user's (one kept from the model), and a
// compaction that kept the last turn's call; and oh-my-pi 19.3.0 running
// bash over two turns. Only the text of Pi's system message is taken out;
// its line stays, as the chain of parents runs through it.
const (
	carryPi   = "01a23326-040e-75ca-97f4-b4df48a77a2b"
	carryOmp  = "01a23327-1f5c-7192-97c7-7f23fe539d68"
	carryPiWd = "/Volumes/ERAZER PSSD P800 2TB Media/dev/wt/magpie-carry-all-scratch/work"
)

// piSetup puts the Pi fixture where Pi keeps it, in the sandbox home
// carrySetup made, and says its file.
func piSetup(t *testing.T) string {
	t.Helper()
	return putFixture(t, "testdata/carry/pi-tools.jsonl", filepath.Join(PiDir(), "sessions", piFolderName(carryPiWd), "2026-12-01T19-47-39-151Z_"+carryPi+".jsonl"))
}

// ompSetup puts the omp fixture where omp keeps it.
func ompSetup(t *testing.T) string {
	t.Helper()
	return putFixture(t, "testdata/carry/omp-tools.jsonl", filepath.Join(OmpDir(), "sessions", piFolderName(carryPiWd), "2026-12-01T19-48-51-676Z_"+carryOmp+".jsonl"))
}

func putFixture(t *testing.T, src, to string) string {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(to), 0o755)
	if err := os.WriteFile(to, b, 0o644); err != nil {
		t.Fatal(err)
	}
	Reset()
	return to
}

func carryNames(cs []Carry) string {
	var out []string
	for _, c := range cs {
		n := c.Agent
		if !c.Convert {
			n += "(native)"
		}
		out = append(out, n)
	}
	return strings.Join(out, ",")
}

// A Pi session is read as Pi sends it to its model again: after the
// compaction, its summary in Pi's words and the turn it kept; the user's
// `!` command as Pi tells the model of it, the one kept from the model left
// behind; the pasted image; bash as a shell command, read as a call.
func TestCarryPiRead(t *testing.T) {
	carrySetup(t)
	path := piSetup(t)
	old := ompThere
	ompThere = func() bool { return true }
	t.Cleanup(func() { ompThere = old })
	s, ok := Find("pi", carryPi)
	if !ok {
		t.Fatal("pi session not found")
	}
	if got := carryNames(s.Carry); got != "omp(native),claude,codex,opencode,grok" {
		t.Fatalf("carry %s", got)
	}
	items, err := piCarryItems(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	items = pairCarry(items)
	// what Pi sent with "NOTOOL last words", and its answer
	if got := itemKinds(items); got != "user,call,assistant,user,assistant" {
		t.Fatalf("kinds %s: %+v", got, items)
	}
	if !strings.HasPrefix(items[0].Text, piCompactionPrefix+"Fake title\n\n---\n\n**Turn Context (split turn):**") || !strings.HasSuffix(items[0].Text, "</read-files>\n</summary>") {
		t.Fatalf("summary %q", items[0].Text)
	}
	if c := items[1]; c.Shell != "echo hello-from-tool" || c.Result != "hello-from-tool\n" || !c.Done || c.Name != "bash" {
		t.Fatalf("call %+v", c)
	}
	if items[3].Text != "NOTOOL last words" || items[4].Text != "Plain answer, no tool." {
		t.Fatalf("after %+v", items[3:])
	}

	// before the compaction: the whole branch
	b := []byte(sum(t, path))
	cut := strings.Index(string(b), `{"type":"compaction"`)
	os.WriteFile(path, b[:cut], 0o644)
	items, err = piCarryItems(path)
	if err != nil {
		t.Fatal(err)
	}
	items = pairCarry(items)
	if got := itemKinds(items); got != "user,call,assistant,user,assistant,user,assistant,user,call,assistant,user,user,call,assistant,user,assistant,user,call,assistant" {
		t.Fatalf("kinds %s: %+v", got, items)
	}
	if img := items[5]; len(img.Images) != 1 || img.Images[0] != carryRed || !strings.HasSuffix(img.Text, "NOTOOL what colour is this") {
		t.Fatalf("image %+v", img)
	}
	if bang := items[10]; bang.Text != "Ran `echo from-user-bang`\n```\nfrom-user-bang\n\n```" {
		t.Fatalf("! command %q", bang.Text)
	}
	if rd := items[12]; rd.Name != "read" || rd.Shell != "" || !strings.Contains(rd.Input, "notes.txt") || rd.Result != "hello notes\n" {
		t.Fatalf("read %+v", rd)
	}
	for _, it := range items {
		if strings.Contains(it.Text, "hidden") {
			t.Fatal("a ! command kept from the model was carried")
		}
	}
}

// Pi's branches: the one the session is on is read, a context_edit's
// replacement stands for what it edits, one that drops a message drops it,
// and a branch summary is in Pi's words.
func TestCarryPiBranchAndEdits(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "s.jsonl")
	os.WriteFile(p, []byte(`{"type":"session","version":3,"id":"s","timestamp":"2026-12-01T00:00:00.000Z","cwd":"/w"}
{"type":"message","id":"a","parentId":null,"timestamp":"2026-12-01T00:00:01.000Z","message":{"role":"user","content":"first"}}
{"type":"message","id":"b","parentId":"a","timestamp":"2026-12-01T00:00:02.000Z","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"left behind"}]}}
{"type":"branch_summary","id":"c","parentId":"a","timestamp":"2026-12-01T00:00:03.000Z","fromId":"b","summary":"tried b"}
{"type":"message","id":"d","parentId":"c","timestamp":"2026-12-01T00:00:04.000Z","message":{"role":"assistant","content":[{"type":"text","text":"old words"}]}}
{"type":"message","id":"e","parentId":"d","timestamp":"2026-12-01T00:00:05.000Z","message":{"role":"user","content":[{"type":"text","text":"dropped"}]}}
{"type":"context_edit","id":"f","parentId":"e","timestamp":"2026-12-01T00:00:06.000Z","targetId":"d","replacement":{"content":"new words"}}
{"type":"context_edit","id":"g","parentId":"f","timestamp":"2026-12-01T00:00:07.000Z","targetId":"e","replacement":null}
{"type":"custom_message","id":"h","parentId":"g","timestamp":"2026-12-01T00:00:08.000Z","customType":"x","content":"an extension's","display":true}
{"type":"message","id":"i","parentId":"h","timestamp":"2026-12-01T00:00:09.000Z","message":{"role":"user","content":[{"type":"text","text":"last"}]}}
`), 0o644)
	items, err := piCarryItems(p)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range items {
		got = append(got, it.Kind+":"+it.Text)
	}
	want := "user:first|user:" + piBranchPrefix + "tried b" + piBranchSuffix + "|assistant:new words|user:last"
	if strings.Join(got, "|") != want {
		t.Fatalf("got %q", got)
	}
}

// A cut file is read up to its last whole line; an empty one, or one with
// no message, isn't carried.
func TestCarryPiCutAndEmpty(t *testing.T) {
	carrySetup(t)
	path := piSetup(t)
	b := []byte(sum(t, path))
	// the first prompt and half the call after it
	cut := strings.Index(string(b), `{"type":"toolCall"`)
	os.WriteFile(path, b[:cut], 0o644)
	items, err := piCarryItems(path)
	if err != nil || itemKinds(items) != "user" || items[0].Text != "Run a command please" {
		t.Fatalf("cut %s %v", itemKinds(items), err)
	}
	s, ok := Find("pi", carryPi)
	if !ok {
		t.Fatal("cut session not found")
	}
	if _, err := CarryOver(s, "claude"); err != nil {
		t.Fatalf("cut: %v", err)
	}
	for _, body := range []string{"", `{"type":"session","version":3,"id":"` + carryPi + `","timestamp":"2026-12-01T19:47:39.151Z","cwd":"` + carryPiWd + `"}` + "\n"} {
		carriedMu.Lock()
		carried = map[carryKey]CarryResult{}
		carriedMu.Unlock()
		os.WriteFile(path, []byte(body), 0o644)
		if _, err := CarryOver(s, "codex"); err == nil {
			t.Fatalf("%q carried", body)
		}
	}
	os.Remove(path)
	if _, err := CarryOver(s, "codex"); err == nil {
		t.Fatal("a session with no file carried")
	}
}

// A Claude Code session carried on in Pi: a new file where Pi keeps the
// folder's sessions, Pi's header and message lines each naming the one
// before, Bash as Pi's bash call and its result, the other tools as what
// the agent said, nothing counted as spent, and last the model Pi's
// settings name, so Pi goes on with it.
func TestCarryClaudeToPi(t *testing.T) {
	src, _ := carrySetup(t)
	before := sum(t, src)
	os.MkdirAll(PiDir(), 0o755)
	os.WriteFile(filepath.Join(PiDir(), "settings.json"), []byte(`{
  // Pi's own
  "defaultProvider": "magpie",
  "defaultModel": "auto/x",
}`), 0o644)
	s, ok := Find("claude", carryClaude)
	if !ok {
		t.Fatal("claude session not found")
	}
	r, err := CarryOver(s, "pi")
	if err != nil {
		t.Fatal(err)
	}
	if r.Agent != "pi" || filepath.Dir(r.Path) != filepath.Join(PiDir(), "sessions", piFolderName(carryCwd)) ||
		!regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d-\d\d-\d\d-\d{3}Z_`+regexp.QuoteMeta(r.ID)+`\.jsonl$`).MatchString(filepath.Base(r.Path)) ||
		!strings.Contains(r.Command, "pi --session "+r.ID) {
		t.Fatalf("result %+v", r)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(r.ID) {
		t.Fatalf("id %s isn't a uuid v7", r.ID)
	}
	if sum(t, src) != before {
		t.Fatal("the source was changed")
	}
	lines := readLines(t, r.Path)
	if h := lines[0]; h["type"] != "session" || h["version"] != 3.0 || h["id"] != r.ID || h["cwd"] != carryCwd {
		t.Fatalf("header %v", h)
	}
	parent := any(nil)
	ids := map[any]bool{}
	var call, result map[string]any
	for _, l := range lines[1:] {
		if l["parentId"] != parent || ids[l["id"]] || !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(l["id"].(string)) {
			t.Fatalf("line %v after %v", l, parent)
		}
		parent, ids[l["id"]] = l["id"], true
		m, _ := l["message"].(map[string]any)
		if m == nil {
			continue
		}
		if m["role"] == "assistant" {
			if m["model"] != "<synthetic>" || m["usage"].(map[string]any)["totalTokens"] != 0.0 {
				t.Fatalf("assistant %v", m)
			}
			for _, c := range m["content"].([]any) {
				if c := c.(map[string]any); c["type"] == "toolCall" && call == nil {
					call = c
					if m["stopReason"] != "toolUse" {
						t.Fatalf("stop %v", m["stopReason"])
					}
				}
			}
		}
		if m["role"] == "toolResult" && result == nil {
			result = m
		}
	}
	if call == nil || call["name"] != "bash" || call["arguments"].(map[string]any)["command"] != "wc -l calc.py" ||
		result["toolCallId"] != call["id"] || result["toolName"] != "bash" || result["content"].([]any)[0].(map[string]any)["text"] != "       6 calc.py" {
		t.Fatalf("call %v result %v", call, result)
	}
	last := lines[len(lines)-1]
	if last["type"] != "model_change" || last["provider"] != "magpie" || last["modelId"] != "auto/x" {
		t.Fatalf("last line %v", last)
	}
	raw := sum(t, r.Path)
	if strings.Contains(raw, "thinking") {
		t.Fatal("thinking written")
	}
	// read back as Pi's, the same conversation
	back, err := piCarryItems(r.Path)
	if err != nil {
		t.Fatal(err)
	}
	orig, _ := claudeCarryItems(src)
	orig = pairCarry(orig)
	for i, it := range orig {
		if it.Kind == "call" && it.Shell == "" {
			orig[i].Kind = "assistant"
		}
	}
	if itemKinds(pairCarry(back)) != itemKinds(orig) {
		t.Fatalf("read back %s, carried %s", itemKinds(pairCarry(back)), itemKinds(orig))
	}
	// magpie lists it as Pi's, nothing spent
	Reset()
	p, ok := Find("pi", r.ID)
	if !ok || p.Cwd != carryCwd || len(p.Models) != 0 || p.Tokens != (Tokens{}) {
		t.Fatalf("listed %+v (found %v)", p, ok)
	}
	again, err := CarryOver(s, "pi")
	if err != nil || again != r {
		t.Fatalf("again %+v %v, want %+v", again, err, r)
	}
}

// With no model in Pi's settings, no model_change is written, and Pi goes
// on with the model it starts with; the folder's settings come before
// Pi's own.
func TestPiCarryModel(t *testing.T) {
	carrySetup(t)
	wd := t.TempDir()
	items := []carryItem{{Kind: "user", Text: "hi"}, {Kind: "assistant", Text: "hello"}}
	r, err := writePiCarry(wd, items, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sum(t, r.Path), "model_change") {
		t.Fatal("a model written with none set")
	}
	os.MkdirAll(PiDir(), 0o755)
	os.WriteFile(filepath.Join(PiDir(), "settings.json"), []byte(`{"defaultProvider":"a","defaultModel":"a1"}`), 0o644)
	os.MkdirAll(filepath.Join(wd, ".pi"), 0o755)
	os.WriteFile(filepath.Join(wd, ".pi", "settings.json"), []byte(`{"defaultModel":"b1"}`), 0o644)
	if p, m := piModelChoice(wd); p != "a" || m != "b1" {
		t.Fatalf("model %s/%s", p, m)
	}
	// Pi told to keep its sessions in one folder
	flat := filepath.Join(t.TempDir(), "flat")
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", flat)
	r, err = writePiCarry(wd, items, time.Now())
	if err != nil || filepath.Dir(r.Path) != flat {
		t.Fatalf("flat %+v %v", r, err)
	}
}

// An omp session is read the same way, omp's title line and its own
// context left behind.
func TestCarryOmpRead(t *testing.T) {
	carrySetup(t)
	ompSetup(t)
	s, ok := Find("omp", carryOmp)
	if !ok {
		t.Fatal("omp session not found")
	}
	if got := carryNames(s.Carry); got != "claude,codex,opencode,grok,pi" {
		t.Fatalf("carry %s", got)
	}
	items, err := piCarryItems(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	items = pairCarry(items)
	if got := itemKinds(items); got != "user,call,assistant,user,assistant" {
		t.Fatalf("kinds %s: %+v", got, items)
	}
	if items[0].Text != "Run a command please" || items[1].Shell != "echo hello-from-tool" || items[1].Result != "hello-from-tool\n" || items[3].Text != "NOTOOL thanks" {
		t.Fatalf("items %+v", items)
	}
	for _, it := range items {
		if strings.Contains(it.Text, "system-reminder") {
			t.Fatal("omp's own context carried")
		}
	}
}

// A Codex session carried on in omp: omp's 256-byte title line first, its
// header with the title, then the same lines as Pi's; the model left to
// omp, and magpie lists it as omp's.
func TestCarryCodexToOmp(t *testing.T) {
	_, src := carrySetup(t)
	before := sum(t, src)
	s, ok := Find("codex", carryCodex)
	if !ok {
		t.Fatal("codex session not found")
	}
	s.Title = strings.Repeat("标题", 100)
	r, err := CarryOver(s, "omp")
	if err != nil {
		t.Fatal(err)
	}
	if r.Agent != "omp" || filepath.Dir(r.Path) != filepath.Join(OmpDir(), "sessions", ompFolderName(carryCwd)) || !strings.Contains(r.Command, "omp --resume "+r.ID) {
		t.Fatalf("result %+v", r)
	}
	if sum(t, src) != before {
		t.Fatal("the source was changed")
	}
	raw := sum(t, r.Path)
	first, _, _ := strings.Cut(raw, "\n")
	if len(first)+1 != 256 {
		t.Fatalf("title line of %d bytes", len(first)+1)
	}
	lines := readLines(t, r.Path)
	title, _ := lines[0]["title"].(string)
	if lines[0]["type"] != "title" || title == "" || !strings.HasPrefix(s.Title, title) || !utf8.ValidString(title) {
		t.Fatalf("title %v", lines[0])
	}
	if h := lines[1]; h["type"] != "session" || h["id"] != r.ID || h["title"] != s.Title || h["cwd"] != carryCwd {
		t.Fatalf("header %v", h)
	}
	if strings.Contains(raw, "model_change") {
		t.Fatal("a model written for omp")
	}
	back, err := piCarryItems(r.Path)
	if err != nil {
		t.Fatal(err)
	}
	orig, _ := codexCarryItems(src)
	orig = pairCarry(orig)
	for i, it := range orig {
		if it.Kind == "call" && it.Shell == "" {
			orig[i].Kind = "assistant"
		}
	}
	if itemKinds(pairCarry(back)) != itemKinds(orig) {
		t.Fatalf("read back %s, carried %s", itemKinds(pairCarry(back)), itemKinds(orig))
	}
	Reset()
	o, ok := Find("omp", r.ID)
	if !ok || o.Cwd != carryCwd || len(o.Models) != 0 || o.Tokens != (Tokens{}) {
		t.Fatalf("listed %+v (found %v)", o, ok)
	}
}

// Pi, omp and the others carry each other's sessions round (Pi to Claude
// Code, Codex or Grok Build, on to omp and back to Pi): the user's words,
// the shell commands and their output, and the image arrive.
func TestCarryPiOmpRound(t *testing.T) {
	carrySetup(t)
	path := piSetup(t)
	ompSetup(t)
	b := []byte(sum(t, path))
	os.WriteFile(path, b[:strings.Index(string(b), `{"type":"compaction"`)], 0o644)
	Reset()
	pi, _ := Find("pi", carryPi)
	want, _ := piCarryItems(pi.Path)
	want = pairCarry(want)
	// OpenCode imports what it's handed (its own tests read it back)
	var export string
	old := importOpenCode
	t.Cleanup(func() { importOpenCode = old })
	importOpenCode = func(cwd, file string) (string, error) {
		b, err := os.ReadFile(file)
		export = string(b)
		var e struct {
			Info struct{ ID string } `json:"info"`
		}
		json.Unmarshal(b, &e)
		return e.Info.ID, err
	}
	if _, err := CarryOver(pi, "opencode"); err != nil {
		t.Fatalf("pi to opencode: %v", err)
	}
	for _, w := range []string{"NOTOOL what colour is this", "echo hello-from-tool", "from-user-bang", strings.TrimPrefix(carryRed, "data:image/png;base64,")} {
		if !strings.Contains(export, w) {
			t.Fatalf("OpenCode's export has no %q", w)
		}
	}
	for _, to := range []string{"claude", "codex", "grok"} {
		r, err := CarryOver(pi, to)
		if err != nil {
			t.Fatalf("pi to %s: %v", to, err)
		}
		Reset()
		mid, ok := Find(to, r.ID)
		if !ok {
			t.Fatalf("%s's not found", to)
		}
		// and on into omp, then Pi
		o, err := CarryOver(mid, "omp")
		if err != nil {
			t.Fatalf("%s to omp: %v", to, err)
		}
		Reset()
		os2, ok := Find("omp", o.ID)
		if !ok {
			t.Fatalf("omp's from %s not found", to)
		}
		p, err := CarryOver(os2, "pi")
		if err != nil {
			t.Fatalf("omp to pi: %v", err)
		}
		got, _ := piCarryItems(p.Path)
		got = pairCarry(got)
		var wu, gu []string
		for _, it := range want {
			if it.Kind == "user" {
				wu = append(wu, it.Text)
			}
		}
		img := 0
		shells := 0
		for _, it := range got {
			if it.Kind == "user" {
				gu = append(gu, it.Text)
				img += len(it.Images)
			}
			if it.Shell != "" && strings.HasSuffix(it.Shell, "echo hello-from-tool") && strings.Contains(it.Result, "hello-from-tool") {
				shells++
			}
		}
		if strings.Join(gu, "|") != strings.Join(wu, "|") || img != 1 || shells != 3 {
			t.Fatalf("via %s: users %q (want %q), %d images, %d shells", to, gu, wu, img, shells)
		}
	}
}

// omp's title line is 256 bytes whatever the title, cut at a character.
func TestOmpTitleSlot(t *testing.T) {
	for _, title := range []string{"", "short", strings.Repeat("é", 300), strings.Repeat(`"\`, 200), "a b"} {
		b, err := ompTitleSlot(title, "2026-12-01T00:00:00.000Z")
		if err != nil || len(b)+1 != 256 {
			t.Fatalf("%q: %d bytes, %v", title, len(b)+1, err)
		}
		var l struct{ Type, Title, Pad string }
		if err := json.Unmarshal(b, &l); err != nil || l.Type != "title" || !strings.HasPrefix(title, l.Title) || strings.Trim(l.Pad, " ") != "" {
			t.Fatalf("%q: %s %v", title, b, err)
		}
	}
}

// omp names a folder in the home or temp folder by its path there.
func TestOmpFolderName(t *testing.T) {
	home := filepath.Join(string(filepath.Separator), "no-such-home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if got := ompFolderName(filepath.Join(home, "a", "b")); got != "-a-b" {
		t.Fatalf("home: %s", got)
	}
	if got := ompFolderName(home); got != "-" {
		t.Fatalf("home itself: %s", got)
	}
	tmp, _ := filepath.EvalSymlinks(os.TempDir())
	if got := ompFolderName(filepath.Join(tmp, "x", "y")); got != "-tmp-x-y" {
		t.Fatalf("temp: %s", got)
	}
	if got := ompFolderName(tmp); got != "-tmp" {
		t.Fatalf("temp itself: %s", got)
	}
	if got := ompFolderName("/srv/p:q"); got != "--srv-p-q--" {
		t.Fatalf("elsewhere: %s", got)
	}
}
