package sessions

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The fixtures are real sessions of one folder, made in a sandbox home
// against a fake endpoint: Grok Build 1.0.67 running run_terminal_command
// and read_file, with pasted images (two dropped by Grok Build as too
// small, so in its updates only), and OpenCode 2.3.2's session_message
// rows of a session running shell, a read that failed on its arguments, a
// read that worked, and a pasted image. Only Grok Build's system line is
// taken out of its chat history; its own context lines stay.
const (
	carryGrok   = "01a23232-dbee-7501-aed3-989e897c0f4e"
	carryGrokWd = "/Volumes/ERAZER PSSD P800 2TB Media/dev/wt/magpie-continue-opencode-grok-scratch/work"
	carryOC     = "ses_dcdcc590effeKu5CWf3gLQBEW3"
	carryRed    = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAACAAAAAgCAIAAAD8GO2jAAAAKElEQVR4nO3NsQ0AAAzCMP5/un0CNkuZ41wybXsHAAAAAAAAAAAAxR4yw/wuPL6QkAAAAABJRU5ErkJggg=="
)

// grokSetup puts the Grok Build fixture where Grok Build keeps it, in the
// sandbox home carrySetup made, and says its folder.
func grokSetup(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(GrokDir(), "sessions", grokFolder(carryGrokWd), carryGrok)
	os.MkdirAll(dir, 0o755)
	for _, n := range []string{"chat_history.jsonl", "updates.jsonl", "summary.json"} {
		b, err := os.ReadFile(filepath.Join("testdata/carry/grok-tools", n))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	Reset()
	return dir
}

// ocSetup puts the OpenCode fixture's rows in an OpenCode 2 database where
// OpenCode keeps it.
func ocSetup(t *testing.T) {
	t.Helper()
	os.MkdirAll(filepath.Dir(openCodeDB()), 0o755)
	db := ocMakeV2(t, openCodeDB())
	if _, err := db.Exec(`INSERT INTO session_v2 (id, project_id, slug, directory, title, version, model, time_created, time_updated) VALUES (?, '51843a99342b6a2af51f02f6cbd903232b809f12', 'shiny-squid', ?, 'Fake title', '2.3.2', '{"id":"fake-model","providerID":"fake"}', 1796138575678, 1796138600120)`, carryOC, carryGrokWd); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("testdata/carry/opencode-v2.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var r struct {
			ID, Type, Data string
			Seq            int
			Created        int64 `json:"time_created"`
			Changed        int64 `json:"time_updated"`
		}
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO session_message VALUES (?, ?, ?, ?, ?, ?, ?)", r.ID, carryOC, r.Type, r.Seq, r.Created, r.Changed, r.Data); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	Reset()
}

func itemKinds(items []carryItem) string {
	var k []string
	for _, it := range items {
		k = append(k, it.Kind)
	}
	return strings.Join(k, ",")
}

// A Grok Build session is read as what its model is sent again: the
// prompts out of their <user_query>, Grok Build's own context left behind,
// an image it dropped left behind with it, run_terminal_command as a shell
// command with its output, read_file as a call with its result.
func TestCarryGrokRead(t *testing.T) {
	carrySetup(t)
	grokSetup(t)
	s, ok := Find("grok", carryGrok)
	if !ok {
		t.Fatal("grok session not found")
	}
	want := []Carry{{Agent: "claude", Convert: true}, {Agent: "codex", Convert: true}, {Agent: "opencode", Convert: true}}
	if len(s.Carry) != len(want) || s.Carry[0] != want[0] || s.Carry[1] != want[1] || s.Carry[2] != want[2] {
		t.Fatalf("carry %+v", s.Carry)
	}
	items, err := grokCarryItems(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	items = pairCarry(items)
	if got := itemKinds(items); got != "user,call,assistant,user,call,assistant,user,assistant,user,assistant,user,assistant,user,assistant" {
		t.Fatalf("kinds %s: %+v", got, items)
	}
	var users []string
	for _, it := range items {
		if it.Kind == "user" {
			users = append(users, it.Text)
			if strings.Contains(it.Text, "<") {
				t.Fatalf("Grok Build's own words carried: %q", it.Text)
			}
		}
	}
	if strings.Join(users, "|") != "Please run a command|Now READFILE notes please|NOTOOL what is in this image?|NOTOOL and this red one?|NOTOOL a bigger red one|NOTOOL the 32px red one" {
		t.Fatalf("users %q", users)
	}
	if last := items[12]; len(last.Images) != 1 || last.Images[0] != carryRed {
		t.Fatalf("image %+v", last)
	}
	for i, it := range items[:12] {
		if len(it.Images) != 0 {
			t.Fatalf("item %d: an image Grok Build dropped was carried", i)
		}
	}
	if sh := items[1]; sh.Shell != "echo hello-from-tool" || !sh.Done || sh.Result != "exit: 0\nhello-from-tool\n" {
		t.Fatalf("shell %+v", sh)
	}
	if rd := items[4]; rd.Name != "read_file" || rd.Shell != "" || !strings.Contains(rd.Input, "notes.txt") || rd.Result != "1→line one of notes\n" {
		t.Fatalf("read %+v", rd)
	}
}

// A Grok Build session carried on in Codex and in Claude Code: the shell
// command as each one's own, the image as each one's own, and the Grok
// Build session as it was.
func TestCarryGrokToCodexAndClaude(t *testing.T) {
	carrySetup(t)
	dir := grokSetup(t)
	before := sum(t, filepath.Join(dir, "chat_history.jsonl")) + sum(t, filepath.Join(dir, "updates.jsonl"))
	s, _ := Find("grok", carryGrok)
	r, err := CarryOver(s, "codex")
	if err != nil {
		t.Fatal(err)
	}
	raw := sum(t, r.Path)
	for _, want := range []string{`"name":"exec_command"`, `echo hello-from-tool`, `exit: 0\nhello-from-tool\n`, `"input_image"`, `[read_file]`, `NOTOOL the 32px red one`} {
		if !strings.Contains(raw, want) {
			t.Fatalf("%s not in the rollout", want)
		}
	}
	back, err := codexCarryItems(r.Path)
	if err != nil || itemKinds(pairCarry(back)) != "user,call,assistant,user,assistant,assistant,user,assistant,user,assistant,user,assistant,user,assistant" {
		t.Fatalf("codex read back %s %v", itemKinds(back), err)
	}
	c, err := CarryOver(s, "claude")
	if err != nil {
		t.Fatal(err)
	}
	cl, err := claudeCarryItems(c.Path)
	if err != nil {
		t.Fatal(err)
	}
	cl = pairCarry(cl)
	var bash *carryItem
	var img bool
	for i, it := range cl {
		if it.Kind == "call" && it.Name == "Bash" {
			bash = &cl[i]
		}
		img = img || (len(it.Images) == 1 && it.Images[0] == carryRed)
	}
	if bash == nil || bash.Shell != "echo hello-from-tool" || bash.Result != "exit: 0\nhello-from-tool\n" || !img {
		t.Fatalf("claude read back %+v", cl)
	}
	if sum(t, filepath.Join(dir, "chat_history.jsonl"))+sum(t, filepath.Join(dir, "updates.jsonl")) != before {
		t.Fatal("the source was changed")
	}
}

// A Claude Code session carried on in Grok Build: a session folder as
// Grok Build names it, with the summary `grok --resume` needs, its chat
// history what Grok Build resumes from, the Bash call as its
// run_terminal_command with the output, and listed by magpie as Grok
// Build's with nothing counted as spent.
func TestCarryClaudeToGrok(t *testing.T) {
	src, _ := carrySetup(t)
	before := sum(t, src)
	s, ok := Find("claude", carryClaude)
	if !ok {
		t.Fatal("claude session not found")
	}
	r, err := CarryOver(s, "grok")
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(GrokDir(), "sessions", grokFolder(carryCwd), r.ID)
	if r.Agent != "grok" || r.Path != filepath.Join(folder, "updates.jsonl") || !strings.Contains(r.Command, "grok") || !strings.Contains(r.Command, r.ID) {
		t.Fatalf("result %+v", r)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(r.ID) {
		t.Fatalf("id %s isn't a uuid v7", r.ID)
	}
	if sum(t, src) != before {
		t.Fatal("the source was changed")
	}
	var summary map[string]any
	if err := json.Unmarshal([]byte(sum(t, filepath.Join(folder, "summary.json"))), &summary); err != nil {
		t.Fatal(err)
	}
	info, _ := summary["info"].(map[string]any)
	if info["id"] != r.ID || info["cwd"] != carryCwd || summary["current_model_id"] != "default" || summary["chat_format_version"] != 1.0 {
		t.Fatalf("summary %v", summary)
	}
	chat := readLines(t, filepath.Join(folder, "chat_history.jsonl"))
	var call, result map[string]any
	for _, l := range chat {
		if l["type"] == "system" {
			t.Fatal("a system line written")
		}
		if tc, ok := l["tool_calls"].([]any); ok && call == nil {
			call = tc[0].(map[string]any)
		}
		if l["type"] == "tool_result" && result == nil {
			result = l
		}
	}
	var args struct{ Command, Description string }
	if call == nil || call["name"] != "run_terminal_command" || json.Unmarshal([]byte(call["arguments"].(string)), &args) != nil ||
		args.Command != "wc -l calc.py" || args.Description == "" || result["tool_call_id"] != call["id"] || result["content"] != "       6 calc.py" {
		t.Fatalf("call %v result %v", call, result)
	}
	if u := chat[0]; u["type"] != "user" || u["prompt_index"] != 0.0 {
		t.Fatalf("first line %v", u)
	}
	raw := sum(t, r.Path)
	if strings.Contains(raw, "turn_completed") || strings.Contains(raw, "thinking") {
		t.Fatal("a turn or thinking written")
	}
	// read back as Grok Build's, the same conversation
	back, err := grokCarryItems(r.Path)
	if err != nil {
		t.Fatal(err)
	}
	// Write, Read and Edit are said, not called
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
	// magpie lists it as Grok Build's
	Reset()
	g, ok := Find("grok", r.ID)
	if !ok || g.Cwd != carryCwd || len(g.Models) != 0 || g.Tokens != (Tokens{}) {
		t.Fatalf("listed %+v (found %v)", g, ok)
	}
	again, err := CarryOver(s, "grok")
	if err != nil || again != r {
		t.Fatalf("again %+v %v, want %+v", again, err, r)
	}
}

// The model a carried Grok Build session names is the one Grok Build last
// went on with, else its configured default, else its own default.
func TestGrokCarryModel(t *testing.T) {
	dir := t.TempDir()
	if m := grokModel(dir); m != "default" {
		t.Fatalf("no config: %s", m)
	}
	os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[models]\ndefault = \"fake/fake-model\"\n\n[model.\"fake/fake-model\"]\nmodel = \"fake-model\"\n"), 0o644)
	if m := grokModel(dir); m != "fake/fake-model" {
		t.Fatalf("config: %s", m)
	}
	for i, m := range []string{"grok-4.3-older", "grok-build"} {
		p := filepath.Join(dir, "sessions", "%2Fw", "s"+string(rune('a'+i)), "summary.json")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(`{"current_model_id":"`+m+`"}`), 0o644)
		at := time.Now().Add(time.Duration(i-2) * time.Hour)
		os.Chtimes(p, at, at)
	}
	if m := grokModel(dir); m != "grok-build" {
		t.Fatalf("sessions: %s", m)
	}
	if f := grokFolder("/Volumes/x y/a:b@c+d~e(f)&g=h,i'j#k%l!m"); f != "%2FVolumes%2Fx%20y%2Fa%3Ab%40c%2Bd~e%28f%29%26g%3Dh%2Ci%27j%23k%25l%21m" {
		t.Fatalf("folder %s", f)
	}
}

