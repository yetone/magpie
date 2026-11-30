package edit

import (
	"strings"
	"testing"
)

// moshiBlock is moshi-hook's managed block in Kimi Code's config.toml, which
// it keeps at the file's end: its leading comment line is the one
// @CNSA0422 quoted on X (and is in moshi-hook 0.4.68's binary), the hooks
// under it follow Kimi Code's [[hooks]] (event, command, timeout).
// moshi-hook knows its block by that comment, and refuses one that isn't
// the file's tail ("kimi: hooks out of date").
const moshiBlock = `# moshi-hook: managed Kimi hook - do not edit
[[hooks]]
event = "SessionStart"
command = "/opt/homebrew/bin/moshi-hook kimi-hook"
timeout = 10

[[hooks]]
event = "Stop"
command = "/opt/homebrew/bin/moshi-hook kimi-hook"
timeout = 10
`

// pluginCCBlock is kimi-plugin-cc's block as #5614 shows it: BEGIN and END
// markers around one [[hooks]].
const pluginCCBlock = `# === BEGIN kimi-plugin-cc-managed:codex (v2.5.4) ===
# DO NOT EDIT — managed by /kimi:setup.
[[hooks]]
event = "PreToolUse"
command = "'/opt/homebrew/bin/node' '/Users/x/.claude/plugins/kimi/approval-hook.js'"
timeout = 15
# === END kimi-plugin-cc-managed:codex ===
`

// A table written again in place, or taken out, keeps the comments after
// its last key: they lead into the next header, moshi-hook's block in
// Kimi Code's config.toml, which [secondary_model.models] comes right
// before once magpie put it there (#5614's class, on the one-table writers).
func TestTOMLTableWritersKeepTheNextBlocksComment(t *testing.T) {
	for _, block := range []string{moshiBlock, pluginCCBlock} {
		const top = "default_model = \"magpie/think/deep\"\n\n[secondary_model]\ndefault_model = \"magpie/think/deep\"\n\n"
		const pool = "[secondary_model.models]\n\"magpie/think/deep\" = \"\"\n\n"
		p := tmpFile(t, "config.toml", top+pool+block)

		if err := SetTOMLTable(p, "secondary_model.models", KV{Path: `"magpie/think/deep"`, Value: ""}, KV{Path: `"magpie/think/wide"`, Value: ""}); err != nil {
			t.Fatal(err)
		}
		assertTOMLContent(t, p, top+"[secondary_model.models]\n\"magpie/think/deep\" = \"\"\n\"magpie/think/wide\" = \"\"\n\n"+block)

		if err := DelTOMLTable(p, "secondary_model.models"); err != nil {
			t.Fatal(err)
		}
		assertTOMLContent(t, p, top+block)

		// its last key out takes the table with it
		if err := DelTOMLKey(p, "secondary_model", "default_model"); err != nil {
			t.Fatal(err)
		}
		got := read(t, p)
		if !strings.HasSuffix(got, "\n\n"+block) || strings.Contains(got, "secondary_model") {
			t.Fatalf("got:\n%s", got)
		}
	}
}

// magpie's tables already in the file are written again where they are, a
// new one goes beside them, and one gone leaves the comments after it: a
// block another tool keeps at the end of the file (moshi-hook, which wants
// its own the file's tail, @CNSA0422 on X) stays the tail, byte for byte,
// through every sync.
func TestSetTOMLTablesInPlaceBeforeAManagedTail(t *testing.T) {
	const head = `default_model = "magpie/deepseek/deepseek-chat"

[providers.magpie]
type = "kimi"
base_url = "http://127.0.0.1:3425/v1"
api_key = "magpie"

`
	const chat = `[models."magpie/deepseek/deepseek-chat"]
provider = "magpie"
model = "deepseek/deepseek-chat"
max_context_size = 131072

`
	const reasoner = `[models."magpie/deepseek/deepseek-reasoner"]
provider = "magpie"
model = "deepseek/deepseek-reasoner"
max_context_size = 131072

`
	const user = `[loop_control]
max_steps_per_turn = 100

`
	model := func(name string, size int) Table {
		return Table{Name: `models."magpie/` + name + `"`, KVs: []KV{
			{Path: "provider", Value: "magpie"},
			{Path: "model", Value: name},
			{Path: "max_context_size", Value: size},
		}}
	}
	for _, block := range []string{moshiBlock, pluginCCBlock} {
		p := tmpFile(t, "config.toml", head+chat+reasoner+user+block)
		sync := []Table{model("deepseek/deepseek-chat", 262144), model("glm/glm-5", 200000)}
		want := head + `[models."magpie/deepseek/deepseek-chat"]
provider = "magpie"
model = "deepseek/deepseek-chat"
max_context_size = 262144

[models."magpie/glm/glm-5"]
provider = "magpie"
model = "glm/glm-5"
max_context_size = 200000

` + user + block
		for range 2 { // the next sync finds it as it left it
			if err := SetTOMLTables(p, []string{`models."magpie/`}, sync); err != nil {
				t.Fatal(err)
			}
			assertTOMLContent(t, p, want)
		}
		if err := SetTOMLTables(p, []string{`models."magpie/`}, nil); err != nil {
			t.Fatal(err)
		}
		assertTOMLContent(t, p, head+user+block)
	}
}

