// Package gitdir reads which git repository a folder is in from the files
// git keeps there, and names the project it is (a project's memories are
// kept under that name). No git process is started.
//
// It stands apart from internal/gitrepo, internal/provider and
// internal/memory, which hand it on, because the small helper program
// (internal/helperexe) reads the same project for `magpie mcp memory`: it
// imports nothing of magpie's but uncpath.
package gitdir

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/yetone/magpie/internal/uncpath"
)

// Project is a repository or folder memories are kept for (internal/memory
// saves it as JSON).
type Project struct {
	Key   string   `json:"key"`
	Name  string   `json:"name"`
	Roots []string `json:"roots,omitempty"`
}

// ProjectOf is the project a folder belongs to: the git repository it is
// in, keyed by its origin remote (host/owner/repo), so every clone and
// worktree of one repository is one project; a repository with no remote
// by its main folder; a folder outside any repository by itself. nil for
// no folder.
func ProjectOf(dir string) *Project {
	dir = strings.TrimSpace(dir)
	if dir == "" || !filepath.IsAbs(dir) {
		return nil
	}
	dir = filepath.Clean(dir)
	// a .git that can't be read is taken for the repository with nothing
	// read from it
	root, common, _ := Root(dir)
	if root == "" {
		return &Project{Key: "dir:" + filepath.ToSlash(dir), Name: filepath.Base(dir), Roots: []string{dir}}
	}
	if u, _ := Origin(filepath.Join(common, "config")); u != "" {
		if key := RemoteKey(u); key != "" {
			return &Project{Key: key, Name: Name(key), Roots: []string{root}}
		}
	}
	// a repository with no remote is its main checkout's folder: a
	// worktree's common git folder is <main>/.git
	main := root
	if filepath.Base(common) == ".git" {
		main = filepath.Dir(common)
	}
	return &Project{Key: "dir:" + filepath.ToSlash(main), Name: filepath.Base(main), Roots: []string{root}}
}

// Root is the folder holding the .git git finds from dir, and the folder
// that holds its repository's config (At: a linked worktree's
// common one): "" when dir isn't in a repository. A .git git doesn't take,
// an empty folder say, is passed over as git passes it over; a .git file
// that names no repository ends the walk in none, as git stops there. A
// .git that can't be read ends the walk at its folder, with the error: no
// repository further up is guessed at.
func Root(dir string) (root, common string, err error) {
	for d := dir; ; {
		p := filepath.Join(d, ".git")
		switch git, common, err := At(p); {
		case err != nil:
			return d, p, err
		case git == "no":
			return "", "", nil
		case git == "yes":
			return d, common, nil
		}
		up := filepath.Dir(d)
		if up == d {
			return "", "", nil
		}
		d = up
	}
}

// Origin is the url of [remote "origin"] in a git config file, else of the
// first remote it has; "" with none.
func Origin(config string) (string, error) {
	b, err := File(config)
	if err != nil {
		return "", err
	}
	section, first, origin := "", "", ""
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			section = strings.ToLower(strings.Join(strings.Fields(strings.Trim(line, "[]")), " "))
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || !strings.HasPrefix(section, "remote ") || strings.ToLower(strings.TrimSpace(k)) != "url" {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"`)
		if first == "" {
			first = v
		}
		if section == `remote "origin"` && origin == "" {
			origin = v
		}
	}
	if origin != "" {
		return origin, nil
	}
	if first == "" {
		return "", sc.Err()
	}
	return first, nil
}

// RemoteKey is a git remote's address as a project key, the same for each
// way of writing it: https://github.com/a/b.git, git@github.com:a/b and
// ssh://git@github.com/a/b all are github.com/a/b. "" for a local path.
// Memories are kept under it, so what it answers for an address stays;
// gitrepo.Key is the one for what leaves this computer.
func RemoteKey(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	if i := strings.Index(u, "://"); i >= 0 {
		scheme := strings.ToLower(u[:i])
		if scheme == "file" {
			return ""
		}
		u = u[i+3:]
		if at := strings.LastIndex(strings.SplitN(u, "/", 2)[0], "@"); at >= 0 {
			u = u[at+1:]
		}
		host, path, _ := strings.Cut(u, "/")
		if h, _, ok := strings.Cut(host, ":"); ok {
			host = h // a port
		}
		u = host + "/" + path
	} else if host, path, ok := strings.Cut(u, ":"); ok && !strings.Contains(host, "/") && len(host) > 1 {
		// scp-like: [user@]host:path (a one-letter host is a Windows drive)
		if at := strings.LastIndex(host, "@"); at >= 0 {
			host = host[at+1:]
		}
		u = host + "/" + strings.TrimPrefix(path, "/")
	} else {
		return ""
	}
	u = strings.TrimSuffix(strings.TrimRight(u, "/"), ".git")
	host, path, _ := strings.Cut(u, "/")
	if host == "" || path == "" {
		return ""
	}
	return strings.ToLower(host) + "/" + path
}

