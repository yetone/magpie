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
	"unicode/utf8"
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

// Real bytes captured from `opencode upgrade` (@clack/prompts spinner):
// each spinner frame rewinds with \x1b[999D\x1b[J instead of \r. Without
// interpreting CSI cursor/erase controls, every frame piled onto the same
// line ("◒ Upgrading◐ Upgrading◓ Upgrading◑ Upgrading…") in both the live
// status line and the failed-update Details/summary.
const realOpenCodeUpgradeFailure = "┌  Upgrade\n" +
	"│\n" +
	"●  Using method: npm\n" +
	"│\n" +
	"●  From 2.4.5 → 99.99.99\n" +
	"\x1b[?25l│\n" +
	"◒  Upgrading\x1b[999D\x1b[J" +
	"◐  Upgrading\x1b[999D\x1b[J" +
	"◓  Upgrading\x1b[999D\x1b[J" +
	"◑  Upgrading\x1b[999D\x1b[J" +
	"◒  Upgrading.\x1b[999D\x1b[J" +
	"◐  Upgrading.\x1b[999D\x1b[J" +
	"◓  Upgrading..\x1b[999D\x1b[J" +
	"◑  Upgrading...\x1b[999D\x1b[J" +
	"■  Upgrade failed\n" +
	"\x1b[?25h│\n" +
	"■  npm could not install OpenCode\n" +
	"│\n" +
	"│  fake-fail\n" +
	"│\n" +
	"└  Failed\n"

// @clack/prompts's spinner (\x1b[999D\x1b[J) and ora/pnpm's (\x1b[2K\x1b[1G,
// \x1b[2K\x1b[1A) overwrite the current line in place instead of piling every
// frame onto one line, even when chunks split mid-UTF-8 or mid-escape.
func TestUpdateLiveHandlesCSISpinners(t *testing.T) {
	a, verFile := liveGemini(t)
	frames := "┌  Upgrade\n│\n●  From 2.5.1 → 2.5.2\n\x1b[?25l│\n" +
		strings.Repeat("◒  Upgrading\x1b[999D\x1b[J◐  Upgrading\x1b[999D\x1b[J◓  Upgrading\x1b[999D\x1b[J◑  Upgrading\x1b[999D\x1b[J", 120) +
		"◒  Upgrading...\x1b[999D\x1b[J"
	printed, release := make(chan UpdateRun), make(chan struct{})
	runUpdate = func(_ context.Context, u *updater) ([]byte, error) {
		// write 1 byte at a time so multi-byte UTF-8 and CSI escapes
		// split across Write calls
		for i := 0; i < len(frames); i++ {
			_, _ = u.out.Write([]byte{frames[i]})
		}
		// polled right after \x1b[999D\x1b[J before the next frame:
		// keeps the latest frame instead of flickering empty
		printed <- UpdatesRunning()["gemini"]
		<-release
		os.WriteFile(verFile, []byte("0.61.0\n"), 0o644)
		return []byte("ok"), nil
	}
	errc := make(chan error, 1)
	go func() { _, err := a.UpdateCLI(); errc <- err }()
	r := <-printed
	close(release)
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	if r.Line != "Upgrading..." {
		t.Fatalf("live line during @clack/prompts spinner = %q, want %q", r.Line, "Upgrading...")
	}
}

