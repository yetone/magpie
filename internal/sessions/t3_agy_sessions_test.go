package sessions

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// SSNQT on X: the chats Antigravity ran in T3 Code never reached Memory.
// T3 Code runs agy for each Antigravity instance as an ACP server in a
// profile of its own (`agy acp --gemini-dir <profile> --app-data-dir
// antigravity-acp`), and Memory reads the conversations the Sessions page
// lists; those profiles were read for their calls alone. The same went
// for the folder agy's ACP server keeps an editor's conversations in when
// it asks for antigravity-acp (Android Studio's, #8355). Both are listed
// now, read only, by agy's own ids, each conversation once, with its
// calls counted once, and Dirs names T3 Code's folder of its instances
// once. The files are agy's own (testdata/agy-sessions: agy run in a
// sandbox; agy writes the same in any data folder, TestOrcaAgySessions).
func TestT3CodeAgySessions(t *testing.T) {
	inZone(t, 0)
	instance := func(id string) string {
		sum := sha256.Sum256([]byte(id))
		return hex.EncodeToString(sum[:])
	}
	for _, c := range []struct {
		name  string
		dirs  func(home string) []string // where the conversations are put
		shown func(home string) string   // the folder Dirs names for them
	}{
		{"T3 Code", func(home string) []string {
			root := filepath.Join(home, ".t3", "userdata", "providers", "antigravity")
			return []string{
				filepath.Join(root, instance("antigravity"), "antigravity-acp"),
				filepath.Join(root, instance("antigravity-work"), "antigravity-acp"),
			}
		}, func(home string) string { return filepath.Join(home, ".t3", "userdata", "providers", "antigravity") }},
		{"T3 Code's dev server", func(home string) []string {
			return []string{filepath.Join(home, ".t3", "dev", "providers", "antigravity", instance("antigravity"), "antigravity-acp")}
		}, func(home string) string { return filepath.Join(home, ".t3", "dev", "providers", "antigravity") }},
		{"agy's ACP folder", func(home string) []string {
			return []string{filepath.Join(home, ".gemini", "antigravity-acp")}
		}, func(home string) string { return filepath.Join(home, ".gemini", "antigravity-acp") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			claude, _ := setup(t)
			t.Setenv("T3CODE_HOME", "")
			home := filepath.Join(filepath.Dir(claude), "home")
			dirs := c.dirs(home)
			// the first holds the conversations, a second instance one
			// conversation of its own
			copyTree(t, "testdata/agy-sessions", dirs[0])
			if len(dirs) > 1 {
				copyTree(t, "testdata/agy-t3", dirs[1])
			}
			Reset()

			ss := List(0)
			two := findAgyConversation(t, ss, agyTwoTurns)
			findAgyConversation(t, ss, agyRead)
			if len(dirs) > 1 {
				findAgyConversation(t, ss, "f8dd5efd-4ce8-499e-8359-ac13b3b2dd03")
			}
			if two.Title != "Hello from the fake." {
				t.Errorf("titled %q, want agy's own title", two.Title)
			}
			if want := agyFolder("file:///work/proj", runtime.GOOS); two.Cwd != want {
				t.Errorf("folder %q, want %q from agy's summary row", two.Cwd, want)
			}
			if !strings.HasPrefix(two.Path, dirs[0]+string(filepath.Separator)) {
				t.Errorf("read from %s, want under %s", two.Path, dirs[0])
			}
			for _, s := range ss {
				if s.Agent == "agy" && (!s.ReadOnly || s.Resume != "" || s.App != "") {
					t.Errorf("not a read-only Antigravity CLI session: %+v", s)
				}
			}
			tr, err := TranscriptOf(two)
			if err != nil || !slices.ContainsFunc(tr.Parts, func(p Part) bool { return p.Role == "user" && p.Kind == "text" && p.Text != "" }) {
				t.Fatalf("transcript of %s: %v %+v", two.ID, err, tr.Parts)
			}

			// the calls, each once: a model step each
			got := map[string]int{}
			for _, call := range Calls(time.Time{}) {
				if call.Agent == "agy" {
					got[call.Session]++
				}
			}
			want := map[string]int{agyTwoTurns: 2, agyRead: 2, agyNoRow: 2}
			if len(dirs) > 1 {
				want["f8dd5efd-4ce8-499e-8359-ac13b3b2dd03"] = 1
			}
			if !maps.Equal(got, want) {
				t.Errorf("agy's calls by conversation %v, want %v", got, want)
			}
			if !slices.Contains(Found(), "agy") {
				t.Errorf("Found() = %v, want agy", Found())
			}
			named := Dirs()
			if !slices.Contains(named, c.shown(home)) {
				t.Errorf("Dirs() = %v, want %s", named, c.shown(home))
			}
			for _, d := range dirs {
				if d != c.shown(home) && slices.Contains(named, d) {
					t.Errorf("Dirs() names an instance's profile %s: %v", d, named)
				}
			}
		})
	}
}
