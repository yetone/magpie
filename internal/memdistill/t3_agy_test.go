package memdistill

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// SSNQT on X: the chats Antigravity ran in T3 Code were never read into
// Memory, though T3 Code's Claude, Codex and Pi chats were (those agents
// keep their own folders). T3 Code runs agy as an ACP server in a profile
// of its own per instance (`agy acp --gemini-dir <profile> --app-data-dir
// antigravity-acp`), a folder magpie read only for the calls. Its
// conversations are read now, each once, as is the folder agy's ACP
// server keeps an editor's in (Android Studio's, #8355). The files are
// what agy wrote in a sandbox (sessions' testdata/agy-sessions): one
// conversation of two turns, in /work/proj, and two of one.
func TestT3CodeAgyChatsRead(t *testing.T) {
	sum := sha256.Sum256([]byte("antigravity")) // T3 Code's own instance's id
	for name, at := range map[string]func(home string) string{
		"T3 Code": func(home string) string {
			return filepath.Join(home, ".t3", "userdata", "providers", "antigravity", hex.EncodeToString(sum[:]), "antigravity-acp")
		},
		"agy's ACP folder": func(home string) string { return filepath.Join(home, ".gemini", "antigravity-acp") },
	} {
		t.Run(name, func(t *testing.T) {
			sb := newSandbox(t)
			list, read = listed, transcriptOf
			home := filepath.Join(sb.dir, "home")
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("T3CODE_HOME", "")
			copyDir(t, filepath.Join("..", "sessions", "testdata", "agy-sessions"), at(home))
			sessions.Reset()
			t.Cleanup(sessions.Reset)
			// the conversation's last step was at 2026-10-25 09:48:56 UTC
			sb.at = time.Date(2026, 10, 25, 11, 49, 0, 0, time.UTC)
			on(t, "")
			res, err := Run(context.Background(), "auto/m", sb.complete)
			if err != nil || res.Read != 1 || len(sb.asked) != 1 || sb.asked[0] != "auto/m User: say hi" {
				t.Fatalf("%+v %v %q", res, err, sb.asked)
			}
			res, _ = Run(context.Background(), "auto/m", sb.complete)
			if res.Read != 0 || len(sb.asked) != 1 {
				t.Fatalf("read twice: %+v %q", res, sb.asked)
			}
		})
	}
}