func TestLiveLineRedrawsAndEscapes(t *testing.T) {
	for name, tc := range map[string]struct {
		in, want string
	}{
		"clack spinner": {
			in:   "◒  Upgrading\x1b[999D\x1b[J◐  Upgrading\x1b[999D\x1b[J◓  Upgrading\x1b[999D\x1b[J◑  Upgrading...",
			want: "Upgrading...",
		},
		"ora braille erase line": {
			in:   "\x1b[2K\x1b[1G⠋ Resolving...\x1b[2K\x1b[1G⠙ Downloading @opencode/cli",
			want: "Downloading @opencode/cli",
		},
		"pnpm multiline erase": {
			in:   "Packages: +1\nProgress: resolved 1\n\x1b[2K\x1b[1A\x1b[2K\x1b[GProgress: resolved 9, downloaded 4",
			want: "Progress: resolved 9, downloaded 4",
		},
		"inline cursor back overwrite": {
			in:   "Downloading 10%\x1b[3D20%",
			want: "Downloading 20%",
		},
		"cr with color then shorter": {
			in:   "Progress: resolved 100, downloaded 50\r\x1b[32mDone\x1b[0m",
			want: "Done",
		},
		"osc progress and hyperlink": {
			in:   "\x1b]9;4;1;50\x07\x1b]0;opencode\x1b\\\x1b]8;;https://example.com\x07Release 2.5.2\x1b]8;;\x07",
			want: "Release 2.5.2",
		},
		"bare spinner keeps previous line": {
			in:   "Fetching manifest...\n|\r/\r-\r\\",
			want: "Fetching manifest...",
		},
		"bare braille keeps previous line": {
			in:   "Fetching manifest...\n\x1b[2K\x1b[1G⠋\x1b[2K\x1b[1G⠙",
			want: "Fetching manifest...",
		},
		"backspace spinner keeps previous line": {
			in:   "Fetching manifest...\n|\b/\b-\b\\",
			want: "Fetching manifest...",
		},
	} {
		// whole write and 1-byte streaming writes must agree
		if got := liveLine([]byte(tc.in)); got != tc.want {
			t.Errorf("%s (whole): liveLine = %q, want %q", name, got, tc.want)
		}
		var l liveOut
		for i := 0; i < len(tc.in); i++ {
			_, _ = l.Write([]byte{tc.in[i]})
		}
		if got := l.run().Line; got != tc.want {
			t.Errorf("%s (byte-by-byte): liveOut = %q, want %q", name, got, tc.want)
		}
	}
}

// tail (Details modal) and lastLines (error status) collapse overwritten
// spinner frames too, so a failed opencode upgrade shows "■  Upgrade failed"
// instead of dozens of concatenated "◒  Upgrading◐  Upgrading…".
func TestTailAndLastLinesCollapseRedraws(t *testing.T) {
	gotTail := tail([]byte(realOpenCodeUpgradeFailure))
	if strings.Contains(gotTail, "Upgrading") || strings.Contains(gotTail, "◒") || strings.Contains(gotTail, "\x1b") {
		t.Fatalf("tail leaked spinner frames or escapes:\n%q", gotTail)
	}
	if !strings.Contains(gotTail, "■  Upgrade failed\n│\n■  npm could not install OpenCode") {
		t.Fatalf("tail lost failure output:\n%q", gotTail)
	}

	// when the spinner line itself is the last line, lastLines keeps only its final state
	spinnerLast := "●  From 2.4.5 → 99.99.99\n" +
		"◒  Upgrading\x1b[999D\x1b[J◐  Upgrading\x1b[999D\x1b[J■  Upgrade failed\n"
	if got := lastLines(spinnerLast, 2); got != "●  From 2.4.5 → 99.99.99 · ■  Upgrade failed" {
		t.Fatalf("lastLines = %q", got)
	}

	// multi-line erase (\x1b[2K\x1b[1A) collapses old progress rows and leaves no ghost blank rows
	multi := "step 1\nstep 2\n\x1b[2K\x1b[1A\x1b[2K\x1b[1A\x1b[2K\x1b[Gdone 1\ndone 2\n"
	if got := tail([]byte(multi)); got != "done 1\ndone 2" {
		t.Fatalf("multiline erase tail = %q, want %q", got, "done 1\ndone 2")
	}

	// Windows CRLF stays two lines, while bare \r overwrites in place
	if got := tail([]byte("first\r\n10%\r50%\r100%\r\n")); got != "first\n100%" {
		t.Fatalf("crlf + cr tail = %q, want %q", got, "first\n100%")
	}

	// huge CSI jumps are bounded and never panic or blow up memory
	if got := tail([]byte("\x1b[9999999G\x1b[9999999Bok\x1b]9;4;1;50\x07")); !strings.HasSuffix(got, "ok") || strings.Contains(got, "9;4") {
		t.Fatalf("huge jump / osc tail = %q", got)
	}

	// UTF-8 boundary truncation at outputMax keeps valid UTF-8
	big := strings.Repeat("更新", outputMax)
	if got := tail([]byte(big)); !utf8.ValidString(got) || !strings.HasPrefix(got, "…") {
		t.Fatalf("utf8 tail invalid or missing ellipsis: valid=%v len=%d", utf8.ValidString(got), len(got))
	}
}
