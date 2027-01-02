//go:build !windows

package appdir

import (
	"os"
	"syscall"
)

// KeepPrivate makes magpie's own folders, its config and its cache, their
// user's alone to open. The config holds MCP servers' tokens, providers'
// keys, chats' titles and usage, and was made 0755 like any other folder,
// with some of its files 0644: on a Mac every home folder may be entered by
// every account's group, so another account on the computer read them. The
// cache names accounts and files, and holds the words said in every session
// (sessions.SaidPath). A group a folder was given, one that isn't the
// user's own, keeps what it had. A folder that isn't there yet, or isn't
// this user's, is left as it is.
func KeepPrivate() {
	keepPrivate(Config())
	keepPrivate(Cache())
}

func keepPrivate(dir string) {
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return
	}
	was := st.Mode() & (os.ModePerm | os.ModeSetgid | os.ModeSticky)
	mode := was &^ 0o007
	if sys, ok := st.Sys().(*syscall.Stat_t); !ok || int(sys.Gid) == os.Getgid() {
		mode &^= 0o070
	}
	if mode != was {
		_ = os.Chmod(dir, mode)
	}
}

// makePrivate makes dir, the folder magpie's own are moved into. The ones
// in it keep the modes they had, which KeepPrivate sees to.
func makePrivate(dir string) error { return os.MkdirAll(dir, 0o755) }