// With none of magpie's tables in the file yet, a new one goes before a
// block a comment leads into at the end, not after it: magpie's model
// tables, and [secondary_model] with its pool, which the subagent fields
// add a key and a table at a time.
func TestNewTOMLTablesGoBeforeAManagedTail(t *testing.T) {
	const own = `default_model = "kimi-code/kimi-for-coding"

[providers."managed:kimi-code"]
type = "kimi"
base_url = "https://api.kimi.com/coding/v1"
api_key = ""

`
	for _, block := range []string{moshiBlock, pluginCCBlock, pluginCCBlock + "\n" + moshiBlock} {
		p := tmpFile(t, "config.toml", own+block)
		if err := SetTOMLTable(p, "providers.magpie", KV{Path: "type", Value: "kimi"}); err != nil {
			t.Fatal(err)
		}
		if err := SetTOMLTables(p, []string{`models."magpie/`}, []Table{{Name: `models."magpie/a"`, KVs: []KV{{Path: "provider", Value: "magpie"}}}}); err != nil {
			t.Fatal(err)
		}
		if err := SetTOMLKey(p, "secondary_model", "default_model", "magpie/a"); err != nil {
			t.Fatal(err)
		}
		if err := SetTOMLTable(p, "secondary_model.models", KV{Path: `"magpie/a"`, Value: ""}); err != nil {
			t.Fatal(err)
		}
		// the tail block a comment leads into is the last one: what is
		// above it (another tool's block too) is left where it is
		tail := block
		if i := strings.LastIndex(block, "\n\n# "); i >= 0 {
			tail = block[i+2:]
		}
		assertTOMLContent(t, p, strings.TrimSuffix(own+block, tail)+`[providers.magpie]
type = "kimi"

[models."magpie/a"]
provider = "magpie"

[secondary_model]
default_model = "magpie/a"

[secondary_model.models]
"magpie/a" = ""

`+tail)
	}
}

// A file with no comment leading into a header at its end gets a new table
// at the end, as before.
func TestNewTOMLTableAtTheEndWithNoManagedTail(t *testing.T) {
	const doc = "# my settings\ntop = 1\n\n[a]\nx = 1\n# about b\n\n[b]\ny = 2\n"
	p := tmpFile(t, "config.toml", doc)
	if err := SetTOMLTables(p, []string{"own."}, []Table{{Name: "own.c", KVs: []KV{{Path: "z", Value: 3}}}}); err != nil {
		t.Fatal(err)
	}
	assertTOMLContent(t, p, doc+"\n[own.c]\nz = 3\n")
}

// A file every sync before this left with magpie's tables after another
// tool's block (@CNSA0422's, after magpie appended them past moshi-hook's)
// gets them moved before it once; a comment the user wrote over one of
// magpie's tables is not such a block.
func TestSetTOMLTablesMovesItsOwnFromAfterAManagedTail(t *testing.T) {
	const head = "default_model = \"magpie/a\"\n\n[loop_control]\nmax_steps_per_turn = 100\n\n"
	const a = "[models.\"magpie/a\"]\nprovider = \"magpie\"\n"
	const b = "[models.\"magpie/b\"]\nprovider = \"magpie\"\n"
	given := []Table{
		{Name: `models."magpie/a"`, KVs: []KV{{Path: "provider", Value: "magpie"}}},
		{Name: `models."magpie/b"`, KVs: []KV{{Path: "provider", Value: "magpie"}}},
	}
	for _, block := range []string{moshiBlock, pluginCCBlock} {
		p := tmpFile(t, "config.toml", head+block+"\n"+a+"\n"+b)
		for range 2 {
			if err := SetTOMLTables(p, []string{`models."magpie/`}, given); err != nil {
				t.Fatal(err)
			}
			assertTOMLContent(t, p, head+a+"\n"+b+"\n"+block)
		}
	}
	const mine = "# the one I use most\n" + a
	p := tmpFile(t, "config.toml", head+mine+"\n"+b)
	if err := SetTOMLTables(p, []string{`models."magpie/`}, given); err != nil {
		t.Fatal(err)
	}
	assertTOMLContent(t, p, head+mine+"\n"+b)
}
