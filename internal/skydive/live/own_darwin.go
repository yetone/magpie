//go:build darwin && cgo && !nogui

package live

import (
	"context"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/yetone/magpie/internal/farend"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/skydive"
)

// ownApp is the engine that is an app of its own beside exe in magpie.app
// (skydive.Own), "" when this magpie has none, or isn't signed: that engine
// takes orders from a signed magpie alone.
func ownApp(exe string) string { return ownAppOf(exe, farend.Team()) }

func ownAppOf(exe, team string) string {
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	own := filepath.Join(filepath.Dir(filepath.Dir(exe)), skydive.OwnApp)
	if st, err := os.Lstat(own); err != nil || !st.Mode().IsRegular() || team == "" {
		return ""
	}
	return own
}

// Own says the engine is an app of its own, which macOS allows the screen
// and the keys apart from magpie. It stays what it is while magpie runs.
var Own = sync.OnceValue(func() bool {
	exe, err := os.Executable()
	return err == nil && ownApp(exe) != ""
})

// needs are the permissions the engine had as magpie's own, by what tccutil
// calls them. The microphone stays: pages in magpie's windows use it.
var needs = []struct {
	is   skydive.Permission
	name string
}{{skydive.ScreenRecording, "ScreenCapture"}, {skydive.Accessibility, "Accessibility"}}

// old is what OldGrants last found.
var old struct {
	sync.Mutex
	at   time.Time
	is   bool
	back bool // given back: this process goes on reading Screen Recording as it was
}

// OldGrants says magpie itself still may see the screen or use the keys,
// from when the engine was magpie: what magpie starts then may as well.
func OldGrants() bool {
	if !Own() {
		return false
	}
	old.Lock()
	defer old.Unlock()
	if old.back || time.Since(old.at) < 2*time.Second {
		return old.is
	}
	old.at, old.is = time.Now(), false
	for _, n := range needs {
		old.is = old.is || skydive.Allowed(n.is)
	}
	return old.is
}

// tccutil runs macOS's tool that forgets what an app was allowed; tests
// stand in for it.
var tccutil = func(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	b, err := proc.CommandContext(ctx, "/usr/bin/tccutil", args...).CombinedOutput()
	if said := strings.TrimSpace(string(b)); err != nil && said != "" {
		err = errors.New(said)
	}
	return err
}

// GiveBack has macOS forget that magpie itself may see the screen and use
// the keys. The engine's own permissions stay.
func GiveBack() error {
	if !Own() {
		return errors.ErrUnsupported
	}
	return giveBack()
}

func giveBack() error {
	old.Lock()
	defer old.Unlock()
	for _, n := range needs {
		if err := tccutil("reset", n.name, skydive.AppID); err != nil {
			return err
		}
	}
	old.is, old.back = false, true
	return nil
}

// errOtherHome is a magpie that somebody started with another home: its
// settings, and so the model the screen is shown to, are theirs.
var errOtherHome = errors.New("this magpie was started with another home folder than yours")

// spawnOwn starts the engine at exe to answer for itself. Its orders and
// notes go over a pair of sockets made here, which it checks.
func spawnOwn(exe string) (skydive.Process, error) {
	if u, err := user.Current(); err != nil {
		return skydive.Process{}, err
	} else if !sameFolder(u.HomeDir, os.Getenv("HOME")) {
		return skydive.Process{}, errOtherHome
	}
	ours, theirs, err := farend.Pair()
	if err != nil {
		return skydive.Process{}, err
	}
	c := proc.Command(exe)
	c.Env = engineEnviron()
	// as macOS starts an app: in magpie's folder, macOS would ask the user
	// for the engine where that is their Documents or an external drive
	c.Dir = "/"
	p, err := proc.StartOwn(c, theirs)
	theirs.Close()
	if err != nil {
		ours.Close()
		return skydive.Process{}, err
	}
	wait := func() error {
		st, err := p.Wait()
		ours.Close()
		if err == nil && !st.Success() {
			err = errors.New(st.String())
		}
		return err
	}
	return skydive.Process{In: half{ours}, Out: ours, Wait: wait, Kill: func() { _ = p.Kill() }}, nil
}

// half is this side's half of the pair: closed, the engine has read the last
// of its orders, and what it still has to say is read on.
type half struct{ s *os.File }

func (h half) Write(b []byte) (int, error) { return h.s.Write(b) }

func (h half) Close() error {
	c, err := h.s.SyscallConn()
	if err != nil {
		return err
	}
	e := c.Control(func(fd uintptr) { err = syscall.Shutdown(int(fd), syscall.SHUT_WR) })
	return errors.Join(e, err)
}

// sameFolder says two paths are one folder.
func sameFolder(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}
