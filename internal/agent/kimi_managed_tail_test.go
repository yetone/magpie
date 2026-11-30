package agent

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// kimiMoshiBlock is moshi-hook's block at the end of Kimi Code's
// config.toml: the comment line @CNSA0422 quoted on X (also in moshi-hook
// 0.4.68's binary), then hooks modelled on Kimi Code's [[hooks]]. moshi-hook
// knows its block by the comment, and says "kimi: hooks out of date" when
// it is not the file's tail.
const kimiMoshiBlock = `# moshi-hook: managed Kimi hook - do not edit
[[hooks]]
event = "SessionStart"
command = "/opt/homebrew/bin/moshi-hook kimi-hook"
timeout = 10
`

// @CNSA0422 on X: every write magpie makes to Kimi Code's config.toml
// (connect, a sync after the catalog changed, the subagent pool set and
// cleared, disconnect) leaves moshi-hook's block the file's tail, its
// comment line included, and a sync with nothing new changes no byte.
func TestKimiKeepsAManagedBlockTheTail(t *testing.T) {
	own := kimiOwnConfig + "\n" + kimiMoshiBlock
	home, path := kimiSubagentHome(t, own)
	a := kimi(home)
	tail := func(step string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		if !strings.HasSuffix(s, "\n\n"+kimiMoshiBlock) || strings.Count(s, "# moshi-hook:") != 1 || strings.Count(s, "[[hooks]]") != 1 {
			t.Fatalf("%s:\n%s", step, s)
		}
		return s
	}
	if err := a.Apply("model", "magpie/think/deep"); err != nil {
		t.Fatal(err)
	}
	tail("connect")
	if err := a.Field("subagent_pool").Set("magpie/think/wide\nmagpie/think/deep"); err != nil {
		t.Fatal(err)
	}
	kimiSubagentsValid(t, path)
	was := tail("subagent pool")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if now := tail("sync"); now != was {
		t.Fatalf("a sync with nothing new moved things:\n%s\nwas:\n%s", now, was)
	}
	if err := provider.Save(provider.Provider{
		ID: "think", Name: "Think", Chat: "https://example.test/v1", Key: "key",
		Models: []string{"deep", "plain"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	kimiSubagentsValid(t, path)
	tail("sync after the catalog changed")
	if err := a.Field("subagent_model").Set(""); err != nil {
		t.Fatal(err)
	}
	if s := tail("subagents on the lead"); strings.Contains(s, "secondary_model") {
		t.Fatalf("subagents on the lead:\n%s", s)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if s := tail("disconnect"); s != own {
		t.Fatalf("disconnect:\n%s\nwant:\n%s", s, own)
	}
}
