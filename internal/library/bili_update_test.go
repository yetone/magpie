package library

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

// fakeBiliLatest stands in for npm: each read answers the next of says
// ("" for a failed read), and reads counts them. The kept answer starts
// empty and goes back to empty after the test.
func fakeBiliLatest(t *testing.T, says ...string) *int {
	t.Helper()
	reads := 0
	prev := biliNPMLatest
	biliNPMLatest = func() (string, error) {
		reads++
		if len(says) == 0 {
			t.Fatal("npm read more often than the test expects")
		}
		s := says[0]
		says = says[1:]
		if s == "" {
			return "", errors.New("registry unreachable")
		}
		return s, nil
	}
	forget := func() {
		biliLatest.Lock()
		biliLatest.v, biliLatest.next = "", time.Time{}
		biliLatest.Unlock()
	}
	forget()
	t.Cleanup(func() { biliNPMLatest = prev; forget() })
	return &reads
}

// expire lets the next BiliLatest read npm again.
func expireBiliLatest() {
	biliLatest.Lock()
	biliLatest.next = time.Time{}
	biliLatest.Unlock()
}

// TestBiliLatestUnknownAndKept: a failed read is unknown, not "up to date",
// and isn't tried again for fifteen minutes; a good one is kept for hours,
// and a later failure keeps it rather than forgetting the newer version.
func TestBiliLatestUnknownAndKept(t *testing.T) {
	reads := fakeBiliLatest(t, "", "0.1.218", "", "v0.1.219")
	if v := BiliLatest(); v != "" {
		t.Fatalf("a failed read said %q", v)
	}
	if v := BiliLatest(); v != "" || *reads != 1 {
		t.Fatalf("after a failure: %q, %d reads (a poll must not ask npm again)", v, *reads)
	}
	expireBiliLatest()
	for range 5 {
		if v := BiliLatest(); v != "0.1.218" {
			t.Fatalf("latest %q", v)
		}
	}
	if *reads != 2 {
		t.Fatalf("%d reads: each poll asked npm", *reads)
	}
	biliLatest.Lock()
	kept := time.Until(biliLatest.next)
	biliLatest.Unlock()
	if kept < 5*time.Hour {
		t.Fatalf("a good answer kept for %s", kept)
	}
	expireBiliLatest()
	if v := BiliLatest(); v != "0.1.218" {
		t.Fatalf("a failure after a good read said %q", v)
	}
	expireBiliLatest()
	if v := BiliLatest(); v != "0.1.219" {
		t.Fatalf("a v-prefixed version read as %q", v)
	}
}

// TestBiliCheckLatest: an installed bili gets npm's latest; none is asked
// for with no bili or no version it said, nor for a bili the user set to
// another dist-tag, which npm's latest says nothing of.
func TestBiliCheckLatest(t *testing.T) {
	h := sandbox(t)
	for _, k := range []string{"BILI_CONFIG_FILE", "ACP_UPDATE_TAG"} {
		t.Setenv(k, "")
	}
	reads := fakeBiliLatest(t, "0.1.218")
	v := &BiliView{}
	v.CheckLatest()
	(&BiliView{Path: "/x/bili"}).CheckLatest()
	if v.Latest != "" || *reads != 0 {
		t.Fatalf("no bili: latest %q, %d reads", v.Latest, *reads)
	}
	v = &BiliView{Path: "/x/bili", Version: "0.1.213"}
	v.CheckLatest()
	if v.Latest != "0.1.218" {
		t.Fatalf("latest %q", v.Latest)
	}
	write(t, filepath.Join(h, ".config", "billion-context", "billion-context.json"), "{\n  // the beta channel\n  \"updateTag\": \"next\"\n}\n")
	v = &BiliView{Path: "/x/bili", Version: "0.1.213"}
	v.CheckLatest()
	if v.Latest != "" {
		t.Fatalf("a bili on the next tag offered npm's latest %q", v.Latest)
	}
	t.Setenv("ACP_UPDATE_TAG", "latest")
	v.CheckLatest()
	if v.Latest != "0.1.218" {
		t.Fatalf("the variable bili takes first: latest %q", v.Latest)
	}
}