// An OpenCode 2 session is read in its rows' order: the prompts with the
// pasted image, the shell call with its output, a read that failed as a
// call whose result is the error, a read that worked with its output.
func TestCarryOpenCodeRead(t *testing.T) {
	carrySetup(t)
	ocSetup(t)
	s, ok := Find("opencode", carryOC)
	if !ok {
		t.Fatal("opencode session not found")
	}
	want := []Carry{{Agent: "claude", Convert: true}, {Agent: "codex", Convert: true}, {Agent: "grok", Convert: true}}
	if len(s.Carry) != len(want) || s.Carry[0] != want[0] || s.Carry[1] != want[1] || s.Carry[2] != want[2] {
		t.Fatalf("carry %+v", s.Carry)
	}
	items, err := openCodeCarryItems(s)
	if err != nil {
		t.Fatal(err)
	}
	items = pairCarry(items)
	if got := itemKinds(items); got != "user,call,assistant,user,call,assistant,user,assistant,user,call,assistant" {
		t.Fatalf("kinds %s: %+v", got, items)
	}
	if sh := items[1]; sh.Shell != "echo hello-from-tool" || sh.Result != "hello-from-tool\n" || sh.IsError {
		t.Fatalf("shell %+v", sh)
	}
	if rd := items[4]; rd.Name != "read" || !rd.IsError || !strings.HasPrefix(rd.Result, `Invalid arguments for tool "read"`) {
		t.Fatalf("failed read %+v", rd)
	}
	if u := items[6]; u.Text != "NOTOOL what is this image" || len(u.Images) != 1 || u.Images[0] != carryRed {
		t.Fatalf("image %+v", u)
	}
	if rd := items[9]; rd.IsError || !strings.HasSuffix(rd.Result, "1: line one of notes") {
		t.Fatalf("read %+v", rd)
	}
}

