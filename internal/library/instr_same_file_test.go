package library

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// ggbr on Discord: the Instructions tab listed Antigravity and Antigravity
// CLI as two rows of the one ~/.gemini/config/GEMINI.md. Agents reading one
// file are one row, named for all of them; switching it on or off writes
// the file once, and the row is on while the file holds the part of any
// of them. The same for Claude Code and cc-haha's CLAUDE.md.
func TestOneInstructionsRowAFile(t *testing.T) {
	cases := []struct {
		name, file, row string
		ids             []string
		setup           func(t *testing.T, h string)
	}{
		{"antigravity", ".gemini/config/GEMINI.md", "Antigravity · Antigravity CLI", []string{"agy", "antigravity"}, func(t *testing.T, h string) {
			write(t, filepath.Join(h, ".gemini/antigravity-cli/settings.json"), "{}")
			write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
		}},
		{"cc-haha", ".claude/CLAUDE.md", "cc-haha · Claude Code", []string{"cc-haha", "claude"}, func(t *testing.T, h string) {
			write(t, filepath.Join(h, ".claude", "cc-haha", "providers.json"), `{"schemaVersion": 11, "activeId": null, "providers": []}`)
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := sandbox(t)
			c.setup(t, h)
			p := filepath.Join(h, c.file)
			for _, id := range c.ids {
				if tg := targetByID(id); tg == nil || tg.Instructions != p {
					t.Fatalf("%s: %+v", id, tg)
				}
			}
			rowsOf := func() []AgentInstructions {
				t.Helper()
				v, err := ReadInstructions()
				if err != nil {
					t.Fatal(err)
				}
				var out []AgentInstructions
				for _, a := range v.Agents {
					if a.Path == p {
						out = append(out, a)
					}
				}
				if len(out) != 1 {
					t.Fatalf("%d rows for %s: %+v", len(out), p, out)
				}
				r := out[0]
				if got := slices.Sorted(slices.Values(append([]string{r.Agent}, r.Same...))); !slices.Equal(got, c.ids) {
					t.Fatalf("row's agents %v, want %v", got, c.ids)
				}
				if r.Name != c.row {
					t.Fatalf("row named %q, want %q", r.Name, c.row)
				}
				return out
			}
			written := func(res *Result) int {
				n := 0
				for _, id := range res.Changed {
					if slices.Contains(c.ids, id) {
						n++
					}
				}
				return n
			}
			shared := "Use tabs."
			ok(t)(SaveInstructions(InstructionsChange{Shared: &shared}))
			r := rowsOf()[0]
			if r.On {
				t.Fatalf("on before the switch: %+v", r)
			}
			want := blockBegin + "\nUse tabs.\n" + blockEnd + "\n"
			// the page switches the row's agent on
			res := ok(t)(SaveInstructions(InstructionsChange{Agents: []string{r.Agent}}))
			if s := read(t, p); s != want {
				t.Fatalf("after the switch:\n%q", s)
			}
			if n := written(res); n != 1 {
				t.Errorf("switched on, the file was written %d times: %v", n, res.Changed)
			}
			if r := rowsOf()[0]; !r.On || r.Edited {
				t.Fatalf("row after the switch: %+v", r)
			}
			// both on, as a list saved while they were two rows has them:
			// still one row, its agent the one whose part the file holds
			ok(t)(SaveInstructions(InstructionsChange{Agents: c.ids}))
			r = rowsOf()[0]
			if o := savedLib(t).instrOwner(targetByID(r.Agent), Targets()); !r.On || r.Agent != o || r.Edited {
				t.Fatalf("both on: row %+v, owner %q", r, o)
			}
			if s := read(t, p); s != want {
				t.Fatalf("both on:\n%q", s)
			}
			// the page switches the row off: its agent goes, and the
			// others with it, as they aren't rows of their own
			res = ok(t)(SaveInstructions(InstructionsChange{Agents: []string{}}))
			if s := read(t, p); s != "" {
				t.Fatalf("switched off:\n%q", s)
			}
			if n := written(res); n != 1 {
				t.Errorf("switched off, the file was written %d times: %v", n, res.Changed)
			}
			if r := rowsOf()[0]; r.On {
				t.Fatalf("row after the switch off: %+v", r)
			}
		})
	}
}