// scriptBili is a bili at ~/.local/bin that says the version in a file,
// and whose update writes the version it is given there, saying what it
// was run with in seen; fail is what its update says instead, exiting 1,
// and noop has it exit 0 with the version as it was.
func scriptBili(t *testing.T, h, fail string) (bin, seen string) {
	t.Helper()
	bin = filepath.Join(h, ".local", "bin", "bili")
	ver, seen := filepath.Join(h, "bili-ver"), filepath.Join(h, "seen")
	write(t, ver, "0.1.213 (4d2382bd5)\n")
	update := `echo "$*|$BILI_UPDATE_REGISTRY|$HTTPS_PROXY" > ` + seen + `
echo "$2 (abc12345)" > ` + ver + `
echo "Installed $2. Restart bili to finish."`
	if fail == "noop" {
		update = `echo "$*|$BILI_UPDATE_REGISTRY|$HTTPS_PROXY" > ` + seen + `
echo "a newer bili is held back by policy"`
	} else if fail != "" {
		update = `echo "$*|$BILI_UPDATE_REGISTRY|$HTTPS_PROXY" > ` + seen + `
echo "` + fail + `" >&2
exit 1`
	}
	testenv.Program(t, bin, `#!/bin/sh
case "$1" in
--version) /bin/cat `+ver+`;;
plugin) printf 'agent  status         version  updates via\npi     not installed  -        -\n';;
update) `+update+`;;
esac
`)
	prev := biliPath
	biliPath = func() string { return bin }
	t.Cleanup(func() { biliPath = prev })
	return bin, seen
}

// updateEnv clears what the machine's environment would say of the
// registry and proxy, and sets magpie's registry and plugin downloads'
// proxy as a user in China might.
func updateEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "npm_config_registry", "NPM_CONFIG_REGISTRY", "BILI_UPDATE_REGISTRY", "BILI_CONFIG_FILE", "ACP_UPDATE_TAG"} {
		t.Setenv(k, "")
	}
	if _, err := plugin.SetRegistry("https://registry.npmmirror.com/"); err != nil {
		t.Fatal(err)
	}
	s := settings.Load()
	s.Proxy = "http://127.0.0.1:8899"
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(proc.Forget)
}

// TestUpdateBiliRunsBilisOwnUpdate: Upgrade runs `bili update <npm's
// latest>` with the bili the tab found (so it lands in that bili's own
// folder, under whatever prefix it was installed with), through plugin
// downloads' proxy and the registry magpie read the version from; the
// tab then shows the new version, with nothing newer to offer.
func TestUpdateBiliRunsBilisOwnUpdate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake bili is a shell script")
	}
	h := sandbox(t)
	updateEnv(t)
	fakeBiliLatest(t, "0.1.218")
	_, seen := scriptBili(t, h, "")
	before := ReadBili()
	before.CheckLatest()
	if before.Version != "0.1.213" || before.Latest != "0.1.218" {
		t.Fatalf("before: version %q, latest %q", before.Version, before.Latest)
	}
	v, err := UpdateBili()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(read(t, seen)); got != "update 0.1.218|https://registry.npmmirror.com|http://127.0.0.1:8899" {
		t.Fatalf("bili ran with args|registry|proxy %q", got)
	}
	if v.Version != "0.1.218" || v.Latest != "0.1.218" {
		t.Fatalf("after: version %q, latest %q", v.Version, v.Latest)
	}
}

// TestUpdateBiliKeepsBilisRegistry: a registry the user gave bili itself,
// in its variable or billion-context.json, is the one it updates from.
func TestUpdateBiliKeepsBilisRegistry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake bili is a shell script")
	}
	for _, tc := range []struct{ name, env, file, want string }{
		{"variable", "https://bili.corp.example", "", "https://bili.corp.example"},
		{"file", "", "{\"update\": {\"registry\": \"https://file.corp.example\"}}", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := sandbox(t)
			updateEnv(t)
			t.Setenv("BILI_UPDATE_REGISTRY", tc.env)
			if tc.file != "" {
				write(t, filepath.Join(h, ".config", "billion-context", "billion-context.json"), tc.file)
			}
			fakeBiliLatest(t, "0.1.218")
			_, seen := scriptBili(t, h, "")
			if _, err := UpdateBili(); err != nil {
				t.Fatal(err)
			}
			got := strings.Split(strings.TrimSpace(read(t, seen)), "|")
			if got[1] != tc.want {
				t.Fatalf("BILI_UPDATE_REGISTRY %q, want %q", got[1], tc.want)
			}
		})
	}
}

