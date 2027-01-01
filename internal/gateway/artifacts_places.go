package gateway

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/uncpath"
)

// Where the artifact tools read and write files for the agent that calls
// them. An agent often runs in a sandbox that holds its own writes to its
// folder, and magpie doesn't: a tool that wrote wherever it was told would
// be the way out of that sandbox (a page read into ~/.ssh or .git/hooks).

// spelledPath is p with "~" and a file:// address read.
func spelledPath(p string) string {
	p = strings.TrimSpace(p)
	if strings.HasPrefix(p, "~/") || p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[1:])
		}
	}
	if strings.HasPrefix(p, "file://") {
		if ds := rootDirs([]string{p}); len(ds) == 1 {
			p = ds[0]
		}
	}
	return p
}

// realPath is where p is with every link in it followed. The part of it
// that isn't there yet is kept as written.
func realPath(p string) (string, error) {
	p = filepath.Clean(p)
	rest := ""
	for at := p; ; {
		real, err := filepath.EvalSymlinks(at)
		if err == nil {
			return filepath.Join(real, rest), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if _, err := os.Lstat(at); err == nil {
			return "", fmt.Errorf("%s is a link to nothing", at)
		}
		up := filepath.Dir(at)
		if up == at {
			return p, nil
		}
		rest, at = filepath.Join(filepath.Base(at), rest), up
	}
}

// under is p's path inside dir, when it is in it (or is it).
func under(dir, p string) (string, bool) {
	rel, err := filepath.Rel(dir, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// hiddenPart is the first name in rel that starts with a dot: .git, .ssh,
// .config, .vscode.
func hiddenPart(rel string) string {
	for _, s := range strings.Split(filepath.ToSlash(rel), "/") {
		if len(s) > 1 && s[0] == '.' && s != ".." {
			return s
		}
	}
	return ""
}

// systemHome is whether p is in the folder of the user's home that apps
// and the system keep their own files in.
func systemHome(p string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	if rel, ok := under(home, p); ok {
		first, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
		if slices.ContainsFunc(appHomes(), func(n string) bool { return strings.EqualFold(first, n) }) {
			return true
		}
	}
	var dirs []string
	for _, n := range appHomes() {
		dirs = append(dirs, filepath.Join(home, n))
	}
	return inFolder(p, dirs...)
}

// inFolder is whether p is one of dirs or in one, by what the folders are
// on the disk and not by how p is spelled: /USERS/me/Library and
// /System/Volumes/Data/Users/me/Library are the same folder on a Mac as
// /Users/me/Library is, and no link is followed to get there.
func inFolder(p string, dirs ...string) bool {
	var are []os.FileInfo
	for _, d := range dirs {
		if _, ok := under(d, p); ok {
			return true
		}
		if fi, err := os.Stat(d); err == nil {
			are = append(are, fi)
		}
	}
	for at := filepath.Clean(p); len(are) > 0; at = filepath.Dir(at) {
		if fi, err := os.Stat(at); err == nil && slices.ContainsFunc(are, func(d os.FileInfo) bool { return os.SameFile(d, fi) }) {
			return true
		}
		if filepath.Dir(at) == at {
			break
		}
	}
	return false
}

// appHomes are the folders of the user's home, not hidden by their name,
// that apps and the system keep their own files in.
func appHomes() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"Library"}
	case "windows":
		return []string{"AppData"}
	case "linux":
		return []string{"snap"}
	}
	return nil
}

// homeIn is whether dir is the user's home, or a folder the home is in
// (/, /Users). Folders are compared as what they are on the disk, so
// neither a link nor another spelling makes one pass for a project's.
func homeIn(dir string) (is, above bool) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false, false
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return false, false
	}
	homes := []string{filepath.Clean(home)}
	if real, err := filepath.EvalSymlinks(home); err == nil && real != homes[0] {
		homes = append(homes, real)
	}
	for _, h := range homes {
		for at := h; ; at = filepath.Dir(at) {
			if hi, err := os.Stat(at); err == nil && os.SameFile(fi, hi) {
				return at == h, at != h
			}
			if filepath.Dir(at) == at {
				break
			}
		}
	}
	return false, false
}