// An OpenCode session carried on in Grok Build, Codex and Claude Code,
// asked twice: the same session each time, though its path is its
// database's and #<id>.
func TestCarryOpenCodeOut(t *testing.T) {
	carrySetup(t)
	ocSetup(t)
	s, _ := Find("opencode", carryOC)
	g, err := CarryOver(s, "grok")
	if err != nil {
		t.Fatal(err)
	}
	back, err := grokCarryItems(g.Path)
	if err != nil {
		t.Fatal(err)
	}
	back = pairCarry(back)
	if itemKinds(back) != "user,call,assistant,user,assistant,assistant,user,assistant,user,assistant,assistant" {
		t.Fatalf("grok read back %s", itemKinds(back))
	}
	if back[1].Shell != "echo hello-from-tool" || back[1].Result != "hello-from-tool\n" || len(back[6].Images) != 1 || back[6].Images[0] != carryRed ||
		!strings.Contains(back[4].Text, "[read]") || !strings.Contains(back[4].Text, "[error]") {
		t.Fatalf("grok read back %+v", back)
	}
	again, err := CarryOver(s, "grok")
	if err != nil || again != g {
		t.Fatalf("again %+v %v, want %+v", again, err, g)
	}
	for _, to := range []string{"codex", "claude"} {
		if _, err := CarryOver(s, to); err != nil {
			t.Fatalf("%s: %v", to, err)
		}
	}
}

