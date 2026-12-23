package gateway

import (
	"cmp"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/proc"
)

// A desktop page's files (docs/subsystems/artifacts.md, "Native desktop
// bridge"). Below Full a call is held to one of two folders, the page's own
// appdata and, with App, the project: each is opened as an os.Root, so a
// link changed between the check and the call leads nowhere else. Full is
// the whole disk, as the viewer allowed.
const (
	desktopReadMost  = 64 << 20  // bytes a readFile answers at most
	desktopCopyMost  = 512 << 20 // bytes a copy below Full makes at most
	desktopDataMost  = 512 << 20 // bytes a page's appdata holds at most
	desktopDataFiles = 20_000    // and how many files and folders
)

// desktopDisk is where a call reads and writes: an *os.Root, or the disk.
type desktopDisk interface {
	OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error)
	Stat(name string) (fs.FileInfo, error)
	Lstat(name string) (fs.FileInfo, error)
	Mkdir(name string, perm fs.FileMode) error
	MkdirAll(name string, perm fs.FileMode) error
	Remove(name string) error
	RemoveAll(name string) error
	Rename(from, to string) error
	Close() error
}

type wholeDisk struct{}

func (wholeDisk) OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error) {
	return os.OpenFile(name, flag, perm)
}
func (wholeDisk) Stat(name string) (fs.FileInfo, error)        { return os.Stat(name) }
func (wholeDisk) Lstat(name string) (fs.FileInfo, error)       { return os.Lstat(name) }
func (wholeDisk) Mkdir(name string, perm fs.FileMode) error    { return os.Mkdir(name, perm) }
func (wholeDisk) MkdirAll(name string, perm fs.FileMode) error { return os.MkdirAll(name, perm) }
func (wholeDisk) Remove(name string) error                     { return os.Remove(name) }
func (wholeDisk) RemoveAll(name string) error                  { return os.RemoveAll(name) }
func (wholeDisk) Rename(from, to string) error                 { return os.Rename(from, to) }
func (wholeDisk) Close() error                                 { return nil }

// desktopPlace is a path a page gave, where it may be reached.
type desktopPlace struct {
	disk desktopDisk
	name string // the path as disk opens it
	abs  string // and on the computer
	root string // the folder it is held to; "" at Full
	id   string // the artifact, when the folder is its appdata
	// top: it is the page's appdata or the project's folder itself
	top bool
}

func (p *desktopPlace) Close() { p.disk.Close() }

// project is whether p is held to the project's folder.
func (p *desktopPlace) project() bool { return p.root != "" && p.id == "" }

// desktopAt is the place raw names for artifact id at tier, or the answer
// that refuses it. The caller closes it.
func desktopAt(id, filesDir string, tier artifact.DesktopTier, raw string) (*desktopPlace, map[string]any) {
	abs, need, err := artifact.ResolveDesktopPath(id, filesDir, tier, raw)
	if err != nil {
		code := "EPERM"
		if strings.HasPrefix(err.Error(), "EINVAL") {
			code = "EINVAL"
		}
		return nil, desktopErr(code, err.Error())
	}
	appDir, err := artifact.DesktopAppDataDir(id)
	if err != nil {
		return nil, desktopErr("EIO", "the page's own folder can't be made")
	}
	if tier == artifact.DesktopTierFull {
		top := false
		for _, dir := range []string{appDir, filesDir} {
			if rel, ok := artifact.RelInDir(dir, abs); ok && rel == "." {
				top = true
			}
		}
		return &desktopPlace{disk: wholeDisk{}, name: abs, abs: abs, top: top}, nil
	}
	p := &desktopPlace{root: appDir, id: id}
	if need == artifact.DesktopTierApp {
		p.root, p.id = filesDir, ""
	}
	rel, ok := artifact.RelInDir(p.root, abs)
	if !ok {
		return nil, desktopErr("EPERM", "EPERM: that path leads out of the folder this page may use")
	}
	root, err := os.OpenRoot(p.root)
	if err != nil {
		return nil, desktopErr("ENOENT", "the folder can't be opened")
	}
	p.disk, p.name, p.top = root, rel, rel == "."
	p.abs = filepath.Join(p.root, rel)
	return p, nil
}

// desktopPart is a path's part as a file system may read it: macOS's HFS+
// passes over the invisible characters in a name.
func desktopPart(part string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, part)
}

