package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
)

// staleCodex is a home whose Codex runs since before magpie changed its
// list of models, a change StaleCopies has not seen yet.
func staleCodex(t *testing.T) (home string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip(staleOnWindows)
	}
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CODEX_HOME", "")
	dir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(dir, "magpie-models.json")
	conf := "model = \"magpie/gpt-6-luna\"\nmodel_provider = \"magpie\"\nmodel_catalog_json = \"" + tomlString(list) + "\"\n\n" +
		"[model_providers.magpie]\nname = \"magpie\"\nbase_url = \"http://127.0.0.1:3425/v1\"\n"
	then := time.Now().Add(-2 * time.Hour)
	for path, s := range map[string]string{filepath.Join(dir, "config.toml"): conf, list: `{"models":[{"slug":"magpie/gpt-6-luna"}]}`} {
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, then, then); err != nil {
			t.Fatal(err)
		}
	}
	was := running
	t.Cleanup(func() { running = was })
	running = func(string) []runningProc { return []runningProc{{time.Hour, "/opt/homebrew/bin/codex"}} }
	if n := codex(home).Stale(); n != 0 {
		t.Fatalf("opened after the last change: %d stale, want 0", n)
	}
	if err := os.WriteFile(list, []byte(`{"models":[{"slug":"magpie/gpt-6-luna"},{"slug":"magpie/new"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

// filesOf is every file under home with its bytes and when it was written.
func filesOf(t *testing.T, home string) []string {
	t.Helper()
	var out []string
	err := filepath.Walk(home, func(path string, i os.FileInfo, err error) error {
		if err != nil || i.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		out = append(out, path+" "+i.ModTime().Format(time.RFC3339Nano)+" "+string(b))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A copy left on the models it started with is seen by the doctor as the
// Agents page sees it, but looking writes down nothing: when the change was
// first seen is the page's to keep (#10922).
func TestStaleCopiesSeenWritesNothing(t *testing.T) {
	home := staleCodex(t)
	before := filesOf(t, home)
	if n := len(codex(home).StaleCopiesSeen()); n != 1 {
		t.Errorf("%d copies seen, want 1", n)
	}
	if after := filesOf(t, home); !slices.Equal(before, after) {
		t.Errorf("files before:\n%s\nafter:\n%s", strings.Join(before, "\n"), strings.Join(after, "\n"))
	}
	if n := len(codex(home).StaleCopies()); n != 1 {
		t.Errorf("%d copies on the page, want 1", n)
	}
	if after := filesOf(t, home); slices.Equal(before, after) {
		t.Error("the page kept nothing of the change it saw")
	}
}

// The doctor says of an agent what the Agents page does, a home folder's
// name left out, and writes nothing: first a copy of Codex left on the
// models it started with, then Codex moved off magpie by hand.
func TestDoctorSaysWhatTheAgentsPageDoes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip(staleOnWindows)
	}
	home, _ := codexHome(t, "", "model = \"gpt-5.5\"\n")
	if err := codex(home).Pick("model", "fake/m1"); err != nil {
		t.Fatal(err)
	}
	was := running
	t.Cleanup(func() { running = was })
	running = func(string) []runningProc { return []runningProc{{time.Hour, "/opt/homebrew/bin/codex"}} }
	told := func() gateway.Finding {
		t.Helper()
		before := filesOf(t, home)
		all := Doctor()
		if after := filesOf(t, home); !slices.Equal(before, after) {
			t.Errorf("files before:\n%s\nafter:\n%s", strings.Join(before, "\n"), strings.Join(after, "\n"))
		}
		i := slices.IndexFunc(all, func(f gateway.Finding) bool { return f.About == "codex" })
		if i < 0 {
			t.Fatalf("codex isn't told of: %+v", all)
		}
		if strings.Contains(all[i].Why, home) {
			t.Errorf("the home folder is told: %q", all[i].Why)
		}
		return all[i]
	}
	if d := codex(home).DriftShown(); d != nil {
		t.Fatalf("the page says it drifted: %+v", d)
	}
	if f := told(); f.State != gateway.DoctorOK || !strings.HasPrefix(f.Why, "a copy of it still runs") {
		t.Errorf("a copy left: %+v", f)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte("model = \"gpt-6.1-sol\"\nmodel_provider = \"other\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := codex(home).DriftShown()
	if d == nil {
		t.Fatal("the page doesn't say it was moved off magpie")
	}
	if f := told(); f.State != gateway.DoctorProblem || f.Why != atHome(d.Detail) {
		t.Errorf("moved off magpie: %+v, the page says %q", f, d.Detail)
	}
}