// Name is a key's repository, without the host and owner.
func Name(key string) string {
	key = strings.TrimRight(key, "/")
	return key[strings.LastIndex(key, "/")+1:]
}

// At is what the .git at path is to git's own search for a repository
// (repo_discovery_find_dir in git 2.56's setup.c): "yes" for a folder git
// takes for a repository (gitDir), or a file naming one ("gitdir: …", as
// a linked worktree's or a submodule's is), with the folder that holds
// the repository's config, objects and refs; "no" for any other file,
// where git stops with "not a git repository"; "" for nothing to go by,
// no .git or a folder git passes over. An error is a .git it couldn't
// read, or one that leads to a stranger's computer (uncpath.LedAway).
func At(path string) (git, common string, err error) {
	fi, err := os.Stat(path)
	if absent(err) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if fi.IsDir() {
		if common, err = gitDir(path); common == "" {
			return "", "", err
		}
		return "yes", common, nil
	}
	if !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return "no", "", nil
	}
	b, err := File(path)
	if err != nil {
		return "", "", err
	}
	to, ok := strings.CutPrefix(strings.TrimRight(string(b), "\r\n"), "gitdir: ")
	if !ok || to == "" {
		return "no", "", nil
	}
	if why := uncpath.LedAway(to, path); why != "" {
		return "", "", fmt.Errorf("%s: magpie %s", path, why)
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(filepath.Dir(path), to)
	}
	switch common, err = gitDir(to); {
	case err != nil:
		return "", "", err
	case common == "":
		return "no", "", nil
	}
	return "yes", common, nil
}

// fileMost is the longest file of git's own that File reads: the ones
// magpie looks in are a line or a few KB.
const fileMost = 4 << 20

// File reads one of git's small files in a folder somebody else may have
// made, and nothing that isn't a file: opening a pipe, which an archive can
// carry, waits for ever for somebody to write in it, and a link to a device
// has no end.
func File(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > fileMost {
		return nil, fmt.Errorf("%s isn't one of git's files", path)
	}
	return os.ReadFile(path)
}

// gitDir is the folder that holds the repository dir is the git directory
// of, as git takes one (is_git_directory): a HEAD git takes (gitHead), and
// objects and refs folders in the folder its commondir names when it has
// one (a linked worktree's), else in dir. "" when git doesn't take dir for
// one.
func gitDir(dir string) (string, error) {
	if ok, err := gitHead(filepath.Join(dir, "HEAD")); !ok {
		return "", err
	}
	common := dir
	switch b, err := File(filepath.Join(dir, "commondir")); {
	case err == nil:
		common = strings.TrimRight(string(b), "\r\n")
		if why := uncpath.LedAway(common, dir); why != "" {
			return "", fmt.Errorf("%s: magpie %s", filepath.Join(dir, "commondir"), why)
		}
		if !filepath.IsAbs(common) {
			common = filepath.Join(dir, common)
		}
	case !absent(err):
		return "", err
	}
	for _, sub := range []string{"objects", "refs"} {
		fi, err := os.Stat(filepath.Join(common, sub))
		if absent(err) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		if !fi.IsDir() {
			return "", nil
		}
	}
	return common, nil
}

// gitHead is whether the HEAD at path is one git takes
// (validate_headref): a link into refs/, or a file that starts with
// "ref: refs/" or with a commit's id. A link's target is read with
// Windows' separator as "/": Windows keeps "refs\heads\main" for a link
// made to "refs/heads/main" (Go's os.Symlink writes it so), and Git for
// Windows takes it (#4446). Elsewhere a "\" is a name's own letter, and
// git doesn't take such a link, so neither is it taken here.
func gitHead(path string) (bool, error) {
	fi, err := os.Lstat(path)
	if absent(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 {
		to, err := os.Readlink(path)
		return strings.HasPrefix(filepath.ToSlash(to), "refs/"), err
	}
	if !fi.Mode().IsRegular() {
		return false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 255))
	if err != nil {
		return false, err
	}
	if ref, ok := bytes.CutPrefix(b, []byte("ref:")); ok && bytes.HasPrefix(bytes.TrimLeft(ref, " \t\n\v\f\r"), []byte("refs/")) {
		return true, nil
	}
	if len(b) < 40 {
		return false, nil
	}
	_, err = hex.DecodeString(string(b[:40]))
	return err == nil, nil
}

// absent is whether err says a path isn't there, rather than that it
// couldn't be read.
func absent(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}
