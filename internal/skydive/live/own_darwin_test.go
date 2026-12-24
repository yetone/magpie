//go:build darwin && cgo && !nogui

package live

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/farend"
	"github.com/yetone/magpie/internal/skydive"
	"github.com/yetone/magpie/internal/testenv"
)

// playOwn is the test's binary as the engine's own app: it says who gives it
// orders, by the same check the real one makes, then every order it reads.
func playOwn(want string) {
	far, err := farend.Check(0, want)
	dir, _ := os.Getwd()
	fmt.Println("far", far.PID, err, "in", dir, "env", strings.Join(os.Environ(), " "))
	s := bufio.NewScanner(os.Stdin)
	for s.Scan() {
		fmt.Println("read", s.Text())
	}
	fmt.Println("end")
	os.Exit(3)
}

// realHome gives this test the account's own home, which nothing here writes
// in, instead of the tests' (testenv).
func realHome(t *testing.T) {
	t.Helper()
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", u.HomeDir)
}

// asOwn is a program that starts the test's binary as the engine's own app:
// spawnOwn starts one with no arguments, as an app is started.
func asOwn(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("/usr/bin/codesign", "-d", "-vvv", exe).CombinedOutput()
	m := regexp.MustCompile(`(?m)^CDHash=([0-9a-f]{40})$`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("no signature to ask for: %v\n%s", err, out)
	}
	sh := filepath.Join(t.TempDir(), "own")
	if err := os.WriteFile(sh, fmt.Appendf(nil, "#!/bin/sh\nexec '%s' play-own 'cdhash H\"%s\"'\n", exe, m[1]), 0o755); err != nil {
		t.Fatal(err)
	}
	return sh
}

func TestOwnEngineKnowsWhoStartedIt(t *testing.T) {
	if testenv.RanOffDrive(t) {
		return
	}
	exe := asOwn(t)
	realHome(t)
	t.Setenv("OPENAI_API_KEY", "sk-secret")
	p, err := spawnOwn(exe)
	if err != nil {
		t.Fatal(err)
	}
	stop := time.AfterFunc(20*time.Second, p.Kill)
	defer stop.Stop()
	fmt.Fprintln(p.In, "an order")
	out := bufio.NewReader(p.Out)
	first, _ := out.ReadString('\n')
	if !strings.HasPrefix(first, fmt.Sprintf("far %d <nil> in / env ", os.Getpid())) {
		t.Errorf("it says %q; want this process, %d, with nothing against it, and no folder of its", first, os.Getpid())
	}
	if !strings.Contains(first, "HOME=") || strings.Contains(first, "sk-secret") {
		t.Errorf("it was given %q", first)
	}
	if got, _ := out.ReadString('\n'); got != "read an order\n" {
		t.Errorf("then %q", got)
	}
	// closed, its orders end, and what it says after that is still read
	if err := p.In.Close(); err != nil {
		t.Fatal(err)
	}
	if rest, err := io.ReadAll(out); string(rest) != "end\n" || err != nil {
		t.Errorf("at its end %q, %v", rest, err)
	}
	if err := p.Wait(); err == nil || err.Error() != "exit status 3" {
		t.Errorf("it ended with %v", err)
	}
}

func TestOwnEngineKilled(t *testing.T) {
	exe := asOwn(t)
	realHome(t)
	p, err := spawnOwn(exe)
	if err != nil {
		t.Fatal(err)
	}
	p.Kill()
	if _, err := io.ReadAll(p.Out); err != nil {
		t.Error(err)
	}
	if err := p.Wait(); err == nil {
		t.Error("a killed engine ended well")
	}
}

// With another home, magpie's settings are whoever's made that home.
func TestOwnEngineNotForAnotherHome(t *testing.T) {
	exe := asOwn(t)
	t.Setenv("HOME", t.TempDir())
	if p, err := spawnOwn(exe); !errors.Is(err, errOtherHome) {
		if err == nil {
			p.Kill()
		}
		t.Errorf("started: %v", err)
	}
}

// An unsigned magpie, a test's as well, keeps the engine it has in itself:
// the app beside it takes orders from a signed one alone.
func TestOwnAppNeedsASignedMagpie(t *testing.T) {
	contents := filepath.Join(t.TempDir(), "magpie.app", "Contents")
	exe, own := filepath.Join(contents, "MacOS", "magpie"), filepath.Join(contents, skydive.OwnApp)
	for _, p := range []string{exe, own} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got := ownAppOf(exe, ""); got != "" {
		t.Errorf("unsigned: %q", got)
	}
	want, err := filepath.EvalSymlinks(own)
	if err != nil {
		t.Fatal(err)
	}
	if got := ownAppOf(exe, "TEAM"); got != want {
		t.Errorf("signed: %q, want %q", got, want)
	}
	os.Remove(own)
	if got := ownAppOf(exe, "TEAM"); got != "" {
		t.Errorf("with none beside it: %q", got)
	}
	if ownApp(exe) != "" {
		t.Error("the test's binary counts as signed")
	}
}

// What magpie was allowed is taken back by name, of magpie alone, and only
// what the engine needed of it. While that fails, it is still said.
func TestGiveBack(t *testing.T) {
	was, run := old.is, tccutil
	t.Cleanup(func() { old.is, old.back, tccutil = was, false, run })
	old.is = true
	var ran []string
	no := errors.New("no")
	tccutil = func(args ...string) error {
		ran = append(ran, strings.Join(args, " "))
		if args[1] == "Accessibility" {
			return no
		}
		return nil
	}
	if err := giveBack(); err != no || !old.is || old.back {
		t.Errorf("refused: %v, old %v, back %v", err, old.is, old.back)
	}
	no, ran = nil, nil
	if err := giveBack(); err != nil || old.is || !old.back {
		t.Errorf("done: %v, old %v, back %v", err, old.is, old.back)
	}
	if got := strings.Join(ran, "; "); got != "reset ScreenCapture com.yetone.magpie; reset Accessibility com.yetone.magpie" {
		t.Errorf("ran %s", got)
	}
}

// With the engine in magpie itself there is nothing old, and nothing is
// taken back: the engine needs what magpie has.
func TestNothingToGiveBack(t *testing.T) {
	run := tccutil
	t.Cleanup(func() { tccutil = run })
	tccutil = func(args ...string) error { t.Errorf("ran tccutil %q", args); return nil }
	if Own() || OldGrants() {
		t.Errorf("own %v, old %v", Own(), OldGrants())
	}
	if err := GiveBack(); !errors.Is(err, errors.ErrUnsupported) {
		t.Error(err)
	}
}