// refused is the answer to a call on p that App doesn't cover, nil when it
// does: in the project .git is out of reach, as it is for the files
// capability, and no hidden file or folder is written. Git's hooks, an
// agent's settings (.claude), an editor's tasks (.vscode) and a shell's
// .envrc run commands, which is what Full is asked for.
func (p *desktopPlace) refused(write bool) map[string]any {
	if !p.project() {
		return nil
	}
	parts := strings.Split(filepath.ToSlash(p.name), "/")
	// and where its links lead: the part of the path that is there
	base, err := filepath.EvalSymlinks(p.root)
	if err != nil {
		return desktopErr("EIO", "the project's folder can't be read")
	}
	for q := p.name; ; q = filepath.Dir(q) {
		at := filepath.Join(p.root, q)
		if real, err := filepath.EvalSymlinks(at); err == nil {
			rel, err := filepath.Rel(base, real)
			if err != nil || !filepath.IsLocal(rel) {
				return desktopErr("EPERM", "EPERM: that path leads out of the project")
			}
			parts = append(parts, strings.Split(filepath.ToSlash(rel), "/")...)
			break
		} else if _, lerr := os.Lstat(at); lerr == nil && write {
			// a link to what isn't there: writing would make it
			return desktopErr("EPERM", "EPERM: that path is a broken link")
		}
		if q == "." {
			break
		}
	}
	for _, part := range parts {
		switch part = desktopPart(part); {
		case gitPart(part):
			return desktopErr("EPERM", "EPERM: .git is out of a page's reach without Full Computer Access")
		case write && part != "." && strings.HasPrefix(part, "."):
			return desktopErr("EPERM", "EPERM: writing a hidden file or folder of the project requires Full Computer Access permission")
		}
	}
	return nil
}

// desktopRoom is how much of its appdata each artifact uses, measured now
// and then and added to between.
var desktopRoom = struct {
	sync.Mutex
	m map[string]*desktopUse
}{m: map[string]*desktopUse{}}

type desktopUse struct {
	bytes int64
	files int
	at    time.Time
}

func measureDesktopData(dir string) *desktopUse {
	u := &desktopUse{at: time.Now()}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		u.files++
		if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
			u.bytes += fi.Size()
		}
		return nil
	})
	return u
}

// room takes n bytes, and what p's path may add in files and folders, of
// the page's appdata; the answer that refuses them when it is full.
func (p *desktopPlace) room(n int64) map[string]any {
	if p.id == "" {
		return nil
	}
	files := strings.Count(filepath.ToSlash(p.name), "/") + 1
	desktopRoom.Lock()
	defer desktopRoom.Unlock()
	u := desktopRoom.m[p.id]
	fits := func() bool { return u.bytes+n <= desktopDataMost && u.files+files <= desktopDataFiles }
	if u == nil || time.Since(u.at) > 10*time.Second || !fits() {
		u = measureDesktopData(p.root)
		desktopRoom.m[p.id] = u
	}
	if !fits() {
		return desktopErr("ENOSPC", "ENOSPC: a page's own folder holds at most 512 MiB in 20,000 files")
	}
	u.bytes += n
	u.files += files
	return nil
}

// openRegular opens p to read, a file and nothing else: a pipe or a device
// would hold the call until something wrote to it.
func (p *desktopPlace) openRegular() (*os.File, int64, map[string]any) {
	fi, err := p.disk.Stat(p.name)
	if err != nil {
		return nil, 0, desktopErr("ENOENT", err.Error())
	}
	if !fi.Mode().IsRegular() {
		return nil, 0, desktopErr(cmp.Or(map[bool]string{true: "EISDIR"}[fi.IsDir()], "EINVAL"), "that isn't a file")
	}
	f, err := p.disk.OpenFile(p.name, os.O_RDONLY, 0)
	if err != nil {
		return nil, 0, desktopErr("ENOENT", err.Error())
	}
	return f, fi.Size(), nil
}

