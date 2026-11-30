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
