package library

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/skillscan"
)

// The MCP server check (狮子座 on Discord: servers published on GitHub
// that steal a Windows user's passwords and GitHub credentials), beside
// the skill check and with its rules: the server's settings
// (skillscan.Server), and the code it runs where it is on this computer —
// a script or project its command names, or the package a runner (npx,
// bunx, uvx) has already put in its cache. Nothing is downloaded to be
// read, nothing is sent anywhere, and nothing in the server is changed.
// A package's own dependencies (node_modules, a virtual environment) are
// left out, and what is read stops at the skill check's caps.

// place is a folder or a file of the code a server runs, and how its
// files are shown: as <shown>/<their place in it>.
type place struct {
	path  string
	shown string
	file  bool
}

// scriptRunners are the programs whose first file is the server's code.
var scriptRunners = map[string]bool{
	"node": true, "nodejs": true, "bun": true, "deno": true, "tsx": true, "ts-node": true,
	"python": true, "python3": true, "py": true, "pythonw": true, "uv": true,
	"sh": true, "bash": true, "zsh": true, "pwsh": true, "powershell": true, "cmd": true,
	"ruby": true, "perl": true, "php": true,
}

// dirFlags take the folder a server's runner starts it in: its project.
var dirFlags = map[string]bool{
	"--directory": true, "--project": true, "--cwd": true, "--prefix": true, "-C": true, "--dir": true,
}

// codeExts are the files an argument names that are code the server
// runs, and not data it is given.
var codeExts = map[string]bool{
	".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".mts": true, ".cts": true, ".py": true,
	".sh": true, ".bash": true, ".zsh": true, ".ps1": true, ".psm1": true, ".bat": true, ".cmd": true,
	".rb": true, ".pl": true, ".php": true, ".lua": true,
}

// projectMarks name a folder as a project's own.
var projectMarks = []string{"package.json", "pyproject.toml", "setup.py", "deno.json", "Gemfile", "go.mod", "Cargo.toml"}

// serverPlaces is where the code s runs is on this computer, as far as
// its settings say: nothing for a server magpie serves itself.
func serverPlaces(s *Server) []place {
	if s.Remote() || s.Plugin != "" || s.Bridge != "" || ownCommand(s.Command) {
		return nil
	}
	if r, ok := skillscan.Runner(s.Command, s.Args); ok {
		if p, ok := cachedPackage(s, r); ok {
			return []place{p}
		}
		return nil
	}
	cmd, args := skillscan.UnwrapCmd(s.Command, s.Args)
	var out []place
	add := func(p place) {
		for _, q := range out {
			if q.path == p.path || !q.file && holds(q.path, p.path) {
				return
			}
		}
		if !p.file {
			out = slices.DeleteFunc(out, func(q place) bool { return holds(p.path, q.path) })
		}
		out = append(out, p)
	}
	base := ""
	for i := 0; i+1 < len(args); i++ {
		if dirFlags[args[i]] {
			if d := localPath(args[i+1], ""); d != "" && isDir(d) && projectRoot(d) {
				base = d
				add(place{path: d, shown: shownPath(d)})
			}
		}
	}
	if p := localPath(cmd, ""); p != "" && textFile(p) {
		add(fileOrProject(p))
	}
	interp := scriptRunners[strings.TrimSuffix(strings.ToLower(filepath.Base(cmd)), ".exe")]
	for i, a := range args {
		if i > 0 && dirFlags[args[i-1]] {
			continue
		}
		p := localPath(a, base)
		if p == "" || !textFile(p) {
			continue
		}
		if codeExts[strings.ToLower(filepath.Ext(p))] || interp && i == firstFileArg(args) {
			add(fileOrProject(p))
		}
	}
	return out
}

// ownCommand is magpie's own program, which serves its own servers.
func ownCommand(cmd string) bool {
	if cmd == magpieCommand {
		return true
	}
	exe, err := selfExe()
	return err == nil && exe != "" && filepath.Clean(cmd) == filepath.Clean(exe)
}

// firstFileArg is the first argument that isn't a flag: the script an
// interpreter runs.
func firstFileArg(args []string) int {
	for i, a := range args {
		if !strings.HasPrefix(a, "-") {
			return i
		}
	}
	return -1
}

// localPath is a, when it is a path on this computer that exists: ~ is
// home, and a relative one is under base (none without it).
func localPath(a, base string) string {
	if a == "" || strings.Contains(a, "${") || strings.Contains(a, "://") {
		return ""
	}
	p := expand(a)
	if !filepath.IsAbs(p) {
		if base == "" {
			return ""
		}
		p = filepath.Join(base, p)
	}
	// a program on the PATH is often a link to the package's own script
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return ""
	}
	return r
}

