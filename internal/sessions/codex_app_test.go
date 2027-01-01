package sessions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// With the Codex desktop app and no codex command, a Codex session and one
// converted to Codex resume with the app's own codex: `codex resume` was no
// command PowerShell knew (zhuabaobao123, #11950).
func TestCodexResumesWithTheAppsOwn(t *testing.T) {
	_, codex := manageSetup(t)
	app := filepath.Join(t.TempDir(), "Codex App", "codex")
	fresh := func() {
		codexAppKept.Lock()
		codexAppKept.bin, codexAppKept.at = "", time.Time{}
		codexAppKept.Unlock()
	}
	was := CodexApp
	t.Cleanup(func() { CodexApp = was; fresh() })
	empty := t.TempDir()
	t.Setenv("PATH", empty)
	if lookOK("codex") {
		t.Skip("a codex is found outside PATH here")
	}

	// neither: as before, and its sessions are of an agent that is gone
	CodexApp = func() string { return "" }
	fresh()
	if got := ResumeCommand("codex", mgCX, ""); got != "codex resume "+mgCX {
		t.Fatalf("with neither: %q", got)
	}
	if !cliMissing("codex") {
		t.Fatal("with neither, codex counts as installed")
	}

	CodexApp = func() string { return app }
	fresh()
	tail := " resume --no-daemon " + mgCX
	got := ResumeCommand("codex", mgCX, "")
	if !strings.Contains(got, app) || !strings.HasSuffix(got, tail) {
		t.Fatalf("with the app alone: %q, want its own codex %q and %q", got, app, tail)
	}
	if cliMissing("codex") {
		t.Fatal("with the app alone, codex counts as uninstalled and its sessions have no Resume")
	}

	// a thread on another provider still names it
	main := filepath.Join(codex, "sessions", "2026", "09", "20", "rollout-2026-09-20T15-48-28-"+mgCX+".jsonl")
	b, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(main, []byte(strings.Replace(string(b), `"model_provider":"openai"`, `"model_provider":"custom"`, 1)), 0o644)
	codexStateDB(t, codex, mgCX, "custom")
	os.WriteFile(filepath.Join(codex, "config.toml"), []byte("model_provider = \"magpie\"\n\n[model_providers.magpie]\nname = \"magpie\"\n\n[model_providers.custom]\nname = \"custom\"\n"), 0o644)
	s, ok := Find("codex", mgCX)
	if !ok || !strings.HasSuffix(s.Resume, tail) {
		t.Fatalf("listed %v, resume %q", ok, s.Resume)
	}
	if got, want := ResumeNow(s), strings.TrimSuffix(s.Resume, mgCX)+"-c model_provider=custom "+mgCX; got != want {
		t.Fatalf("resume %q, want %q", got, want)
	}
}

func TestCodexResumeLine(t *testing.T) {
	win := `C:\Users\Li Lei\AppData\Local\OpenAI\Codex\bin\0a1b\codex.exe`
	for _, c := range []struct{ name, home, app, user, goos, want string }{
		{"a command", "", "", "/Users/u", "darwin", "codex resume ID"},
		{"a command, its own home", "/Users/u/.codex-work", "", "/Users/u", "darwin", "CODEX_HOME=~/.codex-work codex resume ID"},
		{"Windows' app", "", win, `C:\Users\Li Lei`, "windows", "& '" + win + "' resume --no-daemon ID"},
		{"Windows' app, its own home", `C:\Users\Li Lei\.codex-work`, win, `C:\Users\Li Lei`, "windows", `$env:CODEX_HOME="$HOME\.codex-work"; & '` + win + "' resume --no-daemon ID"},
		{"a Mac's app", "", "/Applications/Chat GPT.app/Contents/Resources/codex-cli/bin/codex", "/Users/u", "darwin", "'/Applications/Chat GPT.app/Contents/Resources/codex-cli/bin/codex' resume --no-daemon ID"},
	} {
		if got := codexResumeLine("ID", c.home, c.app, c.user, c.goos); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