// savedLib is the library as saved.
func savedLib(t *testing.T) *Library {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	lib, err := load()
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

// ggbr's own case: Antigravity and agy are on another computer syncing the
// library (a Mac, /Users/…), not on this one. Their one GEMINI.md there is
// one row here, and on Skills and MCP they are one chip.
func TestOneInstructionsRowAFileElsewhere(t *testing.T) {
	sandbox(t)
	cfg := "/Users/mo/.gemini/config"
	sh := func() *shape {
		return &shape{Instructions: cfg + "/GEMINI.md", MCP: cfg + "/mcp_config.json", Skills: cfg + "/skills"}
	}
	shared := &shape{Instructions: "/Users/mo/.config/goose/.goosehints", Skills: "/Users/mo/.agents/skills"}
	kimi := &shape{Instructions: "/Users/mo/.kimi/AGENTS.md", Skills: "/Users/mo/.agents/skills"}
	if err := SetElsewhere(nil, []Computer{{ID: "mac", Name: "Mo's Mac", At: time.Now(), Agents: []HereAgent{
		{ID: "agy", Name: "Antigravity CLI", Icon: "antigravity-color", Shape: sh()},
		{ID: "antigravity", Name: "Antigravity", Icon: "antigravity-color", Shape: sh()},
		{ID: "goose", Name: "Goose", Shape: shared},
		{ID: "kimi", Name: "Kimi Code", Shape: kimi},
	}}}); err != nil {
		t.Fatal(err)
	}
	v, err := ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	var rows []AgentInstructions
	for _, a := range v.Agents {
		if a.Path == cfg+"/GEMINI.md" {
			rows = append(rows, a)
		}
	}
	if len(rows) != 1 || rows[0].Name != "Antigravity · Antigravity CLI" || !slices.Equal(rows[0].Elsewhere, []string{"Mo's Mac"}) ||
		!slices.Equal(slices.Sorted(slices.Values(append([]string{rows[0].Agent}, rows[0].Same...))), []string{"agy", "antigravity"}) {
		t.Fatalf("rows: %+v", rows)
	}

	lv, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	twins := map[string][2][]string{}
	for _, a := range lv.Agents {
		twins[a.ID] = [2][]string{a.SameSkills, a.SameMCP}
	}
	if g := twins["agy"]; !slices.Equal(g[0], []string{"antigravity"}) || !slices.Equal(g[1], []string{"antigravity"}) {
		t.Errorf("agy's twins: %v", g)
	}
	if g := twins["antigravity"]; !slices.Equal(g[0], []string{"agy"}) || !slices.Equal(g[1], []string{"agy"}) {
		t.Errorf("antigravity's twins: %v", g)
	}
	// ~/.agents/skills, which many read, makes no twins
	if g := twins["goose"]; len(g[0]) != 0 || len(g[1]) != 0 {
		t.Errorf("goose's twins: %v", g)
	}
}

// ggbr's case on Skills (v0.1.58xx): Antigravity is on this computer, and
// the Mac syncing the library has Antigravity and agy, both reading its
// ~/.gemini/config. The Mac's Antigravity is listed as this computer's,
// so the Mac's agy was listed as an agent of its own, a second
// Antigravity icon on every Skills row; yet the Mac gives agy whatever
// Antigravity has. The two are twins here: one chip, one Instructions row.
func TestTwinOnAnotherComputerOfOneHere(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
	if targetByID("agy") != nil {
		t.Skip("agy is found here")
	}
	cfg := "/Users/mo/.gemini/config"
	sh := func() *shape {
		return &shape{Instructions: cfg + "/GEMINI.md", MCP: cfg + "/mcp_config.json", Skills: cfg + "/skills"}
	}
	if err := SetElsewhere(nil, []Computer{{ID: "mac", Name: "Mo's Mac", At: time.Now(), Agents: []HereAgent{
		{ID: "agy", Name: "Antigravity CLI", Icon: "antigravity-color", Shape: sh()},
		{ID: "antigravity", Name: "Antigravity", Icon: "antigravity-color", Shape: sh()},
		{ID: "goose", Name: "Goose", Shape: &shape{Skills: "/Users/mo/.agents/skills"}},
		{ID: "kimi", Name: "Kimi Code", Shape: &shape{Skills: "/Users/mo/.agents/skills"}},
	}}}); err != nil {
		t.Fatal(err)
	}
	lv, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	twins := map[string][2][]string{}
	for _, a := range lv.Agents {
		twins[a.ID] = [2][]string{a.SameSkills, a.SameMCP}
	}
	if g := twins["agy"]; !slices.Equal(g[0], []string{"antigravity"}) || !slices.Equal(g[1], []string{"antigravity"}) {
		t.Errorf("the Mac's agy's twins: %v", g)
	}
	if g := twins["antigravity"]; !slices.Equal(g[0], []string{"agy"}) || !slices.Equal(g[1], []string{"agy"}) {
		t.Errorf("this computer's Antigravity's twins: %v", g)
	}
	// ~/.agents/skills, which many read, makes no twins
	if g := twins["goose"]; len(g[0]) != 0 || len(g[1]) != 0 {
		t.Errorf("goose's twins: %v", g)
	}

	v, err := ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	var rows []AgentInstructions
	for _, a := range v.Agents {
		if a.Agent == "agy" || a.Agent == "antigravity" || slices.Contains(a.Same, "agy") {
			rows = append(rows, a)
		}
	}
	if len(rows) != 1 || rows[0].Agent != "antigravity" || !slices.Equal(rows[0].Same, []string{"agy"}) || rows[0].Name != "Antigravity · Antigravity CLI" ||
		rows[0].Path != filepath.Join(h, ".gemini/config/GEMINI.md") {
		t.Fatalf("Antigravity's instructions rows: %+v", rows)
	}
}

// With the Mac's agy reading a folder of its own there, it is no twin of
// the Antigravity here.
func TestNoTwinOnAnotherComputerReadingItsOwn(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
	if targetByID("agy") != nil {
		t.Skip("agy is found here")
	}
	if err := SetElsewhere(nil, []Computer{{ID: "mac", Name: "Mo's Mac", At: time.Now(), Agents: []HereAgent{
		{ID: "agy", Name: "Antigravity CLI", Icon: "antigravity-color", Shape: &shape{Instructions: "/Users/mo/.agy/GEMINI.md", MCP: "/Users/mo/.agy/mcp.json", Skills: "/Users/mo/.agy/skills"}},
		{ID: "antigravity", Name: "Antigravity", Icon: "antigravity-color", Shape: &shape{Instructions: "/Users/mo/.gemini/config/GEMINI.md", MCP: "/Users/mo/.gemini/config/mcp_config.json", Skills: "/Users/mo/.gemini/config/skills"}},
	}}}); err != nil {
		t.Fatal(err)
	}
	lv, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range lv.Agents {
		if (a.ID == "agy" || a.ID == "antigravity") && (len(a.SameSkills) > 0 || len(a.SameMCP) > 0) {
			t.Errorf("%s's twins: %v %v", a.ID, a.SameSkills, a.SameMCP)
		}
	}
	v, err := ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, a := range v.Agents {
		if a.Agent == "agy" || a.Agent == "antigravity" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d instructions rows, want 2", n)
	}
}