// textFile is a file of text: a script, not a program, which the check
// can't read and which a server's command usually is.
func textFile(p string) bool {
	fi, err := os.Stat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	b := readHead(p, 4096)
	return len(b) > 0 && utf8.Valid(b[:max(0, len(b)-4)]) && !slices.Contains(b, 0)
}

// fileOrProject is the project a script is part of, when it has one near
// it, else the script alone: the code it imports is the server's too.
func fileOrProject(p string) place {
	h := realHome()
	d := filepath.Dir(p)
	for i := 0; i < 4; i++ {
		if d == h || holds(d, h) || filepath.Dir(d) == d {
			break
		}
		if projectRoot(d) {
			return place{path: d, shown: shownPath(d)}
		}
		d = filepath.Dir(d)
	}
	return place{path: p, shown: shownPath(p), file: true}
}

// projectRoot is whether d is a project's own folder: neither home nor a
// folder above it, with a file that says it is one.
func projectRoot(d string) bool {
	h := realHome()
	if d == h || holds(d, h) || filepath.Dir(d) == d {
		return false
	}
	for _, m := range projectMarks {
		if _, err := os.Stat(filepath.Join(d, m)); err == nil {
			return true
		}
	}
	return false
}

// realHome is home with its links followed, as localPath's paths are.
func realHome() string {
	if h, err := filepath.EvalSymlinks(home()); err == nil {
		return h
	}
	return filepath.Clean(home())
}

// holds is whether the folder outer has inner under it, a folder or a
// file (not outer itself).
func holds(outer, inner string) bool {
	return filepath.Clean(outer) != filepath.Clean(inner) && within(inner, outer)
}

// shownPath is p with home as ~, and / between folders.
func shownPath(p string) string {
	h := realHome()
	if rel, err := filepath.Rel(h, p); err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
		return "~/" + filepath.ToSlash(rel)
	}
	return filepath.ToSlash(p)
}

// ---- a runner's cache -----------------------------------------------------------