// TestUpdateBiliSaysWhyNot: a bili that refuses (one pnpm or another tool
// manages) says why, and the version stays; with npm's latest unknown no
// update runs at all.
func TestUpdateBiliSaysWhyNot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake bili is a shell script")
	}
	h := sandbox(t)
	updateEnv(t)
	why := "bili update: this install is managed by pnpm; a pnpm-global install upgrades via pnpm add -g billion-context@latest"
	_, seen := scriptBili(t, h, why)

	fakeBiliLatest(t, "")
	if _, err := UpdateBili(); err == nil || !strings.Contains(err.Error(), "latest") {
		t.Fatalf("latest unknown: %v", err)
	}
	if got := read(t, seen); got != "" {
		t.Fatalf("bili update ran with the latest unknown: %q", got)
	}

	fakeBiliLatest(t, "0.1.218")
	if _, err := UpdateBili(); err == nil || !strings.Contains(err.Error(), "managed by pnpm") {
		t.Fatalf("refused: %v", err)
	}
	if v := ReadBili(); v.Version != "0.1.213" {
		t.Fatalf("version %q", v.Version)
	}

	// an update that says it is done and changed nothing is no update
	scriptBili(t, h, "noop")
	if _, err := UpdateBili(); err == nil || !strings.Contains(err.Error(), "held back by policy") {
		t.Fatalf("changed nothing: %v", err)
	}
}

// TestUpdateBiliRestartsMagpiesServe: magpie's own bili start runs the
// new version after an update (bili restarts itself only when told to);
// one magpie didn't start is left alone.
func TestUpdateBiliRestartsMagpiesServe(t *testing.T) {
	serve, stop, serving := biliServe, biliStop, biliServing
	t.Cleanup(func() {
		biliServe, biliStop, biliServing = serve, stop, serving
		biliServer.Lock()
		biliServer.cancel = nil
		biliServer.Unlock()
	})
	var ran []string
	biliServing = func() bool { return false }
	biliStop = func() {
		ran = append(ran, "stop")
		biliServer.Lock()
		biliServer.cancel = nil
		biliServer.Unlock()
	}
	biliServe = func(bin string) error { ran = append(ran, "serve "+bin); return nil }

	biliRestartServe("/h/.local/bin/bili")
	if len(ran) != 0 {
		t.Fatalf("a bili start magpie didn't run: %q", ran)
	}
	_, cancel := context.WithCancel(context.Background())
	biliServer.Lock()
	biliServer.cancel = cancel
	biliServer.Unlock()
	biliRestartServe("/h/.local/bin/bili")
	if strings.Join(ran, ",") != "stop,serve /h/.local/bin/bili" {
		t.Fatalf("ran %q", ran)
	}
}

// TestBiliServeKeepsABusyBili: magpie's own bili start that misses a
// health check while it runs is busy, not gone (a fold, a large session
// read on its one thread), and serves the replies in flight through it.
// It was ended and started again, which cut each of them short: an agent
// read "other side closed" (connor_yang on Discord, PI-Desktop through
// bili's /bili/ prefix). It is ended only once it has exited, or has gone
// unanswered past biliDeadAfter.
func TestBiliServeKeepsABusyBili(t *testing.T) {
	sandbox(t)
	serving, wait, dead := biliServing, biliWait, biliDeadAfter
	t.Cleanup(func() {
		biliServing, biliWait, biliDeadAfter = serving, wait, dead
		biliStop()
	})
	biliWait = 2 * time.Second
	ours := func() context.Context {
		ctx, cancel := context.WithCancel(context.Background())
		biliServer.Lock()
		biliServer.cancel = cancel
		biliServer.Unlock()
		return ctx
	}
	missed := 0
	biliServing = func() bool { missed++; return missed > 2 }
	bin := filepath.Join(t.TempDir(), "no-bili")

	// busy for a moment: answers within biliWait
	ctx := ours()
	if err := biliServe(bin); err != nil {
		t.Fatalf("a busy bili start that answered: %v", err)
	}
	if ctx.Err() != nil {
		t.Fatal("magpie ended its own bili start, still running, over a missed health check")
	}

	// busy past biliWait, answered lately: kept, and said
	biliServing = func() bool { return false }
	if err := biliServe(bin); err == nil || !strings.Contains(err.Error(), "running but didn't answer") {
		t.Fatalf("a bili start busy past the wait: %v", err)
	}
	if ctx.Err() != nil {
		t.Fatal("magpie ended its own bili start, answered lately")
	}

	// unanswered past biliDeadAfter: stuck, started again
	biliDeadAfter = 0
	if err := biliServe(bin); err == nil || !strings.Contains(err.Error(), "bili start:") {
		t.Fatalf("a stuck bili start: %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("magpie kept a bili start that went unanswered past biliDeadAfter")
	}

	// exited: started again at once
	biliDeadAfter = time.Hour
	ctx = ours()
	biliServer.Lock()
	biliServer.done = make(chan struct{})
	close(biliServer.done)
	biliServer.Unlock()
	if err := biliServe(bin); err == nil || !strings.Contains(err.Error(), "bili start:") {
		t.Fatalf("an exited bili start: %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("an exited bili start wasn't let go")
	}
}
