package helperexe

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func fakeBin(s string) ([]byte, string) {
	b := []byte("#!/bin/sh\necho " + s + "\n")
	h := sha256.Sum256(b)
	return b, hex.EncodeToString(h[:])
}

// The program is written once, to a folder of the user's own, and found
// there by the next helper.
func TestReadyWritesOnce(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no exec on Windows")
	}
	tmp := t.TempDir()
	b, s := fakeBin("one")
	p, err := ready(tmp, b, s)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(tmp, "magpie-helper-"+itoa(os.Getuid()), s[:16], "magpie"); p != want {
		t.Fatalf("path %s, want %s", p, want)
	}
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o500 {
		t.Fatalf("written %v, %v; want mode 0500", fi, err)
	}
	for _, d := range []string{filepath.Dir(p), filepath.Dir(filepath.Dir(p))} {
		if di, err := os.Stat(d); err != nil || di.Mode().Perm() != 0o700 {
			t.Fatalf("%s: %v, %v; want 0700", d, di, err)
		}
	}
	old := fi.ModTime()
	time.Sleep(20 * time.Millisecond)
	if p2, err := ready(tmp, b, s); err != nil || p2 != p {
		t.Fatalf("again: %s, %v", p2, err)
	}
	if fi, _ := os.Stat(p); !fi.ModTime().Equal(old) {
		t.Fatal("written again, though the same program was there")
	}
	if ents, _ := os.ReadDir(filepath.Dir(p)); len(ents) != 1 {
		t.Fatalf("left %d files beside the program", len(ents))
	}
}

// A folder another user could write, or a link where the folder goes, is
// never a place to run a program from: someone who can write it could put
// their own program there under magpie's name.
func TestReadyRefusesFoldersNotOwn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no exec on Windows")
	}
	b, s := fakeBin("x")
	root := func(tmp string) string { return filepath.Join(tmp, "magpie-helper-"+itoa(os.Getuid())) }

	tmp := t.TempDir()
	if err := os.Mkdir(root(tmp), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root(tmp), 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := ready(tmp, b, s); err == nil {
		t.Error("ran from a folder anyone can write")
	}

	tmp = t.TempDir()
	if err := os.Symlink(t.TempDir(), root(tmp)); err != nil {
		t.Fatal(err)
	}
	if _, err := ready(tmp, b, s); err == nil {
		t.Error("ran from a folder reached through a link")
	}

	tmp = t.TempDir()
	if err := os.MkdirAll(filepath.Join(root(tmp), s[:16]), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root(tmp), s[:16]), 0o770); err != nil {
		t.Fatal(err)
	}
	if _, err := ready(tmp, b, s); err == nil {
		t.Error("ran from a build's folder its group can write")
	}

	// a program of another size there is another build's: written over
	tmp = t.TempDir()
	dir := filepath.Join(root(tmp), s[:16])
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "magpie"), []byte("short"), 0o500); err != nil {
		t.Fatal(err)
	}
	p, err := ready(tmp, b, s)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != string(b) {
		t.Fatalf("kept %q", got)
	}
}

// Another build's program is removed a day after it was written, and
// this build's is kept.
func TestReadyDropsStaleBuilds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no exec on Windows")
	}
	tmp := t.TempDir()
	oldB, oldS := fakeBin("old")
	newB, newS := fakeBin("new")
	recentB, recentS := fakeBin("recent")
	po, err := ready(tmp, oldB, oldS)
	if err != nil {
		t.Fatal(err)
	}
	pr, err := ready(tmp, recentB, recentS)
	if err != nil {
		t.Fatal(err)
	}
	long := time.Now().Add(-staleAfter - time.Hour)
	if err := os.Chtimes(filepath.Dir(po), long, long); err != nil {
		t.Fatal(err)
	}
	pn, err := ready(tmp, newB, newS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(po)); !os.IsNotExist(err) {
		t.Errorf("a day-old build kept: %v", err)
	}
	for _, p := range []string{pr, pn} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

// The small program is the two helpers and magpie's own MCP servers alone:
// none of the app's packages, whose inits each helper ran for nothing (2.2
// MB of heap, 424 inits), are linked into it, nor proc, whose settings
// brought catalog, redact and edit with them (1.5 MB of program, 21
// inits): tuidrive runs the agent and reads its memory through proc/bare.
// It links 15 of magpie's packages, itself among them; netguard, which
// tuitools' callback asks in a test (#11299), brings none and nothing the
// net package doesn't; mcpnap, the wait of a server no one asks anything,
// brings none either. Five are the MCP servers' (ownmcp, mcprelay,
// localkey, gitdir and uncpath): small ones that import none of magpie's
// others, so a waiting mcp-helper holds what it held without them.
func TestSmallProgramLinksNoApp(t *testing.T) {
	if testing.Short() {
		t.Skip("go list")
	}
	if runtime.GOOS == "windows" {
		t.Skip("no small program is built for Windows")
	}
	cmd := exec.Command("go", "list", "-deps", "./cmd")
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off", "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	ours := 0
	for l := range strings.Lines(string(out)) {
		l = strings.TrimSpace(l)
		// the tool server's callback is plain HTTP to this computer, by
		// hand (tuitools' wire.go): net/http and TLS ran 38 more inits
		if l == "net/http" || l == "crypto/tls" {
			t.Errorf("the small program links %s", l)
		}
		// its 36 random bytes come from /dev/urandom (tuitools'
		// random.go): crypto/rand brought its FIPS generator and
		// math/big
		if l == "crypto/rand" || l == "math/big" {
			t.Errorf("the small program links %s", l)
		}
		if !strings.HasPrefix(l, "github.com/yetone/magpie") {
			continue
		}
		ours++
		for _, lib := range []string{"/internal/proc", "/internal/settings", "/internal/catalog", "/internal/redact"} {
			if l == "github.com/yetone/magpie"+lib {
				t.Errorf("the small program links %s", l)
			}
		}
		for _, app := range []string{"/internal/cli", "/internal/gui", "/internal/gateway", "/internal/provider", "/internal/agent", "/internal/plugin", "/internal/usage", "/internal/sessions"} {
			if l == "github.com/yetone/magpie"+app || strings.HasPrefix(l, "github.com/yetone/magpie"+app+"/") {
				t.Errorf("the small program links %s", l)
			}
		}
	}
	if ours > 15 {
		t.Errorf("the small program links %d of magpie's packages:\n%s", ours, out)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
