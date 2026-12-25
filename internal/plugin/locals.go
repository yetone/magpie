package plugin

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/steady"
)

// A plugin added by its path is code of the user's own that no registry
// has: a sync carries its files (cheez_ai on X). On the computer it comes
// from it stays where its author has it, and nothing here ever writes
// there. On the others it is a copy in magpie's own folder, plugins/synced,
// listed in plugins.json as a path plugin too, so the host loads it and
// loads it again once a sync wrote a newer one.
//
// This file reads both kinds for davsync (Locals), and writes, installs
// and takes away the copies (PutLocal, DropLocal).

// Local is a plugin added by its path, as a sync carries it.
type Local struct {
	// ID names this one plugin on every computer: made of the computer it
	// comes from, its path there and when it was added, so one removed and
	// added again is another.
	ID string `json:"id"`
	// Computer is the computer it comes from (usage.Computer's id), the
	// only one that writes its record.
	Computer string `json:"computer"`
	// Name is its package.json's, else its folder's or file's.
	Name string `json:"name"`
	// Folder is the name of the folder it was added by, which its tools and
	// its page are named after (ShortName), so a copy's has it too; "" when
	// it was added by a file.
	Folder string `json:"folder,omitempty"`
	// Entry is the file it was added by, in Files; "" for a folder.
	Entry   string         `json:"entry,omitempty"`
	Off     bool           `json:"off,omitempty"`
	Options map[string]any `json:"options,omitempty"`
	// Files are its files by their path in its folder, with /.
	Files map[string][]byte `json:"files,omitempty"`
	Exec  []string          `json:"exec,omitempty"` // the files that run
	// What stays on the computer it comes from: files too big to carry,
	// files that look like they hold secrets, and files that can't go (a
	// link out of the folder, a name another system can't have).
	Left    []string `json:"left,omitempty"`
	Secret  []string `json:"secret,omitempty"`
	Skipped []string `json:"skipped,omitempty"`
}

// LocalHere is a plugin added by its path, as this computer has it.
type LocalHere struct {
	Local
	Spec string // its entry in plugins.json; "" for a copy that is off it
	// Got is a copy a sync put here. The rest is of such a copy alone:
	Got     bool
	Listed  bool     // it was put on the list: with no Spec, the user removed it since
	Whole   bool     // every file is as the sync wrote it
	Edited  []string // its code changed here: files changed or gone
	Done    string   // the Sum of the record it was made from, "" until its files and dependencies are all in
	Twin    bool     // off since it came, for a plugin of its name is here
	CameOff bool     // it came switched off for one of its name, whatever is so now

	TooBig bool  // too big to carry: Files is nil
	Err    error // couldn't be read: Files is nil
}

const (
	// maxLocalFile and MaxLocals bound what a sync carries, as the
	// Library's files are (library.maxCarried): a sync reads at most 64
	// MiB, and these bytes are base64 twice in it.
	maxLocalFile = 16 << 20
	MaxLocals    = 32 << 20
	// maxLocalFiles is how many files a plugin may have: more is a folder
	// that isn't one plugin's source.
	maxLocalFiles = 5000
)

// Size is what l's files come to.
func (l Local) Size() int64 {
	var n int64
	for _, b := range l.Files {
		n += int64(len(b))
	}
	return n
}

// Sum tells l from another version of it.
func (l Local) Sum() string {
	l.Options = plainOptions(l.Options)
	files := map[string]string{}
	for rel, b := range l.Files {
		files[rel] = fileSum(b)
	}
	l.Files = nil
	j, _ := json.Marshal(struct {
		Local
		Hashes map[string]string
	}{l, files})
	return fileSum(j)
}

// Code tells l's files from another plugin's, whatever else is said of
// either.
func (l Local) Code() string {
	return Local{Entry: l.Entry, Files: l.Files}.Sum()
}

func fileSum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// plainOptions is opts as JSON reads them back, so a number written another
// way in plugins.json isn't another version once a sync carried it.
func plainOptions(opts map[string]any) map[string]any {
	if len(opts) == 0 {
		return nil
	}
	j, err := json.Marshal(opts)
	var out map[string]any
	if err != nil || json.Unmarshal(j, &out) != nil {
		return opts
	}
	return out
}

func syncedDir() string { return filepath.Join(Dir(), "synced") }

// syncedMeta is what is known of a copy a sync put here, in synced/<ID>/<Dir>,
// kept as synced/<ID>.json. A folder without one is no sync's any more: the
// plugin was removed elsewhere after it was changed here, and stays this
// computer's alone.
type syncedMeta struct {
	Local
	Dir string `json:"dir"`
	// Hashes are its files as the sync wrote them, Next as it is writing
	// them: a file that is neither was changed here.
	Hashes map[string]string `json:"hashes,omitempty"`
	Next   map[string]string `json:"next,omitempty"`
	Sum    string            `json:"sum,omitempty"` // the record's Sum, once its files are in
	// Needs tells what its package.json has installed (needs), Deps what
	// was.
	Needs  string `json:"needs,omitempty"`
	Dev    bool   `json:"dev,omitempty"`
	Deps   string `json:"deps,omitempty"`
	Listed bool   `json:"listed,omitempty"` // it was put on the list
	Twin   bool   `json:"twin,omitempty"`   // off, as a plugin of its name was here
	// Fail is why it isn't in use yet though its files are here.
	Fail string `json:"fail,omitempty"`
}

