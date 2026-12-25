//go:build !windows

package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// ctxLater is keepCtxNode ctxNodeEvery after it last ran.
func ctxLater() {
	ctxNodeSeen.looked = ctxNodeSeen.looked.Add(-2 * ctxNodeEvery)
	ctxNodeSeen.answered = ctxNodeSeen.answered.Add(-2 * ctxNodeEvery)
	keepCtxNode()
}

func ctxKeepHome(t *testing.T, versions ...string) string {
	t.Helper()
	h, _ := ctxNodeHome(t, versions...)
	ctxNodeSeen = ctxNodeLook{}
	t.Cleanup(func() { ctxNodeSeen = ctxNodeLook{} })
	for _, p := range ctxPlaces {
		if _, err := SetCtxMode(p.id, true); err != nil {
			t.Fatal(p.id, err)
		}
	}
	return h
}

func ctxAllRun(t *testing.T, h, node, when string) {
	t.Helper()
	for _, p := range ctxPlaces {
		p.runs(t, h, node)
	}
	if t.Failed() {
		t.Fatal(when)
	}
}

// The Node.js an agent was pointed at is removed: it is picked again, and
// is `node` again once the terminal's will do.
func TestCtxNodePickedAgain(t *testing.T) {
	h := ctxKeepHome(t, "22.22.0", "24.15.0", "26.0.0")
	ctxAllRun(t, h, ctxNodeOf(h, "26.0.0"), "at first the newest")
	keepCtxNode()
	os.RemoveAll(filepath.Dir(filepath.Dir(ctxNodeOf(h, "26.0.0"))))
	keepCtxNode()
	ctxAllRun(t, h, ctxNodeOf(h, "24.15.0"), "with 26 removed")
	// the terminal's becomes 24.15: the path still works, so it stays
	// (Codex would ask to approve the hooks again)
	ctxTerminal(t, h, "24.15.0")
	ctxLater()
	ctxAllRun(t, h, ctxNodeOf(h, "24.15.0"), "with the terminal's the same")
	// its folder goes, and the terminal's is a new one
	ctxPutNode(t, h, "28.0.0")
	ctxTerminal(t, h, "28.0.0")
	os.RemoveAll(filepath.Dir(filepath.Dir(ctxNodeOf(h, "24.15.0"))))
	keepCtxNode()
	ctxAllRun(t, h, "node", "with the terminal's new enough")
	// the terminal's is made an old one, which changes no file here
	keepCtxNode() // one round after the last write
	ctxTerminal(t, h, "22.22.0")
	keepCtxNode()
	ctxAllRun(t, h, "node", "before it is asked again")
	ctxLater()
	ctxAllRun(t, h, ctxNodeOf(h, "28.0.0"), "with the terminal's old again")
}

// No Node.js here will do any more: the files are left as they are.
func TestCtxNodeNoneLeft(t *testing.T) {
	h := ctxKeepHome(t, "22.22.0", "24.15.0")
	os.RemoveAll(filepath.Dir(filepath.Dir(ctxNodeOf(h, "24.15.0"))))
	ctxLater()
	ctxAllRun(t, h, ctxNodeOf(h, "24.15.0"), "with nothing to run on")
}

// An agent that updates context-mode by itself writes its files anew, in a
// new folder: they are seen in the next round.
func TestCtxNodeAfterTheAgentsOwnUpdate(t *testing.T) {
	h := ctxKeepHome(t, "22.22.0", "24.15.0")
	keepCtxNode()
	p := ctxPlaces[0]
	p.dir = strings.Replace(p.dir, "2.2.7", "2.3.0", 1)
	p.put(t, h)
	write(t, filepath.Join(h, ".claude", "plugins", "installed_plugins.json"), `{"version":2,"plugins":{"context-mode@context-mode":[{"scope":"user","version":"2.3.0","installPath":"`+filepath.Join(h, filepath.FromSlash(p.dir))+`"}]}}`)
	q := ctxPlaces[1]
	q.dir = strings.Replace(q.dir, "2.2.12", "2.3.0", 1)
	q.put(t, h)
	keepCtxNode()
	p.runs(t, h, ctxNodeOf(h, "24.15.0"))
	q.runs(t, h, ctxNodeOf(h, "24.15.0"))
}