// A session carried on in OpenCode is handed to OpenCode's importer in the
// form its export makes: ids as OpenCode mints them, the session's newest
// first and its messages in order, the shell call as OpenCode's shell
// tool, a failed one as its error, the image as an inline file, no tokens
// or cost, and the folder the session was in.
func TestCarryToOpenCode(t *testing.T) {
	carrySetup(t)
	grokSetup(t)
	var export []byte
	var folder string
	old := importOpenCode
	t.Cleanup(func() { importOpenCode = old })
	importOpenCode = func(cwd, file string) (string, error) {
		folder = cwd
		b, err := os.ReadFile(file)
		export = b
		var e struct {
			Info struct{ ID string } `json:"info"`
		}
		json.Unmarshal(b, &e)
		return e.Info.ID, err
	}
	s, _ := Find("grok", carryGrok)
	r, err := CarryOver(s, "opencode")
	if err != nil {
		t.Fatal(err)
	}
	if folder != carryGrokWd || r.Agent != "opencode" || r.Path != openCodeDB()+"#"+r.ID || !strings.Contains(r.Command, r.ID) {
		t.Fatalf("result %+v in %s", r, folder)
	}
	var e struct {
		Info struct {
			ID       string
			Title    string
			Cost     float64
			Tokens   struct{ Input, Output int }
			Location struct{ Directory string }
		}
		Messages []struct {
			ID    string
			Type  string
			Text  string
			Files []struct{ Data, Mime string }
			Model struct {
				ID         string
				ProviderID string `json:"providerID"`
			}
			Content []struct {
				Type, Name, Text string
				State            struct {
					Status  string
					Input   struct{ Command, Workdir string }
					Content []struct{ Text string }
				}
			}
		}
	}
	if err := json.Unmarshal(export, &e); err != nil {
		t.Fatal(err)
	}
	ocID := regexp.MustCompile(`^(ses|msg)_[0-9a-f]{12}[0-9A-Za-z]{14}$`)
	if !ocID.MatchString(e.Info.ID) || e.Info.ID != r.ID || e.Info.Title != "Fake title" || e.Info.Cost != 0 || e.Info.Tokens.Input != 0 || e.Info.Location.Directory != carryGrokWd {
		t.Fatalf("info %+v", e.Info)
	}
	prev := ""
	var shell, img bool
	for _, m := range e.Messages {
		if !ocID.MatchString(m.ID) || m.ID <= prev {
			t.Fatalf("message id %s after %s", m.ID, prev)
		}
		prev = m.ID
		if m.Type == "assistant" && (m.Model.ProviderID != "grok" || m.Model.ID == "") {
			t.Fatalf("model %+v", m.Model)
		}
		for _, f := range m.Files {
			img = img || ("data:"+f.Mime+";base64,"+f.Data == carryRed)
		}
		for _, c := range m.Content {
			if c.Type == "tool" {
				shell = c.Name == "shell" && c.State.Status == "completed" && c.State.Input.Command == "echo hello-from-tool" &&
					c.State.Input.Workdir == carryGrokWd && c.State.Content[0].Text == "exit: 0\nhello-from-tool\n"
			}
		}
	}
	if !shell || !img || e.Messages[0].Type != "user" || e.Messages[0].Text != "Please run a command" {
		t.Fatalf("messages %s", export)
	}
	// OpenCode's own ids for their time: its session ses_dcdcc590effe…
	// and message msg_23233a74b001… were minted at …575601 and …575691
	// (the count after the time is how many were minted in that ms)
	a, _ := openCodeExport("grok", "/w", "", []carryItem{{Kind: "user", Text: "a", Time: time.UnixMilli(1796138575691)}}, time.UnixMilli(1796138575601))
	var ea struct {
		Info     struct{ ID string }
		Messages []struct{ ID string }
	}
	json.Unmarshal(a, &ea)
	if len(ea.Messages) != 1 || !strings.HasPrefix(ea.Messages[0].ID, "msg_23233a74b") {
		t.Fatalf("message id %+v isn't OpenCode's for its time", ea.Messages)
	}
	b, _ := openCodeExport("grok", "/w", "", nil, time.UnixMilli(1796138575601))
	var eb struct{ Info struct{ ID string } }
	json.Unmarshal(b, &eb)
	if !strings.HasPrefix(eb.Info.ID, "ses_dcdcc590effe") {
		t.Fatalf("session id %s isn't OpenCode's for its time", eb.Info.ID)
	}
	// a failed shell call is OpenCode's tool error
	x, _ := openCodeExport("claude", "/w", "", []carryItem{{Kind: "call", Shell: "false", Done: true, IsError: true, Result: "exit 1"}}, time.Now())
	if !strings.Contains(string(x), `"state":{"status":"error","input":{"command":"false","workdir":"/w"},"error":{"type":"tool.execution","message":"exit 1"}}`) {
		t.Fatalf("error %s", x)
	}
}