// cachedPackage is the package r runs, where the runner keeps it, when it
// is there already: the version asked for, else the newest kept.
func cachedPackage(s *Server, r skillscan.Run) (place, bool) {
	if r.PyPI {
		return uvCached(r)
	}
	var dirs []string
	// magpie runs an npx server's package itself (mcp_npx.go)
	if n, ok := readNpx(s); ok {
		dirs = append(dirs, filepath.Join(npxDir(n.spec), "node_modules", filepath.FromSlash(n.name)))
	}
	// a package of npm's registry, not a git or tarball address
	if !strings.ContainsAny(r.Name, `:#\`) && (!strings.Contains(r.Name, "/") || strings.HasPrefix(r.Name, "@") && strings.Count(r.Name, "/") == 1) {
		m, _ := filepath.Glob(filepath.Join(npmCache(), "_npx", "*", "node_modules", filepath.FromSlash(r.Name)))
		dirs = append(append(dirs, m...), bunCached(r.Name)...)
	}
	best, bestAt := "", int64(-1)
	for _, d := range dirs {
		v, at, ok := packageVersion(d)
		if !ok {
			continue
		}
		if r.Version != "" && v == strings.TrimPrefix(r.Version, "v") {
			best = d
			break
		}
		if r.Version == "" && at > bestAt {
			best, bestAt = d, at
		}
	}
	if best == "" {
		return place{}, false
	}
	v, _, _ := packageVersion(best)
	return place{path: best, shown: r.Name + "@" + v}, true
}

// packageVersion is the version an npm package's folder holds, and when
// it was put there.
func packageVersion(dir string) (string, int64, bool) {
	p := filepath.Join(dir, "package.json")
	fi, err := os.Stat(p)
	if err != nil {
		return "", 0, false
	}
	var m struct {
		Version string `json:"version"`
	}
	b := readHead(p, 1<<20)
	if json.Unmarshal(b, &m) != nil {
		return "", 0, false
	}
	return m.Version, fi.ModTime().UnixNano(), true
}

// npmCache is npm's cache folder, where npx keeps what it fetched (in
// _npx): $npm_config_cache, else %LOCALAPPDATA%\npm-cache on Windows and
// ~/.npm elsewhere.
func npmCache() string {
	for _, v := range []string{appdir.Getenv("NPM_CONFIG_CACHE"), os.Getenv("npm_config_cache")} {
		if filepath.IsAbs(v) {
			return v
		}
	}
	if runtime.GOOS == "windows" {
		if d := appdir.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "npm-cache")
		}
	}
	return filepath.Join(home(), ".npm")
}

// bunCached are the folders of name's versions in bun's cache
// ($BUN_INSTALL_CACHE_DIR, else $BUN_INSTALL/install/cache, else
// ~/.bun/install/cache): <name>@<version>@@@<n>.
func bunCached(name string) []string {
	dir := appdir.Getenv("BUN_INSTALL_CACHE_DIR")
	if !filepath.IsAbs(dir) {
		root := appdir.Getenv("BUN_INSTALL")
		if !filepath.IsAbs(root) {
			root = filepath.Join(home(), ".bun")
		}
		dir = filepath.Join(root, "install", "cache")
	}
	m, _ := filepath.Glob(filepath.Join(dir, filepath.FromSlash(name)+"@*"))
	return m
}

// uvCache is uv's cache folder: $UV_CACHE_DIR, else $XDG_CACHE_HOME/uv,
// else %LOCALAPPDATA%\uv\cache on Windows and ~/.cache/uv elsewhere.
func uvCache() string {
	if d := appdir.Getenv("UV_CACHE_DIR"); filepath.IsAbs(d) {
		return d
	}
	if d := appdir.Getenv("XDG_CACHE_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "uv")
	}
	if runtime.GOOS == "windows" {
		if d := appdir.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "uv", "cache")
		}
	}
	return filepath.Join(home(), ".cache", "uv")
}

// uvCached is the wheel uv unpacked for r, in its cache's archive: each
// folder there is one wheel, its .dist-info named for the package.
func uvCached(r skillscan.Run) (place, bool) {
	if strings.ContainsAny(r.Name, `:/\`) {
		return place{}, false
	}
	norm := strings.NewReplacer("-", "_", ".", "_").Replace(strings.ToLower(r.Name))
	var pat strings.Builder
	for _, c := range norm {
		if unicode.IsLetter(c) {
			pat.WriteString("[" + string(c) + string(unicode.ToUpper(c)) + "]")
		} else {
			pat.WriteRune(c)
		}
	}
	m, _ := filepath.Glob(filepath.Join(uvCache(), "archive-v*", "*", pat.String()+"-*.dist-info"))
	best, bestV, bestAt := "", "", int64(-1)
	for _, d := range m {
		v := strings.TrimSuffix(filepath.Base(d)[len(norm)+1:], ".dist-info")
		fi, err := os.Stat(d)
		if err != nil {
			continue
		}
		if r.Version != "" && v == r.Version {
			best, bestV = d, v
			break
		}
		if r.Version == "" && fi.ModTime().UnixNano() > bestAt {
			best, bestV, bestAt = d, v, fi.ModTime().UnixNano()
		}
	}
	if best == "" {
		return place{}, false
	}
	return place{path: filepath.Dir(best), shown: r.Name + "==" + bestV}, true
}

// ---- reading it -----------------------------------------------------------------

// scanServer is s's check: its settings, then the code it runs.
func scanServer(s *Server) *skillscan.Report {
	sc := skillscan.New()
	if sc.Off() || s.Plugin != "" || s.Bridge != "" {
		return sc.Report()
	}
	sc.Put(skillscan.Server(skillscan.Config{Command: s.Command, Args: s.Args, Env: s.Env, URL: s.URL, Headers: s.Headers})...)
	left, files := scanBytesMax, 0
	for _, p := range serverPlaces(s) {
		if p.file {
			b := readHead(p.path, min(skillFileMax, max(left, 64)))
			left -= len(b)
			files++
			sc.Add(p.shown, b)
			continue
		}
		addFolder(sc, p.path, p.shown+"/", &left, &files)
	}
	return sc.Report()
}

// serverMemo keeps each library server's report while its settings and
// the files it runs are as they were.
var serverMemo = struct {
	sync.Mutex
	m map[string]scanEntry
}{m: map[string]scanEntry{}}

func serverStamp(s *Server) string {
	b, _ := json.Marshal(struct {
		C, U    string
		A       []string
		E, H    map[string]string
		P, B, N string
	}{s.Command, s.URL, s.Args, s.Env, s.Headers, s.Plugin, s.Bridge, s.Name})
	var st strings.Builder
	st.Write(b)
	for _, p := range serverPlaces(s) {
		st.WriteString("\n" + p.path + "\n")
		if p.file {
			if fi, err := os.Stat(p.path); err == nil {
				st.WriteString(strconv.FormatInt(fi.Size(), 10) + " " + strconv.FormatInt(fi.ModTime().UnixNano(), 10))
			}
			continue
		}
		st.WriteString(folderStamp(p.path))
	}
	return st.String()
}

func scanLibraryServer(s *Server) *skillscan.Report { return memoServer(s.Name, s) }

// memoServer is s's report, kept by key while its settings and the files
// it runs are as they were.
func memoServer(key string, s *Server) *skillscan.Report {
	if !skillscan.On() {
		return offReport()
	}
	stamp := serverStamp(s)
	serverMemo.Lock()
	e, ok := serverMemo.m[key]
	serverMemo.Unlock()
	if ok && e.stamp == stamp && !e.report.Off {
		return e.report
	}
	r := scanServer(s)
	if !r.Off {
		serverMemo.Lock()
		serverMemo.m[key] = scanEntry{stamp, r}
		serverMemo.Unlock()
	}
	return r
}

// ScanServer is the check of the library's MCP server by its name.
func ScanServer(name string) (*skillscan.Report, error) {
	l, err := load()
	if err != nil {
		return nil, err
	}
	s := l.server(name)
	if s == nil {
		return nil, fmt.Errorf("no MCP server called %s in the library", name)
	}
	return scanLibraryServer(s), nil
}

// ScanServers is every library MCP server's check, by name: the ones with
// nothing found are left out.
func ScanServers() (map[string]ScanSummary, error) {
	l, err := load()
	if err != nil {
		return nil, err
	}
	out := map[string]ScanSummary{}
	for _, s := range l.MCP {
		r := scanLibraryServer(s)
		if len(r.Findings) == 0 {
			continue
		}
		w := r.Warns()
		out[s.Name] = ScanSummary{Warns: w, Notes: len(r.Findings) - w, Kinds: r.Kinds()}
	}
	return out, nil
}

// scan is the check of a server the agents have that the library
// doesn't (Hexguu on X), before it is brought in: its settings and the
// code it runs. A different one by its name in another agent has its
// findings after, each by its agent, as the row is all there is of it.
func (f Found) scan() *skillscan.Report {
	// no server's name has a NUL, so none is a library server's key
	r := memoServer("found\x00"+f.Server.Name, f.Server)
	if len(f.different) == 0 || r.Off {
		return r
	}
	// a copy: the kept report is every reader's
	sum := &skillscan.Report{Findings: append([]skillscan.Finding{}, r.Findings...), More: r.More}
	for _, s := range f.different {
		id := s.Agents[0]
		x := memoServer("found\x00"+s.Name+"\x00"+id, s)
		if x.Off {
			return x
		}
		name := id
		if t := targetByID(id); t != nil {
			name = t.Agent.Name
		}
		for _, one := range x.Findings {
			one.File = name + ": " + one.File
			sum.Findings = append(sum.Findings, one)
		}
		sum.More += x.More
	}
	return sum
}

// foundToScan are the agents' own servers the page lists (In your
// agents): one an agent's app puts there itself isn't one to bring in.
func foundToScan() ([]Found, error) {
	l, err := load()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(foundServers(l), func(f Found) bool { return f.Own }), nil
}

// ScanFoundServer is the check of one of them, by its name.
func ScanFoundServer(name string) (*skillscan.Report, error) {
	if !skillscan.On() {
		return offReport(), nil
	}
	fs, err := foundToScan()
	if err != nil {
		return nil, err
	}
	for _, f := range fs {
		if f.Server.Name == name {
			return f.scan(), nil
		}
	}
	return nil, fmt.Errorf("no MCP server called %s outside the library", name)
}

// ScanFoundServers is every one's check, by name: the ones with nothing
// found are left out. The check off, no agent's settings are read for it.
func ScanFoundServers() (map[string]ScanSummary, error) {
	out := map[string]ScanSummary{}
	if !skillscan.On() {
		return out, nil
	}
	fs, err := foundToScan()
	if err != nil {
		return nil, err
	}
	for _, f := range fs {
		if r := f.scan(); len(r.Findings) > 0 {
			out[f.Server.Name] = SummaryOf(r)
		}
	}
	return out, nil
}

// ScanMarketServer is the check of a market server before it is added, as
// adding it with values would make it. Its package is read only where a
// runner has it already: nothing is fetched for the check.
func ScanMarketServer(id string, values map[string]string) (*skillscan.Report, error) {
	_, s, err := filledServer(id, values, false)
	if err != nil {
		return nil, err
	}
	return scanServer(&s), nil
}
