// Package helperexe carries the helpers an agent a plugin drives starts,
// tui-helper (internal/tuihelper) and the tool server it names
// (mcp-helper, internal/tuitools), as a small program of their own: the
// same code, built alone from ./internal/helperexe/cmd.
//
// Each helper serves one agent's terminal or its tools, and there are as
// many as the agent has turns open (agy-tui keeps up to 32 waiting on a
// tool call). Started as magpie itself, each ran every init of the whole
// app and mapped and dirtied its 125 MB, for code it never runs.
//
// A release build carries the program (-tags packedhelper, the Makefile
// builds it first). The plugin host writes it once to a folder of the
// user's own under the temporary folder and tells plugins its path
// (MAGPIE_HELPER_EXE), which they start the helpers as. Where it can't be
// written or run (a build without it, Windows, a temporary folder mounted
// noexec), or a plugin doesn't know it, the helpers run as magpie, as
// before.
package helperexe

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

// bin is the small program, sum its SHA-256 in hex: both empty in a
// build without -tags packedhelper.
var (
	bin []byte
	sum string
)

// Carried is whether this build carries the small program.
func Carried() bool { return len(bin) > 0 && len(sum) >= 16 }

// staleAfter is how long another build's program is kept beside this
// one's: a magpie of another version may still be running and use it.
const staleAfter = 24 * time.Hour

// ready returns the path of the program under tmp, writing it there
// unless it is there already: tmp/magpie-helper-<uid>/<sum>/magpie. Each
// folder of it must be the user's own and no one else's to write (a
// folder someone else made in a shared /tmp is an error, not a place to
// run a program from).
func ready(tmp string, b []byte, s string) (string, error) {
	if len(b) == 0 || len(s) < 16 {
		return "", errors.New("no helper program in this build")
	}
	root := join(tmp, "magpie-helper-"+strconv.Itoa(os.Getuid()))
	if err := ownDir(root); err != nil {
		return "", err
	}
	dir := join(root, s[:16])
	path := join(dir, "magpie")
	if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() && fi.Size() == int64(len(b)) && ownedByMe(fi) {
		return path, nil
	}
	if err := ownDir(dir); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".magpie-*")
	if err != nil {
		return "", err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o500)
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	dropStale(root, s[:16])
	return path, nil
}

// join is filepath.Join of a folder and a name in it. path/filepath itself
// is left out: Go would set up ninety more of magpie's packages
// before this one, and internal/mcpearly waits for this one.
func join(dir, name string) string {
	const sep = string(os.PathSeparator)
	return strings.TrimRight(dir, sep) + sep + name
}

// ownDir makes dir (0700) unless it is there, and checks it is a folder,
// not a link, the user's own and no one else's to write.
func ownDir(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return errors.New(dir + " is not a folder")
	}
	if fi.Mode().Perm()&0o022 != 0 || !ownedByMe(fi) {
		return errors.New(dir + " is not this user's own")
	}
	return nil
}

// dropStale removes other builds' programs not written in staleAfter. A
// helper running one keeps it until it ends: a file removed under a
// running program is gone only from the folder.
func dropStale(root, keep string) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.Name() == keep || strings.HasPrefix(e.Name(), ".") || !e.IsDir() {
			continue
		}
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > staleAfter {
			_ = os.RemoveAll(join(root, e.Name()))
		}
	}
}