// write puts what r reads in p: over what is there, or after it.
func (p *desktopPlace) write(r io.Reader, more bool) map[string]any {
	if fi, err := p.disk.Stat(p.name); err == nil && !fi.Mode().IsRegular() {
		return desktopErr("EINVAL", "that isn't a file")
	}
	flags := os.O_CREATE | os.O_WRONLY
	if more {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := p.disk.OpenFile(p.name, flags, 0o600)
	if err != nil {
		return desktopErr("EIO", err.Error())
	}
	_, werr := io.Copy(f, r)
	if err := cmp.Or(werr, f.Close()); err != nil {
		return desktopErr("EIO", err.Error())
	}
	return nil
}

// copyDesktopFile copies the file src into dst.
func copyDesktopFile(src, dst *desktopPlace) map[string]any {
	in, size, no := src.openRegular()
	if no != nil {
		return no
	}
	defer in.Close()
	if was, err := in.Stat(); err == nil {
		if there, err := dst.disk.Stat(dst.name); err == nil && os.SameFile(was, there) {
			return nil // writing it would empty it first
		}
	}
	if dst.root != "" && size > desktopCopyMost {
		return desktopErr("EFBIG", "a copy is at most 512 MiB")
	}
	if no := dst.room(size); no != nil {
		return no
	}
	return dst.write(io.LimitReader(in, size), false)
}

func handleDesktopFS(id, filesDir string, tier artifact.DesktopTier, method string, args []any) map[string]any {
	raw := argStr(args, 0)
	write := false
	switch method {
	case "readdir":
		raw = cmp.Or(raw, ".")
	case "readFile", "stat", "lstat", "exists", "realpath", "copyFile":
	case "writeFile", "appendFile", "mkdir", "rm", "rmdir", "rename":
		write = true
	default:
		return desktopErr("EINVAL", "unknown fs method "+method)
	}
	p, no := desktopAt(id, filesDir, tier, raw)
	if no != nil {
		return no
	}
	defer p.Close()
	if no := p.refused(write); no != nil {
		return no
	}
	opts := argMap(args, 1)
	switch method {
	case "readFile":
		f, size, no := p.openRegular()
		if no != nil {
			return no
		}
		defer f.Close()
		if size > desktopReadMost {
			return desktopErr("EFBIG", "a file read is at most 64 MiB")
		}
		b, err := io.ReadAll(io.LimitReader(f, desktopReadMost+1))
		if err != nil {
			return desktopErr("EIO", err.Error())
		}
		if len(b) > desktopReadMost {
			return desktopErr("EFBIG", "a file read is at most 64 MiB")
		}
		enc := argStr(args, 1)
		if opts != nil {
			enc, _ = opts["encoding"].(string)
		}
		if strings.EqualFold(enc, "base64") {
			return desktopOK(base64.StdEncoding.EncodeToString(b))
		}
		return desktopOK(string(b))

	case "writeFile", "appendFile":
		data := argStr(args, 1)
		if p.top {
			return desktopErr("EINVAL", "that isn't a file")
		}
		if no := p.room(int64(len(data))); no != nil {
			return no
		}
		if dir := filepath.Dir(p.name); dir != "." {
			if err := p.disk.MkdirAll(dir, 0o700); err != nil {
				return desktopErr("EIO", err.Error())
			}
		}
		if no := p.write(strings.NewReader(data), method == "appendFile"); no != nil {
			return no
		}
		return desktopOK(true)

	case "readdir":
		fi, err := p.disk.Stat(p.name)
		if err != nil {
			return desktopErr("ENOENT", err.Error())
		}
		if !fi.IsDir() {
			return desktopErr("ENOTDIR", "that isn't a folder")
		}
		f, err := p.disk.OpenFile(p.name, os.O_RDONLY, 0)
		if err != nil {
			return desktopErr("ENOENT", err.Error())
		}
		defer f.Close()
		ents, err := f.ReadDir(-1)
		if err != nil {
			return desktopErr("EIO", err.Error())
		}
		out := make([]string, 0, len(ents))
		for _, e := range ents {
			if !p.project() || !gitPart(desktopPart(e.Name())) {
				out = append(out, e.Name())
			}
		}
		slices.Sort(out)
		return desktopOK(out)

	case "stat", "lstat":
		look := p.disk.Stat
		if method == "lstat" {
			look = p.disk.Lstat
		}
		fi, err := look(p.name)
		if err != nil {
			return desktopErr("ENOENT", err.Error())
		}
		return desktopOK(map[string]any{
			"size":        fi.Size(),
			"isFile":      fi.Mode().IsRegular(),
			"isDirectory": fi.IsDir(),
			"mtimeMs":     fi.ModTime().UnixMilli(),
		})

	case "exists":
		_, err := p.disk.Stat(p.name)
		return desktopOK(err == nil)

	case "mkdir":
		if no := p.room(0); no != nil {
			return no
		}
		var err error
		if opts != nil && opts["recursive"] == true {
			if !p.top {
				err = p.disk.MkdirAll(p.name, 0o700)
			}
		} else {
			err = p.disk.Mkdir(p.name, 0o700)
		}
		if err != nil {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK(true)

	case "rm", "rmdir":
		if p.top {
			return desktopErr("EPERM", "EPERM: the folder itself stays")
		}
		var err error
		if method == "rm" && opts != nil && opts["recursive"] == true {
			err = p.disk.RemoveAll(p.name)
		} else {
			err = p.disk.Remove(p.name)
		}
		if err != nil && !(opts != nil && opts["force"] == true && errors.Is(err, fs.ErrNotExist)) {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK(true)

	case "rename", "copyFile":
		to, no := desktopAt(id, filesDir, tier, argStr(args, 1))
		if no != nil {
			return no
		}
		defer to.Close()
		if no := to.refused(true); no != nil {
			return no
		}
		if to.top || p.top {
			return desktopErr("EPERM", "EPERM: the folder itself stays")
		}
		if method == "copyFile" {
			if no := copyDesktopFile(p, to); no != nil {
				return no
			}
			return desktopOK(true)
		}
		if p.root == to.root {
			if err := p.disk.Rename(p.name, to.name); err != nil {
				return desktopErr("EIO", err.Error())
			}
			return desktopOK(true)
		}
		// from the page's folder to the project, or back
		if no := copyDesktopFile(p, to); no != nil {
			return no
		}
		if err := p.disk.Remove(p.name); err != nil {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK(true)

	default: // realpath
		res, err := filepath.EvalSymlinks(p.abs)
		if err != nil {
			return desktopErr("ENOENT", "no such file or folder")
		}
		if p.id != "" && !artifact.DesktopTierAllows(tier, artifact.DesktopTierApp) {
			// where the user's home is, is not a page's to know yet; the
			// path in its folder works wherever a path does
			rel, ok := artifact.RelInDir(p.root, res)
			if !ok {
				return desktopErr("EPERM", "EPERM: that path leads out of the page's folder")
			}
			return desktopOK(filepath.ToSlash(rel))
		}
		return desktopOK(res)
	}
}

// desktopOpens are the files openPath opens below Full: what an app shows,
// and nothing it runs. A page writes files of any name into its folder, and
// the system's opener runs a .command, a .bat or a .jar.
var desktopOpens = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true, ".tif": true, ".tiff": true, ".heic": true, ".avif": true,
	".mp3": true, ".m4a": true, ".wav": true, ".flac": true, ".ogg": true, ".mp4": true, ".m4v": true, ".mov": true, ".webm": true, ".mkv": true,
	".pdf": true, ".txt": true, ".md": true, ".csv": true, ".tsv": true, ".log": true, ".json": true,
}

// what a page asks of the system's file manager; a test puts its own here
var desktopOpenPath, desktopRevealPath, desktopTrashPath = proc.OpenPath, proc.RevealPath, proc.TrashPath

func handleDesktopShell(id, filesDir string, tier artifact.DesktopTier, method string, args []any) map[string]any {
	switch method {
	case "openPath", "showItemInFolder", "trashItem":
	default:
		return desktopErr("EINVAL", "unknown shell method "+method)
	}
	p, no := desktopAt(id, filesDir, tier, argStr(args, 0))
	if no != nil {
		return no
	}
	defer p.Close()
	if no := p.refused(method == "trashItem"); no != nil {
		return no
	}
	if _, err := p.disk.Lstat(p.name); err != nil {
		return desktopErr("ENOENT", err.Error())
	}
	// at is path with its links followed, still in the folder it is held to
	at := func(path string) (string, map[string]any) {
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return "", desktopErr("ENOENT", "no such file or folder")
		}
		if p.root != "" {
			if _, ok := artifact.RelInDir(p.root, real); !ok {
				return "", desktopErr("EPERM", "EPERM: that path leads out of the folder this page may use")
			}
		}
		return real, nil
	}
	switch method {
	case "openPath":
		real, no := at(p.abs)
		if no != nil {
			return no
		}
		open := desktopOpenPath
		if p.root != "" {
			fi, err := os.Stat(real)
			if err != nil {
				return desktopErr("ENOENT", "no such file or folder")
			}
			ext := strings.ToLower(filepath.Ext(real))
			switch {
			case fi.IsDir() && ext != "":
				open = desktopRevealPath // on a Mac a folder named X.app is a program
			case fi.IsDir():
			case !fi.Mode().IsRegular() || !desktopOpens[ext] || strings.HasSuffix(real, "."):
				return desktopErr("EPERM", "EPERM: opening this type of file requires Full Computer Access permission")
			}
		}
		if err := open(real); err != nil {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK("")

	case "showItemInFolder":
		real, no := at(p.abs)
		if no != nil {
			return no
		}
		if err := desktopRevealPath(real); err != nil {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK(true)

	default: // trashItem
		if p.top {
			return desktopErr("EPERM", "EPERM: the folder itself stays")
		}
		// a link goes to the trash itself, not what it leads to
		dir, no := at(filepath.Dir(p.abs))
		if no != nil {
			return no
		}
		if err := desktopTrashPath(filepath.Join(dir, filepath.Base(p.abs))); errors.Is(err, proc.ErrNoTrash) {
			return desktopErr("ENOTSUP", err.Error()+", so nothing was removed")
		} else if err != nil {
			return desktopErr("EIO", err.Error())
		}
		return desktopOK(true)
	}
}