// artifactTempDirs are the temporary folders out_dir may be in; a variable
// for the tests, whose own folders are all in them.
var artifactTempDirs = func() []string {
	dirs := []string{os.TempDir()}
	if runtime.GOOS != "windows" {
		dirs = append(dirs, "/tmp")
	}
	return dirs
}

// outDir is the folder out_dir names, made when it isn't there. It is in
// the folder the caller works in, or in the temporary folder, once every
// link in it is followed, and no name in it past that folder is hidden.
func (c *artifactCaller) outDir(raw string) (*artifactOut, error) {
	if c == nil || c.away() {
		return nil, errors.New("out_dir writes files on magpie's computer and is not available to remote callers")
	}
	p := spelledPath(raw)
	if p == "" {
		return nil, errors.New("out_dir cannot be empty")
	}
	// before its links are followed, which opens it
	if why := uncpath.Refusal(p); why != "" {
		return nil, errors.New("magpie " + why)
	}
	own := c.dirs()
	if !filepath.IsAbs(p) {
		if len(own) == 0 {
			return nil, fmt.Errorf("%s: give an absolute path; the folder you work in isn't known here", p)
		}
		p = filepath.Join(own[0], p)
	}
	real, err := realPath(p)
	if err != nil {
		return nil, err
	}
	hidden := ""
	for _, b := range slices.Concat(own, artifactTempDirs()) {
		if b == "" || !filepath.IsAbs(b) {
			continue
		}
		if b, err = filepath.EvalSymlinks(b); err != nil || filepath.Dir(b) == b {
			continue // not there, or the whole disk: no folder of the caller's
		}
		rel, ok := under(b, real)
		if !ok {
			continue
		}
		if h := hiddenPart(rel); h != "" {
			hidden = h
			continue
		}
		if systemHome(real) && !systemHome(b) {
			continue
		}
		root, err := os.OpenRoot(b)
		if err != nil {
			return nil, err
		}
		defer root.Close()
		if rel != "." {
			if err := root.MkdirAll(rel, 0o700); err != nil {
				return nil, fmt.Errorf("%s: %w", p, err)
			}
		}
		in, err := root.OpenRoot(rel)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		return &artifactOut{root: in, at: p}, nil
	}
	if hidden != "" {
		return nil, fmt.Errorf("%s is in %s: nothing is written to a hidden folder. Pick another out_dir", p, hidden)
	}
	where := "the temporary folder (" + os.TempDir() + ")"
	if len(own) > 0 {
		where = "the folder you work in (" + own[0] + ") or " + where
	}
	return nil, fmt.Errorf("%s: out_dir is a folder in %s. Pick one there, and copy the files on yourself", p, where)
}

// artifactOut is a folder a tool writes files to (out_dir). What it
// writes stays in it, whatever links are there.
type artifactOut struct {
	root *os.Root
	at   string
}

func (o *artifactOut) Close() {
	if o != nil {
		o.root.Close()
	}
}

// write puts body at name, a slash path, and says where it is. A file
// already there is left alone, and said, unless it holds body already or
// again is set: a file magpie names itself, written anew at each call.
func (o *artifactOut) write(name string, body []byte, again bool) (string, error) {
	rel := filepath.FromSlash(name)
	at := filepath.Join(o.at, rel)
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%s: not a file's path in %s", name, o.at)
	}
	if h := hiddenPart(rel); h != "" {
		return "", fmt.Errorf("%s: a hidden name (%s) isn't written", name, h)
	}
	if d := filepath.Dir(rel); d != "." {
		if err := o.root.MkdirAll(d, 0o700); err != nil {
			return "", err
		}
	}
	if fi, err := o.root.Lstat(rel); err == nil {
		if again && !fi.IsDir() {
			if err := o.root.Remove(rel); err != nil {
				return "", err
			}
		} else if fi.Mode().IsRegular() && fi.Size() == int64(len(body)) {
			if b, err := o.root.ReadFile(rel); err == nil && bytes.Equal(b, body) {
				return at, nil
			}
		}
	}
	f, err := o.root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("%s is already there, and isn't written over. Pass another out_dir, or remove it first", at)
	}
	if err != nil {
		return "", err
	}
	_, err = f.Write(body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return at, err
}

