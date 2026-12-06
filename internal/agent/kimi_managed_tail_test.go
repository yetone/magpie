package agent

import (
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// kimiMoshiBlock is what moshi-hook 0.4.69's `install --target kimi`
// appends to Kimi Code's config.toml, byte for byte (internal/edit's
// testdata): a blank line, then fourteen [[hooks]] each under "# moshi-hook:
// managed Kimi hook - do not edit" and each followed by a blank line, so
// the file ends "\n\n". `moshi-hook doctor` says "kimi: hooks out of date"
// unless the file ends in exactly these bytes.
var kimiMoshiBlock = func() string {
	b, err := os.ReadFile("../edit/testdata/moshi-hook-0.4.69-kimi.toml")
	if err != nil {
		panic(err)
	}
	return string(b)
}()

// kimiMoshiTail fails the test unless the file at path ends in moshi-hook's
// block as moshi-hook wrote it, with one blank line before it and its
// fourteen hooks only, and returns the file.
func kimiMoshiTail(t *testing.T, path, step string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.HasSuffix(s, kimiMoshiBlock) || strings.HasSuffix(s, "\n\n"+kimiMoshiBlock) ||
		strings.Count(s, "# moshi-hook:") != 14 || strings.Count(s, "[[hooks]]") != 14 {
		t.Fatalf("%s: moshi-hook's block isn't the tail it wrote:\n%s", step, s)
	}
	return s
}

// @CNSA0422 on X: every write magpie makes to Kimi Code's config.toml
// (connect, a sync after the catalog changed, the subagent pool set and
// cleared, disconnect) leaves moshi-hook's block the file's tail, all
// fourteen hooks and the blank line it ends in included, and a sync with
// nothing new changes no byte.
func TestKimiKeepsAManagedBlockTheTail(t *testing.T) {
	own := kimiOwnConfig + kimiMoshiBlock
	home, path := kimiSubagentHome(t, own)
	a := kimi(home)
	tail := func(step string) string {
		t.Helper()
		return kimiMoshiTail(t, path, step)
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

// @CNSA0422 on X, after 0.1.5239: a magpie before had left its tables after
// moshi-hook's block, and 0.1.5239's sync put a new [models."magpie/…"]
// between the block's thirteenth and fourteenth hooks (SessionEnd) and left
// [secondary_model] after the last. The next sync takes every one of
// magpie's tables before the block, as they were, and gives back the file
// a connect on the healthy file makes.
func TestKimiSyncHealsTablesInsideAManagedBlock(t *testing.T) {
	home, path := kimiSubagentHome(t, kimiOwnConfig+kimiMoshiBlock)
	a := kimi(home)
	if err := a.Apply("model", "magpie/think/deep"); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("subagent_pool").Set("magpie/think/wide\nmagpie/think/deep"); err != nil {
		t.Fatal(err)
	}
	want := kimiMoshiTail(t, path, "connect")

	// the reporter's file: magpie's model tables between the block's last
	// two hooks, [secondary_model] and its pool after the block
	head := strings.TrimSuffix(want, kimiMoshiBlock)
	var keep, models, secondary []string
	for i, c := range strings.Split(strings.TrimSuffix(head, "\n"), "\n\n") {
		switch {
		case i > 0 && strings.HasPrefix(c, `[models."magpie/`):
			models = append(models, c+"\n")
		case strings.HasPrefix(c, "[secondary_model"):
			secondary = append(secondary, c+"\n")
		default:
			keep = append(keep, c+"\n")
		}
	}
	if len(models) == 0 || len(secondary) != 2 {
		t.Fatalf("magpie's tables: %d models, %d secondary in\n%s", len(models), len(secondary), head)
	}
	block := strings.TrimPrefix(kimiMoshiBlock, "\n")
	last := strings.LastIndex(block, "# moshi-hook:")
	split := strings.Join(keep, "\n") + "\n" + block[:last] + strings.Join(models, "\n") + "\n" +
		strings.TrimRight(block[last:], "\n") + "\n\n" + strings.Join(secondary, "\n")
	writeFile(t, path, split)

	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := kimiMoshiTail(t, path, "sync"); got != want {
		t.Fatalf("sync:\n%s\nwant:\n%s", got, want)
	}
	kimiSubagentsValid(t, path)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := kimiMoshiTail(t, path, "second sync"); got != want {
		t.Fatalf("second sync:\n%s\nwant:\n%s", got, want)
	}
}
