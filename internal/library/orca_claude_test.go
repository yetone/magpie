package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// orcaClaudeFile is the .claude.json of the Claude Code account id that
// Orca manages, in the sandbox h (agent.OrcaClaudeConfigs).
func orcaClaudeFile(h, id string) string {
	d := filepath.Join(h, ".config", "Orca")
	switch runtime.GOOS {
	case "darwin":
		d = filepath.Join(h, "Library", "Application Support", "Orca")
	case "windows":
		d = filepath.Join(h, "AppData", "Roaming", "Orca")
	}
	return filepath.Join(d, "claude-profiles", id, "home", ".claude.json")
}

func claudeServers(t *testing.T, p string) map[string]map[string]any {
	t.Helper()
	var doc struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(read(t, p)), &doc); err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return doc.MCPServers
}

// lx_78654 on Discord: Orca's chat runs Claude Code on an account Orca
// manages with CLAUDE_CONFIG_DIR at the account's own home, and Orca only
// adds the user's .claude.json servers into that home's .claude.json on
// each launch (Orca v1.4.290 mergeClaudeProfileState), so a server taken
// out of the library, or off Claude Code, stayed in Orca's chats. The
// library writes those files as it does the user's: a server goes in and
// out of each, the account's sign-in, its own servers and the user's keys
// in magpie's entry staying.
func TestOrcaClaudeAccountsFollowTheLibrary(t *testing.T) {
	h := sandbox(t)
	user := filepath.Join(h, ".claude.json")
	write(t, user, `{"mcpServers": {"mine": {"command": "x"}}}`)
	acct := orcaClaudeFile(h, "acct1")
	write(t, acct, `{"oauthAccount": {"emailAddress": "a@b.c"}, "mcpServers": {"mine": {"command": "x"}, "orcaown": {"command": "z"}}}`)

	tg := targetByID("claude")
	if tg == nil || tg.MCP == nil || tg.MCP.Path != user || !slices.Equal(tg.MCP.Also, []string{acct}) {
		t.Fatalf("claude target: %+v", tg.MCP)
	}

	fs := Server{Name: "fs", Transport: "stdio", Command: "npx", Args: []string{"-y", "fs"}, Agents: []string{"claude"}}
	ok(t)(SaveServer("", fs))
	for _, p := range []string{user, acct} {
		if s := claudeServers(t, p)["fs"]; s["command"] != "npx" {
			t.Fatalf("%s: fs is %v", p, s)
		}
	}

	// a key the user added in the account's entry stays when it is
	// written again
	var doc map[string]any
	json.Unmarshal([]byte(read(t, acct)), &doc)
	doc["mcpServers"].(map[string]any)["fs"].(map[string]any)["timeout"] = 9000.0
	b, _ := json.Marshal(doc)
	write(t, acct, string(b))
	fs.Args = []string{"-y", "fs2"}
	ok(t)(SaveServer("fs", fs))
	if s := claudeServers(t, acct)["fs"]; s["timeout"] != 9000.0 || !slices.Equal(strList(s["args"]), []string{"-y", "fs2"}) {
		t.Errorf("fs in the account: %v", s)
	}

	// an account Orca set up since gets it on the next sync
	acct2 := orcaClaudeFile(h, "acct2")
	write(t, acct2, `{"mcpServers": {"mine": {"command": "x"}}}`)
	ok(t)(Sync())
	if s := claudeServers(t, acct2)["fs"]; s["command"] != "npx" {
		t.Fatalf("fs not synced into a new account: %s", read(t, acct2))
	}

	// taken off Claude Code, it leaves every file
	fs.Agents = []string{"codex"}
	ok(t)(SaveServer("fs", fs))
	for _, p := range []string{user, acct, acct2} {
		if s := claudeServers(t, p); s["fs"] != nil {
			t.Errorf("%s still has fs: %v", p, s)
		}
	}

	// given again and gone from the user's file by hand: taking it out of
	// the library still clears the accounts'
	fs.Agents = []string{"claude"}
	ok(t)(SaveServer("fs", fs))
	write(t, user, `{"mcpServers": {"mine": {"command": "x"}}}`)
	ok(t)(RemoveServer("fs"))
	for _, p := range []string{acct, acct2} {
		if s := claudeServers(t, p); s["fs"] != nil {
			t.Errorf("%s still has fs: %v", p, s)
		}
	}

	// what is Orca's and the user's stays
	if s := claudeServers(t, acct); s["mine"] == nil || s["orcaown"] == nil {
		t.Errorf("the account's own servers went: %v", s)
	}
	if !json.Valid([]byte(read(t, acct))) || !containsKey(t, acct, "oauthAccount") {
		t.Errorf("the account's file: %s", read(t, acct))
	}
	// a server only an account has is one to bring in, or take out
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(v.FoundServers, func(f Found) bool { return f.Server.Name == "orcaown" }) {
		t.Errorf("orcaown not found: %+v", v.FoundServers)
	}
}

func containsKey(t *testing.T, p, k string) bool {
	t.Helper()
	var doc map[string]any
	json.Unmarshal([]byte(read(t, p)), &doc)
	_, ok := doc[k]
	return ok
}

// An Orca account's .claude.json is written under the lock Claude Code
// saves it under, as the user's is (#4747): Claude Code runs on that
// file while Orca's chat is open.
func TestOrcaClaudeAccountWrittenUnderClaudeCodesLock(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".claude.json"), "{}\n")
	acct := orcaClaudeFile(h, "acct1")
	write(t, acct, "{}\n")
	tg := targetByID("claude")
	if tg == nil || tg.MCP == nil {
		t.Fatal("no claude target")
	}
	as := tg.MCP.also()
	if len(as) != 1 || as[0].Path != acct {
		t.Fatalf("also: %+v", as)
	}
	release, err := as[0].claudeLock()
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(acct + ".lock"); err != nil || !fi.IsDir() {
		t.Errorf("no lock held at %s.lock: %v", acct, err)
	}
	release()
	if _, err := os.Stat(acct + ".lock"); !os.IsNotExist(err) {
		t.Errorf("the lock left behind: %v", err)
	}
}