func (m syncedMeta) root() string { return filepath.Join(syncedDir(), m.ID, m.Dir) }
func (m syncedMeta) spec() string { return filepath.Join(m.root(), filepath.FromSlash(m.Entry)) }

var (
	localID   = lazyre.New(`^[0-9a-f]{16}$`)
	notSlug   = lazyre.New(`[^a-z0-9]+`)
	bareStart = lazyre.New(`^(?:@[A-Za-z0-9._~-]+/)?[A-Za-z0-9._~-]+`)
	// importOf are the modules a file names: import … from "x", import
	// "x", export … from "x", import("x") and require("x").
	importOf = lazyre.New(`(?:\bfrom|\bimport|\brequire)\s*\(?\s*["']([^"'\n]+)["']`)
)

// syncedMetas are the copies syncs put here, by id. One whose record can't
// be read is an error: it is there, and nothing is known of it.
func syncedMetas() (map[string]syncedMeta, error) {
	es, err := os.ReadDir(syncedDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]syncedMeta{}
	for _, e := range es {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		p := filepath.Join(syncedDir(), e.Name())
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		var m syncedMeta
		if err := json.Unmarshal(b, &m); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		if !localID.MatchString(m.ID) || !folderName(m.Dir) || m.ID+".json" != e.Name() {
			return nil, fmt.Errorf("%s isn't a synced plugin's record", p)
		}
		out[m.ID] = m
	}
	return out, nil
}

func (m syncedMeta) save() error {
	m.Files = nil
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(syncedDir(), 0o700); err != nil {
		return err
	}
	return writeWhole(filepath.Join(syncedDir(), m.ID+".json"), append(b, '\n'))
}

// Locals are the plugins added by their path: the user's own, as computer
// (usage.Computer's id) has them, and the copies syncs put here. One that
// can't be read says so in its Err; a plugins.json that can't be read is an
// error, never none.
func Locals(computer string) ([]LocalHere, error) {
	l, err := LoadNow()
	if err != nil {
		return nil, err
	}
	metas, err := syncedMetas()
	if err != nil {
		return nil, err
	}
	var out []LocalHere
	for _, e := range l.Plugins {
		if !IsPath(e.Spec) {
			continue
		}
		target := Target(e.Spec)
		if within(syncedDir(), target) {
			for id, m := range metas {
				if !within(m.root(), target) {
					continue
				}
				h := readSynced(m)
				h.Spec = e.Spec
				h.Twin = m.Twin && e.Off && slices.ContainsFunc(l.Plugins, func(o Entry) bool { return o.Spec != e.Spec && calledHere(o.Spec) == m.Name })
				out = append(out, h)
				delete(metas, id)
			}
			continue // one without a record was let go
		}
		h := LocalHere{Spec: e.Spec}
		h.ID = fileSum(fmt.Appendf(nil, "%s\x00%s\x00%d", computer, target, addedNanos(e)))[:16]
		h.Computer, h.Off, h.Options = computer, e.Off, e.Options
		readLocal(&h, target)
		out = append(out, h)
	}
	// the copies off the list: the user removed one, or it never got on
	for _, id := range slices.Sorted(maps.Keys(metas)) {
		out = append(out, readSynced(metas[id]))
	}
	return out, nil
}

// LocalsStamp tells the plugins added by their path, as plugins.json lists
// them, from the ones it listed before, with none of their files read.
func LocalsStamp() (string, error) {
	l, err := LoadNow()
	if err != nil {
		return "", err
	}
	j, err := json.Marshal(slices.DeleteFunc(l.Plugins, func(e Entry) bool { return !IsPath(e.Spec) }))
	return fileSum(j), err
}

// ValidLocal is whether id can be a Local's.
func ValidLocal(id string) bool { return localID.MatchString(id) }

func addedNanos(e Entry) int64 {
	if e.AddedAt.IsZero() {
		return 0
	}
	return e.AddedAt.UnixNano()
}

// readSynced reads the copy m says a sync put here.
func readSynced(m syncedMeta) LocalHere {
	h := LocalHere{Local: m.Local, Got: true, Listed: m.Listed, CameOff: m.Twin, Whole: m.Sum != ""}
	there := dirThere(m.root())
	if m.Sum != "" && m.Fail == "" && there && m.hasDeps() {
		h.Done = m.Sum
	}
	h.Files = map[string][]byte{}
	for _, rel := range m.files(nil) {
		b, now, err := m.read(rel)
		if err != nil {
			h.Err, h.Files, h.Whole = err, nil, false
			return h
		}
		if now != "" && now == m.Hashes[rel] {
			h.Files[rel] = b
		} else {
			h.Whole = false
		}
		if codeFile(rel) && !m.ours(rel, now, there) {
			h.Edited = append(h.Edited, rel)
		}
	}
	return h
}

