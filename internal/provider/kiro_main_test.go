package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// TestMain keeps the package's tests off the Kiro and Copilot CLI sign-ins
// of whoever runs them: Accounts() reads them, and asks Kiro who the account is. It also
// gives the package a home of its own (testenv), so what a test leaves
// behind it — a CLI's answer kept by refresh after the test is over —
// never lands in the runner's magpie, nor in APPDATA on Windows. And it
// keeps them off the network (testenv.Offline): a test of a sign-in or a
// key at a vendor's real address asks only what it serves on loopback.
// testSelfPID is what the package's tests take for magpie's own PID.
const testSelfPID = 1 << 30

// sharedHome is the home every test of the package has till it takes one
// of its own, and sharedProviders the providers saved in it.
var sharedHome, sharedProviders string

// leaveSharedHome gives a test still in the shared home one of its own, so
// the providers it saves are in no later test's list: two that
// TestOneReplysNumberIsItsOwn saved were asked for their balance in
// TestMiniMaxChinaPayAsYouGoBalance. A test that set its home is left in
// it. The folder is in the shared home and goes with it; t.TempDir's
// removal would fail the test over a write that lands late.
func leaveSharedHome(t testing.TB) {
	t.Helper()
	if sharedHome == "" || os.Getenv("HOME") != sharedHome || Path() != sharedProviders {
		return
	}
	home, err := os.MkdirTemp(sharedHome, "test-")
	if err != nil {
		t.Fatal(err)
	}
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
}

// A provider one isolated test saves is not in the next one's list.
func TestIsolatedProvidersStayInTheirTest(t *testing.T) {
	for _, id := range []string{"first", "second"} {
		t.Run(id, func(t *testing.T) {
			isolate(t)
			if err := Save(Provider{ID: id, Name: id, Chat: "http://127.0.0.1:1/v1", Key: "sk-" + id}); err != nil {
				t.Fatal(err)
			}
			for _, p := range All() {
				if p.Key != "" && p.ID != id {
					t.Errorf("%s, another test's provider, is in the list", p.ID)
				}
			}
			if _, err := os.Stat(sharedProviders); err == nil {
				t.Errorf("providers are saved in the home every test shares: %s", sharedProviders)
			}
		})
	}
}

func TestMain(m *testing.M) {
	testenv.NoTestLog() // #8401
	os.Exit(testenv.RunIn(m, func(home string) {
		sharedHome, sharedProviders = home, Path()
		// nor is Claude Code downloaded for an account a test adds
		// (FetchClaudeCode), isolated or not
		downloadClaudeCode = func(context.Context) error { return errors.New("no Claude Code download in tests") }
		kiroCLIDB = func() string { return filepath.Join(home, "kiro-test", "kiro-cli", "data.sqlite3") }
		kiroIDEDir = func() string { return filepath.Join(home, "kiro-test", "sso") }
		askKiroIdentity = func(string, string) (string, string) { return "", "" }
		// never the runner's keychain: a test that wants the Copilot
		// CLI's token there stands one in itself
		copilotCLISecret = func(string) string { return "" }
		// the fakes of ChatGPT's backend read turns plain; codex_zstd's
		// tests send them as the real one is sent
		CodexZstdForTests(false)
		// and bodies to OpenCode's gateway plain; opencode_gzip's tests send
		// them gzipped, as OpenCode 2.4.3 and later do
		OpenCodeGzipForTests(false)
		// the fakes' device sign-ins give an interval of 0: polled at
		// once, not a second apart (#2051)
		devicePollFloor = 10 * time.Millisecond
		// magpie's own PID, which agyRunningNow and CodexPIDs leave out,
		// is one no fake process list gives: the tests' lists use small
		// PIDs, and in a fresh PID namespace the binary's own can be one
		// of them (#8810). Past every system's highest PID.
		agySelfPID = func() int { return testSelfPID }
		codexSelfPID = func() int { return testSelfPID }
	}))
}
