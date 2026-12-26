//go:build windows

package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/yetone/magpie/internal/artifact"
)

// pageProgram is a page that may run programs, and what runs one in it, as
// a pty or a childProcess: the refusal's code, or all it said and its exit
// code.
func pageProgram(t *testing.T) func(kind, bin string, args []any, opts map[string]any) (refused, said string, exit int) {
	t.Helper()
	id, _, call := deskPage(t)
	setTier(t, id, artifact.DesktopTierFull)
	st := desktopStateOf(id, nil)
	return func(kind, bin string, args []any, opts map[string]any) (string, string, int) {
		t.Helper()
		ch, stop := st.subscribe()
		defer stop()
		if opts == nil {
			opts = map[string]any{}
		}
		opts["cols"] = 400 // no line of a path wrapped
		code, val := call(kind, "spawn", "p", bin, args, opts)
		if code != "" {
			return code, "", 0
		}
		if m, _ := val.(map[string]any); kind == "pty" && m["nativePty"] != true {
			t.Fatalf("no terminal of Windows' own: %#v", val)
		}
		var said strings.Builder
		late := time.After(20 * time.Second)
		for {
			select {
			case ev := <-ch:
				switch p := ev.Payload.(type) {
				case string:
					said.WriteString(p)
				case map[string]any:
					if ev.Event == "exit" {
						n, ok := p["exitCode"].(int)
						if !ok {
							n, _ = p["code"].(int)
						}
						return "", said.String(), n
					}
				}
			case <-late:
				_, _ = call(kind, "kill", "p")
				t.Fatalf("%s didn't end; it said:\n%q", bin, said.String())
			}
		}
	}
}

// plant puts a program that isn't cmd.exe at path: Windows' whoami.
func plant(t *testing.T, path string) {
	t.Helper()
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(sys, "whoami.exe"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for range 50 { // Windows lets go of a program a moment after it ends
			if os.Remove(path) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Errorf("%s is left", path)
	})
	if _, err := f.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// A program somebody put beside magpie.exe, or in the folder magpie was
// started in (the same one, for a magpie opened in the download folder), is
// not what a page's terminal runs.
func TestDesktopPTYRunsNoPlantedProgram(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for where, dir := range map[string]string{"beside magpie": filepath.Dir(self), "the current folder": t.TempDir()} {
		t.Run(where, func(t *testing.T) {
			if where == "the current folder" {
				t.Chdir(dir)
			}
			run := pageProgram(t)
			plant(t, filepath.Join(dir, "cmd.exe"))
			plant(t, filepath.Join(dir, "planted-tool.exe"))
			refused, said, exit := run("pty", "", []any{"/d", "/c", "echo the-real-shell& exit 7"}, nil)
			if refused != "" || exit != 7 || !strings.Contains(said, "the-real-shell") {
				t.Errorf("a terminal's own shell: refused %q, exit %d, said %q", refused, exit, said)
			}
			for _, name := range []string{"planted-tool", "planted-tool.exe"} {
				if refused, said, exit := run("pty", name, nil, nil); refused == "" {
					t.Errorf("%s was run: exit %d, said %q", name, exit, said)
				}
			}
			if where == "beside magpie" { // the system's own is on PATH
				refused, said, exit = run("pty", "cmd.exe", []any{"/d", "/c", "echo the-real-shell& exit 7"}, nil)
				if refused != "" || exit != 7 || !strings.Contains(said, "the-real-shell") {
					t.Errorf("cmd.exe: refused %q, exit %d, said %q", refused, exit, said)
				}
			}
		})
	}
}

// What a page hands a .cmd (npm's shims are those) is its argument, never
// a command of its own.
func TestDesktopPTYAndChildBatchArgumentIsNoCommand(t *testing.T) {
	run := pageProgram(t)
	dir := filepath.Join(t.TempDir(), "a folder")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shim.cmd"), []byte("@echo off\r\necho got %1 of %~2\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(dir, "ran")
	for _, kind := range []string{"pty", "childProcess"} {
		for _, bin := range []string{filepath.Join(dir, "shim.cmd"), filepath.Join(dir, "shim"), `.\shim.cmd`, `.\shim`} {
			for _, arg := range []string{"x&echo.>ran", `x"&echo.>ran&"`, "x|echo.>ran"} {
				refused, said, exit := run(kind, bin, []any{arg, "two"}, map[string]any{"cwd": dir})
				if refused != "" || exit != 0 || !strings.Contains(said, "got ") || !strings.Contains(said, "of two") {
					t.Errorf("%s %s %s: refused %q, exit %d, said %q", kind, bin, arg, refused, exit, said)
				}
				if os.Remove(mark) == nil {
					t.Errorf("%s %s ran a command out of its argument %s", kind, bin, arg)
				}
			}
		}
	}
}

// A variable the page gives its terminal is the one the program has, also
// where magpie has one of that name, however it is spelled.
func TestDesktopPTYHasThePagesEnv(t *testing.T) {
	t.Setenv("Magpie_Page_Var", "magpies")
	run := pageProgram(t)
	refused, said, exit := run("pty", "", []any{"/d", "/c", "echo [%MAGPIE_PAGE_VAR%]"}, map[string]any{"env": map[string]any{"MAGPIE_PAGE_VAR": "the-pages"}})
	if refused != "" || exit != 0 || !strings.Contains(said, "[the-pages]") {
		t.Errorf("refused %q, exit %d, said %q", refused, exit, said)
	}
}