// readLocal reads the user's own plugin at target into h.
func readLocal(h *LocalHere, target string) {
	h.Name = filepath.Base(target)
	fail := func(err error) {
		h.Files, h.Err = nil, err
		if errors.Is(err, ErrPathHeld) {
			if why := Held(target); why != "" {
				h.Err = errors.New(why)
			}
		}
	}
	st, err := OnPathFresh(target, func() (fs.FileInfo, error) { return os.Stat(target) })
	if err != nil {
		fail(err)
		return
	}
	if !st.IsDir() {
		if err := readLocalFile(h, target); err != nil {
			fail(err)
		}
		return
	}
	h.Folder = filepath.Base(target)
	files, err := walkLocal(h, target)
	if err != nil {
		fail(err)
		return
	}
	if len(files) > maxLocalFiles {
		h.TooBig = true
		return
	}
	// smallest first, so what doesn't fit is the biggest, and the same
	// order for the same files every time
	slices.SortFunc(files, func(a, b localFile) int {
		return cmp.Or(cmp.Compare(a.size, b.size), strings.Compare(a.rel, b.rel))
	})
	h.Files = map[string][]byte{}
	budget := int64(MaxLocals)
	for _, f := range files {
		left := f.size > maxLocalFile || f.size > budget
		var b []byte
		if !left {
			if b, err = OnPathFresh(target, func() ([]byte, error) { return os.ReadFile(f.path) }); err != nil {
				fail(err)
				return
			}
			left = int64(len(b)) > maxLocalFile || int64(len(b)) > budget // grew since
		}
		if left {
			// without a file of its code it wouldn't run there
			if codeFile(f.rel) {
				h.Files, h.TooBig = nil, true
				return
			}
			h.Left = append(h.Left, f.rel)
			continue
		}
		budget -= int64(len(b))
		h.Files[f.rel] = b
		if f.runs {
			h.Exec = append(h.Exec, f.rel)
		}
	}
	slices.Sort(h.Left)
	slices.Sort(h.Exec)
	var pj struct {
		Name string `json:"name"`
	}
	if b, ok := h.Files["package.json"]; ok {
		if json.Unmarshal(b, &pj) == nil && pj.Name != "" {
			h.Name = pj.Name
		}
		return
	}
	if err := withDeps(h, target, target); err != nil {
		fail(err)
	}
}

type localFile struct {
	rel, path string
	size      int64
	runs, dir bool
	// secret and stays: it isn't carried, for its name says it holds
	// secrets, or as another computer can't have it
	secret, stays bool
}

// walkLocal are the files of the plugin in the folder target that a sync
// carries, more than maxLocalFiles for one that has too many. A folder or
// a file it can't read is an error: what the plugin has is unknown then.
// Each folder is a read of its own (OnPathFresh), so a big plugin isn't
// taken for one whose read hangs.
func walkLocal(h *LocalHere, target string) ([]localFile, error) {
	root, err := OnPathFresh(target, func() (string, error) { return filepath.EvalSymlinks(target) })
	if err != nil {
		return nil, err
	}
	var out []localFile
	for dirs := []string{""}; len(dirs) > 0; {
		dir := dirs[0]
		dirs = dirs[1:]
		es, err := OnPathFresh(target, func() ([]localFile, error) { return readLocalDir(root, dir) })
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			switch {
			case e.dir:
				dirs = append(dirs, e.rel)
			case e.secret:
				h.Secret = append(h.Secret, e.rel)
			case e.stays:
				h.Skipped = append(h.Skipped, e.rel)
			default:
				out = append(out, e)
			}
		}
		if len(out) > maxLocalFiles {
			break
		}
	}
	slices.Sort(h.Secret)
	slices.Sort(h.Skipped)
	return out, nil
}

// readLocalDir is what the folder dir of the plugin in root has, what
// isn't its source left out.
func readLocalDir(root, dir string) ([]localFile, error) {
	es, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
	if err != nil {
		return nil, err
	}
	// a folder a tool says is its cache (cargo's target)
	if dir != "" && slices.ContainsFunc(es, func(e fs.DirEntry) bool { return e.Name() == "CACHEDIR.TAG" }) {
		return nil, nil
	}
	var out []localFile
	for _, e := range es {
		if notSource(e.Name(), e.IsDir()) {
			continue
		}
		f := localFile{rel: path.Join(dir, e.Name()), dir: e.IsDir()}
		f.path = filepath.Join(root, filepath.FromSlash(f.rel))
		if f.dir {
			out = append(out, f)
			continue
		}
		fi, err := e.Info()
		if err != nil {
			return nil, err
		}
		if e.Type()&fs.ModeSymlink != 0 {
			fi = linkedInside(root, f.path)
		} else if !fi.Mode().IsRegular() {
			continue // a socket, a pipe
		}
		switch {
		case secretFile(f.rel):
			f.secret = true
		case fi == nil || !carriedName(f.rel):
			f.stays = true
		default:
			f.size, f.runs = fi.Size(), fi.Mode().Perm()&0o111 != 0
		}
		out = append(out, f)
	}
	return out, nil
}

