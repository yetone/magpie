package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// A plugin's tool hook (testdata/tools): the host lists its tools, with
// zod arguments read as JSON Schema and a JSON Schema kept as it is, and
// leaves out a name an MCP client can't take and a tool with no execute.
// A tool runs with its arguments parsed as zod would (a default filled
// in, a wrong one refused), its answer as text, an image it gives kept
// as an MCP content part, its error said, and one that runs past its time
// is ended, as is one whose caller gives up. Which plugins give tools is noted for
// the Plugin tools plugin, and counted only while they are on.
func TestPluginTools(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/tools")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	pts, err := Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(pts) != 1 || pts[0].Spec != abs {
		t.Fatalf("tools = %+v", pts)
	}
	by := map[string]Tool{}
	var names []string
	for _, x := range pts[0].Tools {
		by[x.Name] = x
		names = append(names, x.Name)
	}
	if strings.Join(names, " ") != "shout add sleep fail look snap wait ended" {
		t.Fatalf("tool names = %v", names)
	}
	if by["shout"].Description != "Says the text back in capitals." {
		t.Errorf("shout's description = %q", by["shout"].Description)
	}
	var shout map[string]any
	json.Unmarshal(by["shout"].Schema, &shout)
	want := `{"properties":{"style":{"enum":["plain","bang"],"type":"string"},"text":{"description":"What to say","type":"string"},"times":{"default":1,"description":"How many times","type":"number"}},"required":["text"],"type":"object"}`
	if got := jsonOf(shout); got != want {
		t.Errorf("shout's schema\n got %s\nwant %s", got, want)
	}
	if got := string(by["add"].Schema); !strings.Contains(got, `"required":["xs"]`) || !strings.Contains(got, `"items":{"type":"number"}`) {
		t.Errorf("add's JSON Schema not kept: %s", got)
	}

	run := func(name, args string) (string, error) {
		a, err := RunTool(ctx, abs, name, json.RawMessage(args), "claude")
		if len(a.Content) > 0 {
			t.Errorf("%s gave content parts: %s", name, a.Content)
		}
		return a.Text, err
	}
	if got, err := run("shout", `{"text":"hi","style":"bang"}`); err != nil || got != "HI! (for claude)" {
		t.Errorf("shout = %q, %v", got, err)
	}
	if got, err := run("shout", `{"text":"hi","times":2}`); err != nil || got != "HI HI (for claude)" {
		t.Errorf("shout twice = %q, %v", got, err)
	}
	if _, err := run("shout", `{"times":2}`); err == nil || !strings.Contains(err.Error(), "text: expected string") {
		t.Errorf("shout with no text: %v", err)
	}
	if got, err := run("add", `{"xs":[1,2,3.5]}`); err != nil || got != `{"sum":6.5}` {
		t.Errorf("add = %q, %v", got, err)
	}
	if _, err := run("fail", `{}`); err == nil || !strings.Contains(err.Error(), "it broke") {
		t.Errorf("fail: %v", err)
	}
	if _, err := run("noexec", `{}`); err == nil {
		t.Error("a tool with no execute ran")
	}
	// an image: an MCP result's content as it is, its text the output;
	// OpenCode's attachments, an image's data: URL a part, a file: URL not
	for name, want := range map[string]string{
		"look": `[{"type":"text","text":"a dot"},{"type":"image","data":"iVBORw0KGgo=","mimeType":"image/png"}] a dot`,
		"snap": `[{"type":"text","text":"snapped"},{"type":"image","data":"/9j/4AAQ","mimeType":"image/jpeg"}] snapped`,
	} {
		a, err := RunTool(ctx, abs, name, nil, "claude")
		if got := jsonOf(a.Content) + " " + a.Text; err != nil || got != want {
			t.Errorf("%s = %s, %v\nwant %s", name, got, err, want)
		}
	}
	// the caller gives up: the tool's ctx.abort tells it
	wctx, wcancel := context.WithTimeout(ctx, 300*time.Millisecond)
	if _, err := RunTool(wctx, abs, "wait", nil, "claude"); err == nil {
		t.Error("wait answered with its caller gone")
	}
	wcancel()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := run("ended", `{}`)
		if err == nil && got == "told" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("wait after its caller gave up: %q, %v", got, err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	old := ToolTimeout
	ToolTimeout = 300 * time.Millisecond
	t0 := time.Now()
	_, err = run("sleep", `{"ms":30000}`)
	ToolTimeout = old
	// the host answers at 300ms; Go's own backstop (ToolTimeout+5s) only
	// at 5.3s, so 4s leaves room on both sides and tells the two apart
	if err == nil || !strings.Contains(err.Error(), "sleep took longer than 300ms") || time.Since(t0) > 4*time.Second {
		t.Errorf("a tool past its time: %v after %s", err, time.Since(t0))
	}
	if got, err := run("shout", `{"text":"still"}`); err != nil || !strings.HasPrefix(got, "STILL") {
		t.Errorf("the host after a tool ran out of time: %q, %v", got, err)
	}

	// noted, and counted while on
	b, err := os.ReadFile(toolsPath())
	if err != nil || !strings.Contains(string(b), `"shout"`) {
		t.Fatalf("noted: %s, %v", b, err)
	}
	if n, err := ToolsOn(); n != 1 || err != nil {
		t.Errorf("ToolsOn = %d, %v", n, err)
	}
	if err := SetOff(abs, true); err != nil {
		t.Fatal(err)
	}
	if n, err := ToolsOn(); n != 0 || err != nil {
		t.Errorf("ToolsOn with the plugin off = %d, %v", n, err)
	}
	if got := ToolNames()[abs]; strings.Join(got, " ") != "add ended fail look shout sleep snap wait" {
		t.Errorf("ToolNames = %v", got)
	}
	// a note that can't be read is not known
	if err := os.WriteFile(toolsPath(), []byte("{half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ToolsOn(); err == nil {
		t.Error("a corrupt note counted as no tools")
	}
}

// The library's sync after a host noted its tools writes agents' settings
// in HOME: Settle waits for it, so a test's folder isn't written in while
// it goes (#7611, "directory not empty" at TempDir's cleanup).
func TestSettleWaitsForToolsNoted(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	late := filepath.Join(dir, "synced")
	was := ToolsNoted
	t.Cleanup(func() { ToolsNoted = was })
	ToolsNoted = func() {
		time.Sleep(500 * time.Millisecond)
		os.WriteFile(late, []byte("x"), 0o644)
	}
	noteTools([]Loaded{{Spec: "/p/tools", Tools: []Tool{{Name: "shout"}}}})
	if _, err := os.Stat(toolsPath()); err != nil {
		t.Fatalf("the tools weren't noted, so ToolsNoted never ran: %v", err)
	}
	Settle()
	if _, err := os.Stat(late); err != nil {
		t.Fatalf("Settle returned before the sync ToolsNoted started was done: %v", err)
	}
}

// A plugin that asks for skills:read (testdata/skills-reader) has its
// tools told the Library skills the calling agent is given: ctx.skills,
// each one's name, description, source and manual, with no path to its
// file, and ctx.readSkill(name), that skill's SKILL.md, refused for a
// name not listed. A library that can't be read is said, never no
// skills. One called for a caller given no skill (WithoutSkills) is told
// that instead. A plugin that didn't ask (testdata/skills-unasked) is
// told nothing, and its calls never read the library.
func TestToolsReadSkills(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	reader, _ := filepath.Abs("testdata/skills-reader")
	unasked, _ := filepath.Abs("testdata/skills-unasked")
	for _, p := range []string{reader, unasked} {
		if _, err := Add(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	md := filepath.Join(dir, "pdf", "SKILL.md")
	other := filepath.Join(dir, "secret.txt")
	os.MkdirAll(filepath.Dir(md), 0o755)
	os.WriteFile(md, []byte("---\nname: pdf\ndescription: Read PDFs\n---\n\n# pdf\n"), 0o644)
	os.WriteFile(other, []byte("not a skill"), 0o644)

	var asked []string
	var fail error
	was := ToolSkills
	t.Cleanup(func() { ToolSkills = was })
	ToolSkills = func(agent string) ([]ToolSkill, error) {
		asked = append(asked, agent)
		if fail != nil {
			return nil, fail
		}
		return []ToolSkill{{Name: "pdf", Description: "Read PDFs", Source: "https://github.com/o/r/tree/HEAD/skills/pdf", File: md}}, nil
	}

	got, err := RunTool(ctx, reader, "list", nil, "claude")
	want := `{"agent":"claude","skills":[{"name":"pdf","description":"Read PDFs","source":"https://github.com/o/r/tree/HEAD/skills/pdf","manual":false}],"error":""}`
	if err != nil || got.Text != want {
		t.Fatalf("list = %s, %v\nwant %s", got.Text, err, want)
	}
	if got, err := RunTool(ctx, reader, "read", json.RawMessage(`{"name":"pdf"}`), "claude"); err != nil || !strings.Contains(got.Text, "description: Read PDFs") {
		t.Errorf("read pdf = %q, %v", got.Text, err)
	}
	for _, name := range []string{"secret", "../secret.txt", other} {
		args, _ := json.Marshal(map[string]string{"name": name})
		if got, err := RunTool(ctx, reader, "read", args, "claude"); err == nil || !strings.Contains(err.Error(), "no skill") {
			t.Errorf("read %q = %q, %v", name, got.Text, err)
		}
	}
	if strings.Join(asked, " ") != "claude claude claude claude claude" {
		t.Errorf("the library was asked for %q", asked)
	}

	fail = errors.New("library.json: unexpected end of JSON input")
	got, err = RunTool(ctx, reader, "list", nil, "codex")
	if err != nil || got.Text != `{"agent":"codex","skills":null,"error":"library.json: unexpected end of JSON input"}` {
		t.Errorf("list with the library unread = %s, %v", got.Text, err)
	}
	if _, err := RunTool(ctx, reader, "read", json.RawMessage(`{"name":"pdf"}`), "codex"); err == nil || !strings.Contains(err.Error(), "unexpected end") {
		t.Errorf("read with the library unread: %v", err)
	}
	fail = nil

	// a caller the gateway gives no skill itself (WithoutSkills): told so,
	// and the library isn't read for it
	asked = nil
	held := WithoutSkills(ctx, "this key is given no skill")
	if got, err := RunTool(held, reader, "list", nil, "claude"); err != nil || got.Text != `{"agent":"claude","skills":null,"error":"this key is given no skill"}` {
		t.Errorf("list for a caller given no skill = %s, %v", got.Text, err)
	}
	if got, err := RunTool(held, reader, "read", json.RawMessage(`{"name":"pdf"}`), "claude"); err == nil || !strings.Contains(err.Error(), "given no skill") {
		t.Errorf("read for a caller given no skill = %q, %v", got.Text, err)
	}
	if len(asked) != 0 {
		t.Errorf("the library was read for a caller given no skill: %q", asked)
	}

	asked = nil
	if got, err := RunTool(ctx, unasked, "peek", nil, "claude"); err != nil || got.Text != `{"skills":true,"read":"undefined"}` {
		t.Errorf("peek = %s, %v", got.Text, err)
	}
	if len(asked) != 0 {
		t.Errorf("a plugin that didn't ask had the library read for %q", asked)
	}
}