// A path the user wrote there themselves stays while it works, and so does
// one that is there and doesn't answer: that isn't known to be too old.
func TestCtxNodeKeepsAPathThatWorks(t *testing.T) {
	h := ctxKeepHome(t, "22.22.0", "24.15.0", "26.0.0")
	own := filepath.Join(h, "my node", "bin", "node")
	p := ctxPlaces[0]
	for _, says := range []string{"echo v24.16.0", "exit 1"} {
		testenv.Program(t, own, "#!/bin/sh\n"+says+"\n")
		server, _ := p.said(own)
		_, hooks := p.said(`"` + own + `"`)
		write(t, p.file(h, p.server), server)
		write(t, p.file(h, p.hooks), hooks)
		ctxLater()
		for f, want := range map[string]string{p.server: server, p.hooks: hooks} {
			if b, _ := os.ReadFile(p.file(h, f)); string(b) != want {
				t.Errorf("%q: %s is now\n%s", says, f, b)
			}
		}
	}
	// it is there and too old: that one is picked again
	testenv.Program(t, own, "#!/bin/sh\necho v20.0.0 \n")
	ctxLater()
	p.runs(t, h, ctxNodeOf(h, "26.0.0"))
}

// Codex hands its hooks to the login shell, whose profile can put another
// Node.js before the terminal's (macOS's path_helper, /usr/local/bin).
func TestCtxNodeCodexHookShell(t *testing.T) {
	h, _ := ctxNodeHome(t, "24.15.0", "20.1.0")
	testenv.LoginShell(t, t.TempDir(), []string{filepath.Dir(ctxNodeOf(h, "24.15.0")), filepath.Join(h, "bin")}, []string{filepath.Dir(ctxNodeOf(h, "20.1.0"))})
	for _, p := range ctxPlaces[:2] {
		if _, err := SetCtxMode(p.id, true); err != nil {
			t.Fatal(err)
		}
	}
	ctxPlaces[0].runs(t, h, "node")
	ctxPlaces[1].runs(t, h, ctxNodeOf(h, "24.15.0"))
}

// Pi loads context-mode into its own process, on the terminal's Node.js:
// with an old one it isn't switched on, and says why; off always works.
func TestCtxNodePiRunsTheTerminals(t *testing.T) {
	h, ran := ctxNodeHome(t, "22.22.0", "24.15.0")
	if a, ok := ctxAgentOf(ReadCtxMode(), "pi"); !ok || a.OldNode != "22.22.0" {
		t.Fatalf("Pi %+v, want its Node.js 22.22.0 said", a)
	}
	if a, _ := ctxAgentOf(ReadCtxMode(), "claude"); a.OldNode != "" {
		t.Errorf("Claude Code is pointed at another, but says %q", a.OldNode)
	}
	if _, err := SetCtxMode("pi", true); err == nil || !strings.Contains(err.Error(), "22.22.0") || len(*ran) > 0 {
		t.Errorf("Pi: err %v, ran %v", err, *ran)
	}
	ctxTerminal(t, h, "24.15.0")
	if a, _ := ctxAgentOf(ReadCtxMode(), "pi"); a.OldNode != "" {
		t.Errorf("Pi says %q with the terminal's new enough", a.OldNode)
	}
}

// An extension that is a link to the user's own copy isn't written in.
func TestCtxNodeLeavesALinkedCopy(t *testing.T) {
	h, _ := ctxNodeHome(t, "22.22.0", "24.15.0")
	p := ctxPlaces[3]
	own := p
	own.dir = "src/context-mode"
	own.put(t, h)
	if err := os.MkdirAll(filepath.Join(h, ".gemini", "extensions"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(h, "src", "context-mode"), filepath.Join(h, filepath.FromSlash(p.dir))); err != nil {
		t.Fatal(err)
	}
	ctxNodeSeen = ctxNodeLook{}
	t.Cleanup(func() { ctxNodeSeen = ctxNodeLook{} })
	keepCtxNode()
	own.runs(t, h, "node")
}

// A round where nothing changed asks for no agents and no Node.js.
func TestCtxNodeIdleRound(t *testing.T) {
	h := ctxKeepHome(t, "22.22.0", "24.15.0")
	keepCtxNode()
	keepCtxNode() // sees what the first wrote, if anything
	was := ctxNodeSeen
	var at []time.Time
	for _, p := range ctxPlaces {
		st, err := os.Stat(p.file(h, p.hooks))
		if err != nil {
			t.Fatal(err)
		}
		at = append(at, st.ModTime())
	}
	keepCtxNode()
	if !ctxNodeSeen.answered.Equal(was.answered) || !ctxNodeSeen.looked.Equal(was.looked) {
		t.Error("asked again with nothing changed")
	}
	for i, p := range ctxPlaces {
		if st, _ := os.Stat(p.file(h, p.hooks)); !st.ModTime().Equal(at[i]) {
			t.Error(p.id, "written again")
		}
	}
}