// linkedInside is the file the link at p leads to, when it is one of the
// plugin in root that would go by itself; nil otherwise.
func linkedInside(root, p string) fs.FileInfo {
	to, err := filepath.EvalSymlinks(p)
	if err != nil {
		return nil
	}
	rel, err := filepath.Rel(root, to)
	if err != nil || !filepath.IsLocal(rel) {
		return nil
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i, name := range parts {
		if notSource(name, i < len(parts)-1) {
			return nil
		}
	}
	if secretFile(filepath.ToSlash(rel)) {
		return nil
	}
	fi, err := os.Stat(to)
	if err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	return fi
}

// notSource is whether a file or folder of a plugin's isn't its source:
// its dependencies, a cache, the repository, a log or a database it writes
// as it runs.
func notSource(name string, dir bool) bool {
	low := strings.ToLower(name)
	if dir {
		return strings.HasPrefix(name, ".") || slices.Contains([]string{"node_modules", "bower_components", "__pycache__", "venv", "coverage"}, low)
	}
	if low == ".ds_store" || low == "thumbs.db" || low == "desktop.ini" || strings.HasSuffix(name, "~") {
		return true
	}
	switch path.Ext(low) {
	case ".log", ".pid", ".sock", ".swp", ".pyc",
		".db", ".db-wal", ".db-shm", ".db-journal",
		".sqlite", ".sqlite-wal", ".sqlite-shm", ".sqlite-journal",
		".sqlite3", ".sqlite3-wal", ".sqlite3-shm", ".sqlite3-journal":
		return true
	}
	return false
}

var secretNames = lazyre.New(`(?i)^(?:\.env(?:[._-].*)?|.*\.env|.*\.(?:pem|key|p12|pfx|jks|keystore|ppk)|id_(?:rsa|dsa|ecdsa|ed25519)(?:[._-].*)?|\.npmrc|\.netrc|_netrc|\.pypirc|\.git-credentials|\.htpasswd|credentials?(?:[._-].*)?|secrets?(?:[._-].*)?|auth\.json|tokens?\.json|service[_-]?account.*\.json|cookies?(?:\.(?:json|txt))?)$`)

// secretFile is whether a file's name says it holds secrets. A code file
// never does: the plugin wouldn't run without it.
func secretFile(rel string) bool {
	name := strings.ToLower(path.Base(rel))
	if !secretNames.MatchString(name) {
		return false
	}
	if strings.HasSuffix(name, ".example") || strings.HasSuffix(name, ".sample") || strings.HasSuffix(name, ".template") || strings.HasSuffix(name, ".dist") {
		return false
	}
	return strings.HasPrefix(name, ".") || !codeFile(rel)
}

// codeFile is whether a file is the plugin's code, written by its author:
// a change to one in a synced copy is the user's. Any other (JSON, text, a
// picture) may be written by the plugin as it runs.
func codeFile(rel string) bool {
	switch path.Ext(strings.ToLower(rel)) {
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs", ".vue", ".svelte",
		".html", ".htm", ".css", ".scss", ".less", ".md", ".mdx",
		".py", ".rb", ".sh", ".bash", ".zsh", ".fish", ".ps1", ".bat", ".cmd", ".wasm":
		return true
	}
	return path.Base(rel) == "package.json"
}

// scriptFile is whether a file is one that imports modules.
func scriptFile(rel string) bool {
	switch path.Ext(strings.ToLower(rel)) {
	case ".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs":
		return true
	}
	return false
}

// carriedName is whether a file by that path can be written on every
// system, and says the same once JSON carried it.
func carriedName(rel string) bool {
	return rel != "" && utf8.ValidString(rel) && !strings.ContainsAny(rel, "\\:\x00") &&
		filepath.IsLocal(filepath.FromSlash(rel)) && !slices.Contains(strings.Split(rel, "/"), "..")
}

// readLocalFile reads a plugin that is one file: it, and the files beside
// it that it imports, however deep, from the folder that holds them all.
// Files it only opens as it runs can't be told, and stay.
func readLocalFile(h *LocalHere, target string) error {
	got, sum := map[string][]byte{}, int64(0)
	for next := []string{target}; len(next) > 0; {
		p := next[0]
		next = next[1:]
		if _, ok := got[p]; ok {
			continue
		}
		b, err := OnPathFresh(target, func() ([]byte, error) { return os.ReadFile(p) })
		if err != nil {
			return err
		}
		if sum += int64(len(b)); len(b) > maxLocalFile || sum > MaxLocals || len(got) >= maxLocalFiles {
			h.TooBig = true
			return nil
		}
		got[p] = b
		if !scriptFile(p) {
			continue
		}
		for _, m := range importOf.FindAllSubmatch(b, -1) {
			if at := string(m[1]); strings.HasPrefix(at, "./") || strings.HasPrefix(at, "../") {
				f, err := OnPathFresh(target, func() (string, error) { return importedFile(filepath.Dir(p), at), nil })
				if err != nil {
					return err
				}
				if f != "" {
					next = append(next, f)
				}
			}
		}
	}
	root := filepath.Dir(target)
	for p := range got {
		for !within(root, p) {
			up := filepath.Dir(root)
			if up == root {
				return fmt.Errorf("%s imports %s, on another disk", target, p)
			}
			root = up
		}
	}
	h.Files = map[string][]byte{}
	for p, b := range got {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if secretFile(rel) {
			h.Secret = append(h.Secret, rel)
			continue
		}
		if !carriedName(rel) {
			h.Skipped = append(h.Skipped, rel)
			continue
		}
		h.Files[rel] = b
		if p == target {
			h.Entry = rel
		}
	}
	slices.Sort(h.Secret)
	slices.Sort(h.Skipped)
	if h.Entry == "" {
		return fmt.Errorf("%s: its name can't go to another computer", target)
	}
	return withDeps(h, target, filepath.Dir(target))
}

// importedFile is the file `at`, imported from a file in dir, is; "" when
// there is none (a type's import, one the plugin does without).
func importedFile(dir, at string) string {
	at, _, _ = strings.Cut(at, "?")
	p := filepath.Join(dir, filepath.FromSlash(at))
	try := []string{p}
	for _, x := range []string{".ts", ".tsx", ".mts", ".js", ".jsx", ".mjs", ".cjs", ".json"} {
		try = append(try, p+x)
	}
	if x := filepath.Ext(p); x == ".js" || x == ".mjs" { // TypeScript names what it compiles to
		try = append(try, strings.TrimSuffix(p, x)+".ts", strings.TrimSuffix(p, x)+".tsx", strings.TrimSuffix(p, x)+".mts")
	}
	for _, f := range indexFiles {
		try = append(try, filepath.Join(p, f))
	}
	for _, f := range try {
		if fi, err := os.Stat(f); err == nil && fi.Mode().IsRegular() {
			return f
		}
	}
	return ""
}

// withDeps gives a plugin with no package.json of its own one that names
// the packages its code imports, at the versions found from dir up, as the
// host finds them: elsewhere nothing says what it needs.
func withDeps(h *LocalHere, target, dir string) error {
	names := bareImports(h.Files)
	if len(names) == 0 || h.Files["package.json"] != nil {
		return nil
	}
	deps, err := OnPathFresh(target, func() (map[string]string, error) {
		out := map[string]string{}
		for _, n := range names {
			for at := dir; ; at = filepath.Dir(at) {
				var pj struct {
					Version string `json:"version"`
				}
				if b, err := os.ReadFile(filepath.Join(at, "node_modules", filepath.FromSlash(n), "package.json")); err == nil && json.Unmarshal(b, &pj) == nil && pj.Version != "" {
					out[n] = pj.Version
					break
				}
				if filepath.Dir(at) == at {
					break
				}
			}
		}
		return out, nil
	})
	if err != nil || len(deps) == 0 {
		return err
	}
	b, err := json.MarshalIndent(map[string]any{"private": true, "dependencies": deps}, "", "  ")
	if err != nil {
		return err
	}
	h.Files["package.json"] = append(b, '\n')
	return nil
}

// bareImports are the packages the scripts among files import, in order.
func bareImports(files map[string][]byte) []string {
	seen := map[string]bool{}
	for rel, b := range files {
		if !scriptFile(rel) {
			continue
		}
		for _, m := range importOf.FindAllSubmatch(b, -1) {
			at := string(m[1])
			if strings.HasPrefix(at, ".") || strings.HasPrefix(at, "/") || strings.Contains(at, ":") {
				continue // a file, or node: and bun:
			}
			if n := bareStart.FindString(at); n != "" {
				seen[n] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// folderName is whether name can be a copy's folder on any system.
func folderName(name string) bool {
	return carriedName(name) && len(name) <= 100 && !strings.ContainsAny(name, `/<>"|?*`) &&
		!strings.ContainsFunc(name, unicode.IsControl) && strings.TrimRight(name, ". ") == name
}

// slugOf is name as a folder's.
func slugOf(name string) string {
	s := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}
	return cmp.Or(s, "plugin")
}

// ErrEdited is PutLocal leaving a copy as it is, for its code was changed
// here.
var ErrEdited = errors.New("changed on this computer")

// PutLocal puts l, a plugin of another computer's, here: its files into its
// folder in plugins/synced, its dependencies, and it on the list, on or off
// and with the options it has there the first time it comes. A copy whose
// code was changed here isn't written over (ErrEdited) unless force is set,
// and then the changed files are kept in LocalsKept first. A file the plugin
// itself wrote since stays. One whose dependencies wouldn't install is tried
// again each time: how often is for the caller to say. added is whether it is
// new on the list.
func PutLocal(ctx context.Context, l Local, force bool) (added bool, err error) {
	if !localID.MatchString(l.ID) {
		return false, fmt.Errorf("%q isn't a synced plugin's id", l.ID)
	}
	if len(l.Files) == 0 || l.Entry != "" && l.Files[l.Entry] == nil {
		return false, errors.New("its files didn't come with it")
	}
	for rel := range l.Files {
		if !carriedName(rel) {
			return false, fmt.Errorf("%q can't be written on this computer", rel)
		}
	}
	metas, err := syncedMetas()
	if err != nil {
		return false, err
	}
	m, ok := metas[l.ID]
	if !ok {
		m = syncedMeta{Local: Local{ID: l.ID}, Dir: l.Folder}
		if !folderName(m.Dir) {
			m.Dir = slugOf(l.Name)
		}
	}
	wrote := false
	if m.Sum != l.Sum() || !dirThere(m.root()) {
		if wrote, err = m.write(l, force); err != nil {
			return false, err
		}
	}
	added, err = m.settle(ctx, wrote)
	if m.Fail = ""; err != nil && !errors.Is(err, context.Canceled) {
		m.Fail = err.Error()
	}
	return added, errors.Join(err, m.save())
}

// settle installs what the copy's package.json needs and has it on the
// list, the host loading it again when it was written over (wrote).
func (m *syncedMeta) settle(ctx context.Context, wrote bool) (added bool, err error) {
	if err := notPlugin(m.spec()); err != nil {
		return false, err
	}
	if m.Needs != "" && !m.hasDeps() {
		if err := installLocal(ctx, m.root(), m.Dev); err != nil {
			return false, inOneLine(m.Name, err)
		}
		wrote = true
	}
	m.Deps = m.Needs
	if err := ensurePi(ctx, m.spec()); err != nil {
		return false, inOneLine(m.Name, err)
	}
	return m.list(wrote)
}

// hasDeps is whether what the copy needs was installed for the package.json
// it has.
func (m syncedMeta) hasDeps() bool {
	return m.Deps == m.Needs && (m.Needs == "" || dirThere(filepath.Join(m.root(), "node_modules")))
}

func dirThere(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// installLocal installs what the package.json in dir names, in dir, its
// scripts left unrun: a synced copy has its dependencies of its own, as a
// plugin in a folder of the user's has.
func installLocal(ctx context.Context, dir string, dev bool) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	bun, err := Bun(ctx)
	if err != nil {
		return err
	}
	args := []string{"install", "--ignore-scripts", "--no-save"}
	if !dev {
		args = append(args, "--omit=dev")
	}
	installMu.Lock() // no other install clears Bun's cache meanwhile
	defer installMu.Unlock()
	out, err := bunCommand(ctx, bun, dir, args...).CombinedOutput()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil { // stopped: what Bun had printed by then isn't why
		return fmt.Errorf("bun install: %w", ctx.Err())
	}
	if hint := missingLibs(string(out)); hint != "" {
		return fmt.Errorf("bun install: %s: %w", hint, err)
	}
	return &bunRunError{fmt.Errorf("bun install: %w", cantStart(bun, err)), string(out)}
}

// oneLine is an error said in one line, with all of it wrapped.
type oneLine struct {
	said string
	err  error
}

func (e *oneLine) Error() string { return e.said }
func (e *oneLine) Unwrap() error { return e.err }

// inOneLine is err, the failed install for the synced copy of name, as
// Sync's status has room for: that it timed out, that there is no network,
// or the last line in which Bun says why. The words of the first two are
// the page's keys. All that was printed goes to the log.
func inOneLine(name string, err error) error {
	if errors.Is(err, context.Canceled) {
		return err
	}
	full, said := err.Error(), ""
	walkBunRuns(err, func(r *bunRunError) {
		if why := bunReason(r.out); why != "" {
			said = why
		}
		if out := bunSaid(r.out, 6); !strings.Contains(full, out) {
			full += "\n" + out
		}
	})
	log.Printf("plugins: %s, synced from another computer: %s", name, full)
	switch {
	case errors.Is(err, context.DeadlineExceeded) || wentSilent(err):
		said = "timed out"
	case errors.As(err, new(*net.DNSError)) || bunSays(err, bunOffline):
		said = "no network"
	case said == "":
		said = strings.Join(strings.Fields(err.Error()), " ")
	}
	return &oneLine{said, err}
}

var (
	// bunOffline is Bun 1.4.2's and 1.5.0's word, or that of the git it
	// runs, for a computer that reaches nothing.
	bunOffline = lazyre.New(`(?m)^\s*(?:error: (?:DNSResolveFailed|FailedToOpenSocket) downloading |fatal: .*Could not resolve host)`)
	// bunSummed is a line that says only that it failed, not why: Bun prints
	// one after the line that does, or git's own.
	bunSummed = lazyre.New(`^(?:\S+ failed to resolve|Failed to install \d+ packages?|git failed with exit code \d+|"git [a-z]+" for ".*" failed|InstallFailed (?:cloning|fetching) repository for .*)$`)
	// bunSelf is the line Bun starts with.
	bunSelf = lazyre.New(`^bun (?:install|add|update|remove) v\d`)
)

// bunReason is the last line of a bun run's output that says why it
// failed; without one, the last that says it did, or else the last line.
func bunReason(out string) string {
	var why, sum, last string
	for l := range strings.Lines(ansi.ReplaceAllString(out, "")) {
		l = strings.TrimSpace(l)
		if l == "" || bunSelf.MatchString(l) {
			continue
		}
		fatal := strings.HasPrefix(l, "fatal: ")
		failed := fatal || bunFailLine.MatchString(l)
		l = strings.TrimPrefix(strings.TrimPrefix(l, "error: "), "fatal: ")
		switch {
		case !failed:
			last = l
		case bunSummed.MatchString(l):
			sum = l
		default:
			why = l
		}
	}
	said := cmp.Or(why, sum, last)
	if r := []rune(said); len(r) > 200 {
		said = string(r[:199]) + "…"
	}
	return said
}

// list puts the copy on the list, or, on it already, has the host load it
// again when it was written over. It comes switched off when a plugin of
// its name is here already: two that serve the same thing never both run
// without the user saying so.
func (m *syncedMeta) list(wrote bool) (added bool, err error) {
	spec := m.spec()
	listFileMu.Lock()
	listMu.Lock()
	defer listMu.Unlock()
	defer listFileMu.Unlock()
	l, err := LoadNow()
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(l.Plugins, func(e Entry) bool { return IsPath(e.Spec) && within(m.root(), Target(e.Spec)) })
	if i >= 0 && l.Plugins[i].Spec == spec {
		m.Listed = true
		if wrote {
			RestartFor(spec)
		}
		return false, nil
	}
	if i >= 0 { // the file it is added by is elsewhere in its folder now
		was := l.Plugins[i].Spec
		l.Plugins[i].Spec = spec
		if err := save(l); err != nil {
			return false, err
		}
		RestartFor(was, spec)
		return false, nil
	}
	if err := optionsFit(m.Options); err != nil {
		return false, err
	}
	m.Twin = !m.Off && slices.ContainsFunc(l.Plugins, func(e Entry) bool { return calledHere(e.Spec) == m.Name })
	l.Plugins = append(l.Plugins, Entry{Spec: spec, Off: m.Off || m.Twin, Options: cloneMap(m.Options), AddedAt: time.Now().UTC()})
	if err := save(l); err != nil {
		return false, err
	}
	m.Listed = true
	settleWaiting()
	RestartFor(spec)
	return true, nil
}

// calledHere is the name of the plugin spec is, as Local.Name says one's.
func calledHere(spec string) string {
	if !IsPath(spec) {
		return Name(spec)
	}
	target := Target(spec)
	if fi, err := statAt(target, target); err == nil && !fi.IsDir() {
		return filepath.Base(target)
	}
	if n := PackageName(spec); n != spec {
		return n
	}
	return filepath.Base(target)
}

// ours is whether a file of the copy's, its sum now ("" for none), is as a
// sync left it, one cut off on the way included.
func (m syncedMeta) ours(rel, now string, there bool) bool {
	if now != "" {
		return now == m.Hashes[rel] || now == m.Next[rel]
	}
	return !there || m.Hashes[rel] == "" || m.Next != nil && m.Next[rel] == ""
}

// files are the files a sync wrote, or was writing, in order.
func (m syncedMeta) files(more map[string]string) []string {
	names := map[string]bool{}
	for _, of := range []map[string]string{m.Hashes, m.Next, more} {
		for rel := range of {
			names[rel] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// read is the copy's file rel and its sum, "" for none.
func (m syncedMeta) read(rel string) (b []byte, sum string, err error) {
	p := filepath.Join(m.root(), filepath.FromSlash(rel))
	fi, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxLocalFile {
		return nil, "other", nil // no sync wrote it
	}
	if b, err = os.ReadFile(p); err != nil {
		return nil, "", err
	}
	return b, fileSum(b), nil
}

// write puts l's files in m's folder over the ones the last sync wrote,
// and says whether any was written or taken away. A file changed here since
// stays: one of code, unless force is set, stops the whole (ErrEdited),
// before anything is written.
func (m *syncedMeta) write(l Local, force bool) (wrote bool, err error) {
	root := m.root()
	next := map[string]string{}
	for rel, b := range l.Files {
		next[rel] = fileSum(b)
	}
	there := dirThere(root)
	var put, drop, edited []string
	held := map[string]string{} // what is there, of a sync's
	for _, rel := range m.files(next) {
		if throughLink(root, rel) {
			return false, ErrEdited
		}
		_, now, err := m.read(rel)
		if err != nil {
			return false, err
		}
		ours, want := m.ours(rel, now, there), next[rel]
		if now != "" && ours {
			held[rel] = now
		} else if was := m.Hashes[rel]; was != "" && !ours {
			held[rel] = was
		}
		switch {
		case now == want:
			continue
		case !ours && !codeFile(rel): // the plugin's own writing
			continue
		case !ours:
			edited = append(edited, rel)
		}
		if want != "" {
			put = append(put, rel)
		} else {
			drop = append(drop, rel)
		}
	}
	if len(edited) > 0 {
		if !force {
			return false, ErrEdited
		}
		if err := m.keep(edited); err != nil {
			return false, fmt.Errorf("keeping what was changed here: %w", err)
		}
	}
	// what is being written is said first: cut off on the way, no file of
	// either version is taken for the user's
	was := *m
	was.Local, was.Hashes, was.Next, was.Sum = l, held, next, ""
	if err := was.save(); err != nil {
		return false, err
	}
	for _, rel := range put {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return false, err
		}
		mode := fs.FileMode(0o644)
		if slices.Contains(l.Exec, rel) {
			mode = 0o755
		}
		if err := steady.WriteFile(p, l.Files[rel], mode); err != nil {
			return false, err
		}
	}
	for _, rel := range drop {
		if err := m.remove(rel); err != nil {
			return false, err
		}
	}
	m.Local, m.Hashes, m.Next, m.Sum = l, next, nil, l.Sum()
	m.Needs, m.Dev = needs(l.Files)
	return len(put)+len(drop) > 0, m.save()
}

// remove takes the copy's file rel away, and the folders it leaves empty.
func (m syncedMeta) remove(rel string) error {
	if err := os.Remove(filepath.Join(m.root(), filepath.FromSlash(rel))); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for dir := path.Dir(rel); dir != "." && dir != "/"; dir = path.Dir(dir) {
		if os.Remove(filepath.Join(m.root(), filepath.FromSlash(dir))) != nil {
			break // not empty
		}
	}
	return nil
}

// throughLink is whether the copy's file rel is reached through a link the
// user put there: its folder is theirs then, and never written to.
func throughLink(root, rel string) bool {
	dirs := []string{root}
	for dir := path.Dir(rel); dir != "." && dir != "/"; dir = path.Dir(dir) {
		dirs = append(dirs, filepath.Join(root, filepath.FromSlash(dir)))
	}
	return slices.ContainsFunc(dirs, func(dir string) bool {
		fi, err := os.Lstat(dir)
		return err == nil && fi.Mode()&fs.ModeSymlink != 0
	})
}

// needs tells apart the package.jsons among files by what they have
// installed, "" for nothing; dev is whether a file of the plugin's imports
// one it names for its development alone.
func needs(files map[string][]byte) (sum string, dev bool) {
	var pj struct {
		Dependencies         map[string]string `json:"dependencies"`
		DevDependencies      map[string]string `json:"devDependencies"`
		PeerDependencies     map[string]string `json:"peerDependencies"`
		OptionalDependencies map[string]string `json:"optionalDependencies"`
		Overrides            json.RawMessage   `json:"overrides"`
	}
	if json.Unmarshal(files["package.json"], &pj) != nil {
		return "", false
	}
	for _, n := range bareImports(files) {
		_, a := pj.Dependencies[n]
		_, b := pj.PeerDependencies[n]
		_, c := pj.OptionalDependencies[n]
		if _, ok := pj.DevDependencies[n]; ok && !a && !b && !c {
			dev = true
		}
	}
	if !dev {
		pj.DevDependencies = nil
	}
	if len(pj.Dependencies)+len(pj.DevDependencies)+len(pj.PeerDependencies)+len(pj.OptionalDependencies) == 0 {
		return "", false
	}
	j, _ := json.Marshal(pj)
	return fileSum(append(append(j, files["bun.lock"]...), files["package-lock.json"]...)), dev
}

// LocalsKept is the folder PutLocal keeps files changed here in, before it
// writes over them.
func LocalsKept() string { return filepath.Join(settings.Dir(), "sync", "plugins") }

// keep puts the files of m's folder named aside, in LocalsKept.
func (m syncedMeta) keep(rels []string) error {
	to := filepath.Join(LocalsKept(), m.Dir+"-"+m.ID+"-"+time.Now().Format("20060102-150405"))
	for _, rel := range rels {
		b, err := os.ReadFile(filepath.Join(m.root(), filepath.FromSlash(rel)))
		if errors.Is(err, fs.ErrNotExist) {
			continue // taken away here: there is nothing to keep
		}
		if err != nil {
			return err
		}
		p := filepath.Join(to, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// DropLocal takes away the files of the copy of plugin id, which is off the
// list: the ones a sync wrote and its dependencies. What was changed or
// written here since stays in its folder.
func DropLocal(id string) error {
	metas, err := syncedMetas()
	if err != nil {
		return err
	}
	m, ok := metas[id]
	if !ok {
		return nil
	}
	there := dirThere(m.root())
	for _, rel := range m.files(nil) {
		if throughLink(m.root(), rel) {
			continue
		}
		_, now, err := m.read(rel)
		if err != nil {
			return err
		}
		if now == "" || !m.ours(rel, now, there) {
			continue
		}
		if err := m.remove(rel); err != nil {
			return err
		}
	}
	if m.Needs != "" && !throughLink(m.root(), "x") {
		if err := os.RemoveAll(filepath.Join(m.root(), "node_modules")); err != nil {
			return err
		}
	}
	if os.Remove(m.root()) == nil { // nothing is left in it
		os.Remove(filepath.Dir(m.root()))
	}
	return LetGoLocal(id)
}

// LetGoLocal has the copy of plugin id be this computer's own from now on,
// no sync's: it stays as it is, on the list or off it.
func LetGoLocal(id string) error {
	metas, err := syncedMetas()
	if err != nil {
		return err
	}
	m, ok := metas[id]
	if !ok {
		return nil
	}
	if err := os.Remove(filepath.Join(syncedDir(), m.ID+".json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
