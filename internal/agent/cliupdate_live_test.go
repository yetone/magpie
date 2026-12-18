package agent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// liveGemini is an npm-installed Gemini CLI at 0.60.0 with 0.61.0 out, and
// the file its --version reads.
func liveGemini(t *testing.T) (*Agent, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a shell script as the CLI")
	}
	tmp, _ := filepath.EvalSymlinks(t.TempDir())
	prefix := filepath.Join(tmp, "node")
	verFile := filepath.Join(tmp, "version")
	os.WriteFile(verFile, []byte("0.60.0\n"), 0o644)
	file(t, filepath.Join(prefix, "lib/node_modules/@google/gemini-cli/bundle/gemini.js"), "#!/bin/sh\n/bin/cat "+verFile+"\n")
	file(t, filepath.Join(prefix, "bin/npm"), "#!/bin/sh\nexit 1\n")
	link(t, "../lib/node_modules/@google/gemini-cli/bundle/gemini.js", filepath.Join(prefix, "bin/gemini"))
	t.Setenv("PATH", filepath.Join(prefix, "bin"))
	reg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"name":"@google/gemini-cli","version":"0.61.0"}`))
	}))
	t.Cleanup(reg.Close)
	useRegistry(t, reg.URL)
	oldRun := runUpdate
	versions, latests = memo{}, memo{}
	t.Cleanup(func() { runUpdate = oldRun; versions, latests = memo{}, memo{} })
	return &Agent{ID: "gemini", Name: "Gemini CLI", Bin: "gemini"}, verFile
}

// While an update runs, its row can say what runs, the last line it
// printed and for how long (pota on Discord: "更新中…" sat there for
// minutes with nothing else). A progress line written over itself (\r)
// counts as the line it ends with, and the update is gone from the list
// once it ends.
func TestUpdateShowsWhatRuns(t *testing.T) {
	a, verFile := liveGemini(t)
	printed, release := make(chan UpdateRun), make(chan struct{})
	runUpdate = func(_ context.Context, u *updater) ([]byte, error) {
		fmt.Fprint(u.out, "\x1b[2mnpm\x1b[22m http fetch GET 200 https://registry.npmjs.org/@google%2fgemini-cli 92ms\n")
		fmt.Fprint(u.out, "Progress: resolved 1\rProgress: resolved 7, downloaded 2\r")
		printed <- UpdatesRunning()["gemini"]
		<-release
		os.WriteFile(verFile, []byte("0.61.0\n"), 0o644)
		return []byte("added 1 package"), nil
	}
	errc := make(chan error, 1)
	go func() { _, err := a.UpdateCLI(); errc <- err }()
	r := <-printed
	close(release)
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(r.Command, "install -g --prefix "+filepath.Dir(filepath.Dir(filepath.Join(os.Getenv("PATH"), "npm")))+" @google/gemini-cli@latest") {
		t.Errorf("command %q", r.Command)
	}
	if r.Line != "Progress: resolved 7, downloaded 2" || r.Elapsed < 0 {
		t.Errorf("while it ran: %+v", r)
	}
	if _, still := UpdatesRunning()["gemini"]; still {
		t.Error("still shown as running after it ended")
	}
}

// A failed update keeps what it printed whole for the row's Details: the
// message has only its last lines, which said "npm error A complete log
// of this run…" rather than why.
func TestUpdateFailureKeepsItsOutput(t *testing.T) {
	a, verFile := liveGemini(t)
	out := "npm error code EACCES\nnpm error syscall rename\nnpm error path /usr/local/lib/node_modules/@google/gemini-cli\nnpm error errno -13\nnpm error A complete log of this run can be found in: /x.log"
	runUpdate = func(_ context.Context, u *updater) ([]byte, error) {
		fmt.Fprint(u.out, out)
		return []byte(out), errors.New("exit status 243")
	}
	_, err := a.UpdateCLI()
	var up *UpdateError
	if !errors.As(err, &up) || up.Output != out || !strings.Contains(up.Command, "@google/gemini-cli@latest") {
		t.Fatalf("err = %#v", err)
	}
	if strings.Contains(err.Error(), "EACCES") || !strings.Contains(err.Error(), "errno -13") {
		t.Errorf("message %q: its last 3 lines, as before", err)
	}

	// one that ran and left it as it was keeps it too
	versions.forget(filepath.Join(filepath.Dir(os.Getenv("PATH")), "lib/node_modules/@google/gemini-cli/bundle/gemini.js"))
	runUpdate = func(context.Context, *updater) ([]byte, error) { return []byte("up to date in 1s"), nil }
	os.WriteFile(verFile, []byte("0.60.0\n"), 0o644)
	_, err = a.UpdateCLI()
	if !errors.As(err, &up) || up.Output != "up to date in 1s" || !strings.Contains(err.Error(), "still 0.60.0") {
		t.Fatalf("no change: %#v", err)
	}
}

func TestLiveLine(t *testing.T) {
	for in, want := range map[string]string{
		"":                                    "",
		"   \t ":                              "",
		"\x1b[31mERR\x1b[0m  not   found":     "ERR not found",
		"│   Ignored build scripts: x.   │":   "Ignored build scripts: x.",
		"╭ Warning ──────╮":                   "Warning",
		"bad \xff byte":                       "bad byte",
		strings.Repeat("é", 301):              strings.Repeat("é", 300) + "…",
		"==> Auto-updating Homebrew...\x07\b": "==> Auto-updating Homebrew...",
	} {
		if got := liveLine([]byte(in)); got != want {
			t.Errorf("liveLine(%q) = %q, want %q", in, got, want)
		}
	}

	// a line with no end is kept to its first 4KB, and the one before
	// it shows until it has something on it
	l := &liveOut{}
	fmt.Fprint(l, "first\n\n   \r")
	if r := l.run(); r.Line != "first" {
		t.Errorf("after blank lines: %q", r.Line)
	}
	l.Write([]byte(strings.Repeat("x", 10<<10)))
	if len(l.part) != liveLineMax || l.run().Line != strings.Repeat("x", 300)+"…" {
		t.Errorf("part %d bytes, line %q", len(l.part), l.run().Line)
	}
}