// The importer's id is read through the colours it is printed in.
func TestOpenCodeImportedID(t *testing.T) {
	for _, out := range []string{
		"Imported session: ses_dcdcaa99bffejE6ARrYBkiEiY6\n",
		"\x1b[0mImported session: \x1b[1mses_dcdcaa99bffejE6ARrYBkiEiY6\x1b[0m\n",
	} {
		m := ocImported.FindSubmatch([]byte(out))
		if m == nil || string(m[1]) != "ses_dcdcaa99bffejE6ARrYBkiEiY6" {
			t.Fatalf("%q: %q", out, m)
		}
	}
}

// A Grok Build session cut off mid-line is read to its last whole line;
// one with nothing said, or no chat history, carries nothing.
func TestCarryGrokCutAndEmpty(t *testing.T) {
	carrySetup(t)
	dir := grokSetup(t)
	chat := filepath.Join(dir, "chat_history.jsonl")
	b := []byte(sum(t, chat))
	// the first prompt and half the call after it
	cut := strings.Index(string(b), `"name":"run_terminal_command"`)
	os.WriteFile(chat, b[:cut], 0o644)
	items, err := grokCarryItems(filepath.Join(dir, "updates.jsonl"))
	if err != nil || itemKinds(items) != "user" || items[0].Text != "Please run a command" {
		t.Fatalf("cut %s %v", itemKinds(items), err)
	}
	s, _ := Find("grok", carryGrok)
	if _, err := CarryOver(s, "codex"); err != nil {
		t.Fatalf("cut: %v", err)
	}
	carriedMu.Lock()
	carried = map[carryKey]CarryResult{}
	carriedMu.Unlock()
	os.WriteFile(chat, nil, 0o644)
	if _, err := CarryOver(s, "codex"); err == nil {
		t.Fatal("an empty session carried")
	}
	os.Remove(chat)
	if _, err := CarryOver(s, "claude"); err == nil {
		t.Fatal("a session with no chat history carried")
	}
}
