package claudetui

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// pasteHash is the name Claude Code 2.1.357 keeps a pasted text under.
func pasteHash(text string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(text)))[:16]
}

// historyOf is a line of history.jsonl as Claude Code 2.1.357 writes it: a
// message of session sid that has the pasted text under hash.
func historyOf(sid, hash string) string {
	b, _ := json.Marshal(map[string]any{
		"display":        "look at this [Pasted text #1 +20 lines]",
		"pastedContents": map[string]any{"1": map[string]any{"id": 1, "type": "text", "contentHash": hash}},
		"timestamp":      1798000000000, "project": "/work", "sessionId": sid,
	})
	return string(b) + "\n"
}

// fakeKeep is keep, which notes a paste of session sid, and ended, which
// writes the texts to paste-cache and their lines to history.jsonl, as
// Claude Code does when it ends. FAKE_KEEP runs it so.
func fakeKeep(sid string) (keep func(string), ended func()) {
	var mu sync.Mutex
	var texts []string
	var once sync.Once
	ended = func() {
		once.Do(func() {
			mu.Lock()
			defer mu.Unlock()
			cfg := os.Getenv("CLAUDE_CONFIG_DIR")
			_ = os.MkdirAll(filepath.Join(cfg, "paste-cache"), 0o700)
			f, _ := os.OpenFile(filepath.Join(cfg, "history.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			defer f.Close()
			for _, text := range texts {
				_ = os.WriteFile(filepath.Join(cfg, "paste-cache", pasteHash(text)+".txt"), []byte(text), 0o600)
				_, _ = f.WriteString(historyOf(sid, pasteHash(text)))
			}
		})
	}
	asked := make(chan os.Signal, 1)
	signal.Notify(asked, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-asked
		ended()
		os.Exit(0)
	}()
	return func(text string) {
		mu.Lock()
		defer mu.Unlock()
		texts = append(texts, text)
	}, ended
}

// filesIn is every file under dir, by its path there, with its text and when
// it was written.
func filesIn(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.Type()&fs.ModeSymlink != 0 {
			out[rel], err = os.Readlink(p)
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		out[rel] = fi.ModTime().String() + "\n" + string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A long message's text Claude Code kept goes with the run, however the run
// ends, and what the user's own Claude Code wrote there meanwhile, its lines
// of history and its pastes, is byte for byte the same.
func TestShimLeavesNoLongPaste(t *testing.T) {
	var msg strings.Builder
	msg.WriteString("Follow these instructions.\n")
	for i := range 300 {
		fmt.Fprintf(&msg, "history line %d, said before\n", i)
	}
	msg.WriteString("The turn to answer now")
	for _, c := range []struct {
		name string
		end  func(*exec.Cmd, func() error) error
	}{
		{"nothing more is said", func(_ *exec.Cmd, hangUp func() error) error { return hangUp() }},
		{"it is asked to end", func(cmd *exec.Cmd, _ func() error) error { return cmd.Process.Signal(syscall.SIGTERM) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && strings.Contains(c.name, "asked") {
				t.Skip("Windows has no signal to ask with")
			}
			_, cmd, stdin := startShim(t, []string{"FAKE_TYPED=1000,2000", "FAKE_KEEP=1"}, append([]string{fakePath(t)}, pArgs...), []string{msg.String()}, 3)
			cfg := os.Getenv("MAGPIE_TUI_TEST_CFG")
			theirs := "a paste of the user's own\n" + strings.Repeat("another row\n", 90)
			if err := os.MkdirAll(filepath.Join(cfg, "paste-cache"), 0o700); err != nil {
				t.Fatal(err)
			}
			for name, text := range map[string]string{
				"paste-cache/" + pasteHash(theirs) + ".txt": theirs,
				"history.jsonl": historyOf("the-users-own", pasteHash(theirs)) + `{"display":"and a short one","pastedContents":{},"sessionId":"the-users-own"}` + "\n",
			} {
				if err := os.WriteFile(filepath.Join(cfg, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := filesIn(t, filepath.Join(cfg, "paste-cache"))
			lines, _ := os.ReadFile(filepath.Join(cfg, "history.jsonl"))
			if err := c.end(cmd, stdin.Close); err != nil {
				t.Fatal(err)
			}
			_ = cmd.Wait()
			after, err := os.ReadFile(filepath.Join(cfg, "history.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			added, ok := strings.CutPrefix(string(after), string(lines))
			if !ok {
				t.Fatalf("the user's lines are %q, want %q", after, lines)
			}
			if strings.Count(added, "\n") != 1 || !strings.Contains(added, "contentHash") {
				t.Fatalf("Claude Code's own lines are %q, want the long message's, as it wrote it", added)
			}
			if now := filesIn(t, filepath.Join(cfg, "paste-cache")); !maps.Equal(now, before) {
				t.Fatalf("paste-cache holds %q, want the user's paste alone, as it was", now)
			}
		})
	}
}

// One text kept in paste-cache, and whether it is removed: only one surely
// of this run is.
func TestDropPastes(t *testing.T) {
	const ours, theirs = "this-run", "the-users-own"
	text := "\nwhat the run was told" + strings.Repeat("\na line of it", 40)
	hash := pasteHash(text)
	named := historyOf(ours, hash)
	short := `{"display":"a short one","pastedContents":{},"sessionId":"` + theirs + `"}` + "\n"
	for _, c := range []struct {
		name    string
		sent    []string // nil: text, and what is round it
		kept    string   // "": text
		history string
		age     time.Duration // how long before the run it was written
		setUp   func(t *testing.T, cfg, file string)
		reading func(t *testing.T, file string) // as the history is read
		wsl     bool
		gone    bool
		reads   int // of the history
	}{
		{name: "this run's", history: short + named + short, gone: true, reads: 1},
		{name: "one of the run's texts", sent: []string{"another", text, "a third"}, history: named, gone: true, reads: 1},
		{name: "kept composed", sent: []string{"cafe\u0301 \u200b" + text}, kept: "caf\u00e9 " + text, history: historyOf(ours, pasteHash("caf\u00e9 "+text)), gone: true, reads: 1},
		{name: "no long message sent", sent: []string{}, history: named},
		{name: "another text, in the run's session", sent: []string{"something else"}, history: named},
		{name: "written before the run", history: named, age: time.Hour},
		{name: "the user's too", history: historyOf(theirs, hash) + named, reads: 1},
		{name: "the user's too, said later", history: named + short + historyOf(theirs, hash), reads: 1},
		{name: "the user's alone", history: historyOf(theirs, hash), reads: 1},
		{name: "said twice in the run", history: named + named, reads: 1},
		{name: "named by no line", history: short, reads: 1},
		{name: "in a line's words", history: `{"display":"see ` + hash + `","pastedContents":{},"sessionId":"` + ours + `"}` + "\n", reads: 1},
		{name: "a broken line", history: named + "{\"display\":\"half\n" + short, reads: 1},
		{name: "a line being written", history: named + strings.TrimSuffix(short, "\n"), reads: 1},
		{name: "a line of another shape", history: named + `{"pastedContents":["` + hash + `"]}` + "\n", reads: 1},
		{name: "no history"},
		{name: "a line said while the history is read", history: named, reads: 1, reading: func(t *testing.T, file string) {
			f, err := os.OpenFile(filepath.Join(filepath.Dir(file), "..", "history.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
			if err == nil {
				_, err = f.WriteString(short)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "written again meanwhile", history: named, reads: 1, reading: func(t *testing.T, file string) {
			later := time.Now().Add(time.Minute)
			if err := os.Chtimes(file, later, later); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "grown meanwhile", history: named, reads: 1, reading: func(t *testing.T, file string) {
			fi, err := os.Stat(file)
			if err == nil {
				err = os.WriteFile(file, []byte(text+" and more"), 0o600)
			}
			if err == nil {
				err = os.Chtimes(file, fi.ModTime(), fi.ModTime())
			}
			if err != nil {
				t.Fatal(err)
			}
		}},
		{name: "paste-cache is a link", history: named, setUp: func(t *testing.T, cfg, _ string) {
			dir, real := filepath.Join(cfg, "paste-cache"), filepath.Join(cfg, "elsewhere")
			if err := os.Rename(dir, real); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, dir); err != nil {
				t.Skip(err)
			}
		}},
		{name: "the file is a link", history: named, setUp: func(t *testing.T, cfg, file string) {
			real := filepath.Join(cfg, "a-file-of-theirs")
			if err := os.Rename(file, real); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, file); err != nil {
				t.Skip(err)
			}
		}},
		{name: "Claude Code in WSL", history: named, wsl: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", cfg)
			if c.kept == "" {
				c.kept = text
			}
			file := filepath.Join(cfg, "paste-cache", pasteHash(c.kept)+".txt")
			own := filepath.Join(cfg, "paste-cache", "0123456789abcdef.txt")
			if err := os.Mkdir(filepath.Dir(file), 0o700); err != nil {
				t.Fatal(err)
			}
			began := time.Now().Add(-time.Minute)
			for p, b := range map[string]string{file: c.kept, own: "the user's, made during the run", filepath.Join(cfg, "history.jsonl"): c.history} {
				if b == "" {
					continue
				}
				if err := os.WriteFile(p, []byte(b), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			at := began.Add(time.Second - c.age)
			if err := os.Chtimes(file, at, at); err != nil {
				t.Fatal(err)
			}
			if c.setUp != nil {
				c.setUp(t, cfg, file)
			}
			before := filesIn(t, cfg)
			reads := 0
			openHistory = func(p string) (*os.File, error) {
				reads++
				if c.reading != nil {
					c.reading(t, file)
					before = filesIn(t, cfg)
				}
				return os.Open(p)
			}
			t.Cleanup(func() { openHistory = os.Open })

			s := &shim{sid: ours, began: began}
			if c.wsl {
				s.wsl = &WSL{}
			}
			if c.sent == nil {
				c.sent = []string{"before it" + text + "\nand after"}
			}
			for _, sent := range c.sent {
				s.keepPaste(sent)
			}
			s.dropPastes()

			if c.gone {
				rel, _ := filepath.Rel(cfg, file)
				if _, ok := before[rel]; !ok {
					t.Fatal("it was never there")
				}
				delete(before, rel)
			}
			if after := filesIn(t, cfg); !maps.Equal(after, before) {
				t.Errorf("left %q, want %q", after, before)
			}
			if reads != c.reads {
				t.Errorf("read the history %d times, want %d", reads, c.reads)
			}
			s.dropPastes() // as a second ending asks
			if after := filesIn(t, cfg); !maps.Equal(after, before) {
				t.Errorf("asked again, left %q, want %q", after, before)
			}
		})
	}
}
