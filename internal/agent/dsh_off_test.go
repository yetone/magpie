package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// chen on Discord (Windows, 0.1.6578): with DeepSeek Harness switched off
// in Agents, each start of magpie put its provider "magpie" back in dsh's
// config, over the user's own provider of that name (a magpie in Docker),
// and the user had to rename theirs. magpie told its route from the
// user's by the name alone, and went by whether it had set dsh up: a
// switch-off that stopped partway (a write that failed) or found magpie's
// route already gone left that record, so the sync and the 30s round took
// the user's provider for magpie's and wrote magpie's over it.

// dshOwnMagpie is a provider the user added in dsh's Models page and named
// magpie: a magpie of their own, in Docker on another machine.
const dshOwnMagpie = "# Your patch layer for this dsh profile.\n" +
	"- id: llm-pi-ai\n  name: \"@deepseek-ai/dsh-llm-pi-ai\"\n  config:\n    providers:\n" +
	"      magpie:\n        displayName: Docker\n        apiKeyEnv: MAGPIE_API_KEY\n        api: openai-completions\n" +
	"        baseURL: http://nas.lan:3425/v1\n        models:\n          - id: foo/bar\n            name: Bar\n" +
	"- id: agent-default-model\n  config:\n    provider: magpie\n    model: foo/bar\n"

// dshOffLeavesOwnMagpie writes the user's own magpie into dsh's profile,
// runs what magpie does by itself at a start and while it runs (the
// catalog sync, the 30s round), and checks the file is as the user wrote
// it and the switch reads off.
func dshOffLeavesOwnMagpie(t *testing.T, home, web string) {
	t.Helper()
	if err := os.WriteFile(web, []byte(dshOwnMagpie), 0o644); err != nil {
		t.Fatal(err)
	}
	SyncCatalog()
	if trouble := dshWiredOnce(); trouble != "" {
		t.Logf("round: %s", trouble)
	}
	if got, _ := os.ReadFile(web); string(got) != dshOwnMagpie {
		t.Errorf("dsh switched off: the user's own provider magpie was written over:\n%s", got)
	}
	if a := dsh(home); a.Wired() {
		t.Error("dsh switched off reads as connected")
	}
}

// A switch-off whose writes failed partway: the user's say stands, and
// nothing magpie does by itself takes a provider named magpie for its own.
func TestDshOffAfterAFailedDisconnect(t *testing.T) {
	home, dir, web := dshHandHome(t)
	os.WriteFile(web, []byte(dshProfileTemplate), 0o644)
	a := dsh(home)
	if err := a.Pick("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	if !a.Wired() {
		t.Fatal("not connected")
	}
	// dsh's key store can't be written (held by the running app): the
	// switch-off fails after the user's say is kept
	creds := filepath.Join(dir, ".credentials.yaml")
	os.Remove(creds)
	if err := os.Mkdir(creds, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := dsh(home).Disconnect(); err == nil {
		t.Fatal("the switch-off didn't fail: the test makes nothing of it")
	}
	os.Remove(creds)
	if !dsh(home).Disconnected() {
		t.Fatal("the switch-off left no mark")
	}
	dshOffLeavesOwnMagpie(t, home, web)
	// and switching it off again finishes it
	if err := dsh(home).Disconnect(); err != nil {
		t.Fatal(err)
	}
	if !dsh(home).Disconnected() {
		t.Error("switching off again took the user's say out")
	}
	dshOffLeavesOwnMagpie(t, home, web)
}

// A switch-off after magpie's route was taken out by hand in dsh: nothing
// of magpie's is left to take out, and that magpie had set it up goes too.
func TestDshOffWithItsRouteGone(t *testing.T) {
	home, _, web := dshHandHome(t)
	os.WriteFile(web, []byte(dshProfileTemplate), 0o644)
	a := dsh(home)
	if err := a.Pick("model", "magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(web, []byte(dshProfileTemplate), 0o644)
	if err := dsh(home).Disconnect(); err != nil {
		t.Fatal(err)
	}
	dshOffLeavesOwnMagpie(t, home, web)
}