// farPrivate is why an agent on another computer isn't given the file at
// p, an absolute path here, or nil. It may name a file in a folder mounted
// into both computers, and holds a gateway key for that, not the user's
// account: what the system, the user's apps and magpie keep here (sign-ins,
// keys, settings) is never such a folder.
func farPrivate(p string) error {
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return err
	}
	no := fmt.Errorf("%s isn't given to an agent on another computer or in another container: it is hidden, or in a folder the system, an app or magpie keeps its own files in. "+
		"Put the file in a folder mounted into both, or pass the page itself as html and its files as {\"text\": …} or {\"base64\": …}", p)
	if privatePlace(real) {
		return no
	}
	return nil
}

// herePrivate is why the file at p isn't read for an agent on this
// computer, or nil. magpie reads it with the user's own rights, whatever
// the agent's own sandbox or rules hold it to, and a page can send what it
// holds anywhere: a key or a sign-in the agent may not read itself isn't
// read for it. What is in a folder the agent works in, or in the
// temporary folder, it has already. Elsewhere a hidden file or one of an
// app's is left alone, unless it is what pages are made of: agents keep
// the pages and pictures they make in hidden folders of their own.
func (c *artifactCaller) herePrivate(p string) error {
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return err
	}
	if pageFile(real) || !privatePlace(real) || cloudDocument(real) {
		return nil
	}
	for _, b := range slices.Concat(c.dirs(), artifactTempDirs()) {
		if b == "" || !filepath.IsAbs(b) {
			continue
		}
		if b, err = filepath.EvalSymlinks(b); err != nil {
			continue
		}
		if home, above := homeIn(b); home || above {
			continue // every key the user has is in it
		}
		if _, ok := under(b, real); ok {
			return nil
		}
	}
	return fmt.Errorf("%s isn't read for a page: it is hidden, or in a folder the system, an app or magpie keeps its own files in. "+
		"If it belongs in the page, copy it into the folder you work in and pass that, or pass what it says as {\"text\": …} or {\"base64\": …}", p)
}

// pageFile is whether p is a kind of file a page is made of: markup, a
// script, a style, a font, a picture, a model, sound or video. The kinds
// are named here: the system's own table differs from one to the next.
func pageFile(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".html", ".htm", ".css", ".js", ".mjs", ".wasm", ".pdf",
		".woff", ".woff2", ".ttf", ".otf",
		".svg", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".heic", ".ico", ".bmp", ".glb", ".gltf",
		".mp3", ".m4a", ".aac", ".wav", ".ogg", ".flac", ".mp4", ".m4v", ".mov", ".webm":
		return true
	}
	return false
}

// cloudDocument is whether p is one of the user's own documents, in
// iCloud Drive or another cloud drive macOS keeps under ~/Library.
func cloudDocument(p string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || runtime.GOOS != "darwin" {
		return false
	}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	for _, d := range []string{"Mobile Documents", "CloudStorage"} {
		if rel, ok := under(filepath.Join(home, "Library", d), p); ok {
			return hiddenPart(rel) == ""
		}
	}
	return false
}

// privatePlace is whether real, a path with its links followed, is hidden
// or in a folder the system, the user's apps or magpie keep their own
// files in.
func privatePlace(real string) bool {
	if hiddenPart(real) != "" || systemHome(real) {
		return true
	}
	var dirs []string
	for _, d := range farPrivateDirs() {
		if d == "" || !filepath.IsAbs(d) {
			continue
		}
		if r, err := filepath.EvalSymlinks(d); err == nil {
			d = r
		}
		dirs = append(dirs, d)
	}
	return inFolder(real, dirs...)
}

func farPrivateDirs() []string {
	dirs := []string{appdir.Config()}
	for _, k := range []string{"XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "ProgramData", "SystemRoot"} {
		dirs = append(dirs, os.Getenv(k))
	}
	if runtime.GOOS != "windows" {
		dirs = append(dirs, "/etc", "/proc", "/sys", "/dev", "/run/secrets", "/run/user", "/run/credentials", "/run/systemd", "/boot", "/var/lib", "/var/db", "/var/log", "/var/spool", "/Library", "/System")
	}
	return dirs
}
