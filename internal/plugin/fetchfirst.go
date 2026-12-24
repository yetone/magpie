package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/update"
)

// An install asks its registry before it takes installMu. Bun fetches and
// installs in one command, and a registry that took the ask and never
// answered held that command, and every other plugin's install, update
// and removal behind it, for the 5 minutes the page gives one (#11353). So
// the package is added in a folder of its own first (fetchFirst), which
// brings all of it into Bun's install cache, and with installMu held Bun
// only puts it in plugins/ from there, with --offline. A registry that
// says nothing holds up its own plugin alone.

// fetched is what an install had of its package before installMu.
type fetched struct {
	// ctx is the install's, for the add in plugins/: with npm's own
	// registry when that is where the package was had (npmOwn), and with
	// what was had of it (wanted)
	ctx context.Context
	// npm is why npm didn't give a community package, dist its tarball
	// from the community repo's dist branch, had in its place (fetchDist),
	// and distErr why that branch didn't give it either
	npm     error
	dist    *distTarball
	distErr error
}

// wanted is what a bun run in plugins/ is to install from the cache.
type wanted struct {
	name string
	// pkg is the package fetched, also when its version can't be told and
	// name is ""
	pkg string
	// version is the one fetched, or commit for a git plugin; both ""
	// when whatever the cache has will do
	version, commit string
	// only is why nothing was fetched: the cache is all there is then,
	// and Bun isn't run online with installMu held to hear it again
	only error
}

type wantedKey struct{}

func (f *fetched) want(w wanted) *fetched {
	f.ctx = context.WithValue(f.ctx, wantedKey{}, &w)
	return f
}

func wantedOf(ctx context.Context) *wanted {
	w, _ := ctx.Value(wantedKey{}).(*wanted)
	return w
}

// fromCache runs the bun command args names in plugins/ from Bun's cache
// alone, when ctx says what is to come from there. ok is whether it did
// what it was run for: Bun exited 0, and the version there now is the one
// fetched, not an older one the cache or bun.lock has. When it isn't, err
// is why there is nothing to run online for (wanted.only), or nil: a Bun
// that can't finish offline (another plugin's files gone from the cache, a
// cache turned off, a bun.lock that has a dependency at another version)
// is run as it was before there was a cache to go by. installMu held.
func fromCache(ctx context.Context, bun string, args ...string) (ok bool, err error) {
	w := wantedOf(ctx)
	if w == nil {
		return false, nil
	}
	out, rerr := bunCommand(ctx, bun, Dir(), slices.Insert(slices.Clone(args), 2, "--offline")...).CombinedOutput()
	if rerr == nil && w.in() {
		return true, nil
	}
	if w.only != nil {
		return false, w.only
	}
	log.Printf("plugins: %s: not put in from Bun's cache, so asked for again: %v: %s", w.name, rerr, bunSaid(string(out), 3))
	return false, nil
}

// in is whether plugins/ has what was wanted.
func (w *wanted) in() bool {
	at := filepath.Join(Dir(), "node_modules", filepath.FromSlash(w.name))
	switch {
	case w.commit != "":
		return SameCommit(w.commit, tagCommit(at))
	case w.version != "":
		v, _ := versionAt(at)
		return v == w.version
	}
	_, err := os.Stat(filepath.Join(at, "package.json"))
	return err == nil
}

// offlineSince is the first Bun with --offline. An older one takes the
// flag for nothing and goes online (1.4.0 does).
const offlineSince = "1.4.1"

func knowsOffline() bool {
	v := BunInUse()
	return v != "" && !update.Newer(offlineSince, v)
}

// fetchFirst has Bun fetch spec into its cache, with nothing of plugins/
// touched and no installMu held; vouched is the tarball to install in
// place of npm's (refuseMalware). The error is final: nothing answered, and
// the cache can't stand in. standing is whether the copy the cache has will
// do then, whatever its version. When Bun was answered and still failed,
// there is no error: the add in plugins/ is made online as it always was,
// where bun.lock may do what the fetch couldn't, and gives the reason.
func fetchFirst(ctx context.Context, bun, spec string, vouched *distTarball, standing bool) (*fetched, error) {
	f := &fetched{ctx: ctx}
	if vouched != nil {
		f.dist = vouched
		return f, f.fetchTarball(bun)
	}
	if IsPath(spec) {
		return f, nil
	}
	got, err := fetchAlone(ctx, bun, spec, nil)
	if err != nil && mirrorBehind(err) {
		own := npmOwn(ctx)
		if got, err = fetchAlone(own, bun, spec, nil); err == nil {
			f.ctx = own
		}
	}
	if IsGit(spec) && KeepsHere(ctx) {
		// which package it is has to be known before it is in plugins/, in
		// place of the one there: one that couldn't be fetched isn't tried
		// there again
		if err == nil {
			err = notHere(ctx, got.pkg)
		}
		if err != nil {
			return f, err
		}
	}
	if err == nil {
		if !IsGit(spec) && got.name != "" && (!testing.Testing() || advisoryInTests) {
			// asked here, so that afterInstall has the answer
			_ = CheckVersion(ctx, got.name, got.version)
		}
		if got.name == "" || !knowsOffline() {
			return f, nil
		}
		return f.want(*got), nil
	}
	if ctx.Err() != nil {
		return f, err
	}
	var ue *BunUnstartableError
	name, version, ours := distWanted(spec)
	if ours && !minAge.MatchString(err.Error()) && !errors.As(err, &ue) {
		t, derr := fetchDist(ctx, name, version)
		f.dist, f.distErr = &t, derr
		if derr == nil {
			f.npm = err
			return f, f.fetchTarball(bun)
		}
	}
	if !unanswered(err) {
		return f, nil
	}
	w := wanted{name: Name(spec), only: err}
	if want := strings.TrimPrefix(strings.TrimPrefix(spec, w.name), "@"); !IsGit(spec) && exactVersion.MatchString(want) {
		w.version = want
	}
	if w.version == "" && !standing {
		if f.distErr != nil {
			err = fmt.Errorf("%w (and from the community repo's dist branch: %w)", err, f.distErr)
		}
		return f, err
	}
	if !knowsOffline() {
		return f, nil
	}
	return f.want(w), nil
}

// fetchTarball is fetchFirst for f.dist, whose bytes are here: what it
// depends on is had of the registry. One that doesn't answer isn't the end
// of it: plugins/ may have all of that already.
func (f *fetched) fetchTarball(bun string) error {
	_, err := fetchAlone(f.ctx, bun, "./dist/"+f.dist.file, f.dist)
	if f.ctx.Err() != nil {
		return err
	}
	if err != nil && !unanswered(err) || !knowsOffline() {
		return nil
	}
	f.want(wanted{name: f.dist.name, version: f.dist.version, only: err})
	return nil
}

// addDist adds the community package npm didn't give: the tarball had
// already, or else had now (installDist). installMu held.
func (f *fetched) addDist(ctx context.Context, bun, name, version string) (string, error) {
	switch {
	case f.dist == nil:
		return installDist(ctx, bun, name, version)
	case f.distErr != nil:
		return f.dist.version, f.distErr
	}
	return f.dist.version, f.dist.add(f.ctx, bun)
}

// goneFrom is whether spec's package is one of plugins/'s whose copy isn't
// there: the one in Bun's cache is as good as any while nothing answers.
func goneFrom(spec string) bool {
	name := Name(spec)
	deps, err := pkgDeps()
	if _, had := deps[name]; err != nil || !had {
		return false
	}
	v, known := installedVersion(name)
	return known && v == ""
}

// unanswered is whether a fetch failed with no answer to go by: a
// connection cut or left silent (downloadCut), or git's failure to reach
// a repository.
func unanswered(err error) bool {
	return downloadCut(err) || bunSays(err, bunGitFailed) || errors.As(err, new(*hostQuiet))
}

// wentSilent is whether Bun, or the git it runs, gave up on a server that
// sent nothing for silentFor, at each try it made, or the server had sent
// nothing for other plugins just before (hostQuiet).
func wentSilent(err error) bool { return bunSays(err, bunSilent) || errors.As(err, new(*hostQuiet)) }

var (
	bunGitFailed = lazyre.New(`(?m)^\s*error: (?:"git [a-z]+" for ".*" failed|git failed with exit code|[A-Za-z]+ (?:cloning|fetching) repository for )`)
	bunSilent    = lazyre.New(`(?m)^\s*(?:error: Timeout downloading (?:package manifest|tarball) |fatal: .*Operation too slow\.)`)
)

// bunSays is whether re is in err or in what any bun run in it said.
func bunSays(err error, re *lazyre.RE) bool {
	return slices.ContainsFunc(bunWords(err), re.MatchString)
}

// bunWords is err's own words and all that each bun run in it said.
func bunWords(err error) []string {
	if err == nil {
		return nil
	}
	out := []string{ansi.ReplaceAllString(err.Error(), "")}
	walkBunRuns(err, func(r *bunRunError) { out = append(out, ansi.ReplaceAllString(r.out, "")) })
	return out
}

// silentFor is how long, in seconds, a server may send nothing before Bun
// gives a request up, and silentAgain how often Bun asks once more: Bun
// has no limit of its own, and waited on a registry that took the ask for
// as long as it was let. Any byte starts the wait again, so a slow one is
// never cut off; git's servers send one every 5 seconds while they pack.
const (
	silentFor   = "60"
	silentAgain = "2"
)

// silenceEnv is what holds a bun that downloads, and the git it runs, to
// silentFor. One env sets already stays the user's.
func silenceEnv(env []string) []string {
	var out []string
	for _, kv := range [][2]string{
		{"BUN_CONFIG_HTTP_IDLE_TIMEOUT", silentFor},
		{"BUN_CONFIG_HTTP_RETRY_COUNT", silentAgain},
		{"GIT_HTTP_LOW_SPEED_LIMIT", "1"},
		{"GIT_HTTP_LOW_SPEED_TIME", silentFor},
	} {
		if !envSet(env, kv[0]) {
			out = append(out, kv[0]+"="+kv[1])
		}
	}
	return out
}

// cacheUse is read-held from a fetch until its package is in plugins/:
// pruneInstallCache, which takes out every version plugins/ doesn't have,
// leaves the cache to the next install meanwhile.
var cacheUse sync.RWMutex

// fetchPrefix starts the name of each folder a fetch is made in, beside
// Bun's cache; the pid of the magpie that made it follows.
const fetchPrefix = "fetch-"

// fetchDirs are this magpie's fetch folders in use; fetchDirsMu is held
// while one is made or left ones are looked for, so that a new one isn't
// taken for left.
var (
	fetchDirsMu sync.Mutex
	fetchDirs   = map[string]bool{}
)

func dropFetchDir(dir string) {
	fetchDirsMu.Lock()
	defer fetchDirsMu.Unlock()
	_ = os.RemoveAll(dir)
	delete(fetchDirs, dir)
}

// fetchAlone adds what (a spec, or t's tarball) with bun in a folder of
// its own, which is taken away again, and says what came: Bun's cache has
// it then, and all it depends on. The folder has the settings plugins/ has
// for Bun, so it is asked of the same registry, as the same user; it is
// the user's alone for that, as they can have a token in them. Scripts
// aren't run here. Nothing said, and no error, is a folder that couldn't
// be made: there was no fetch.
func fetchAlone(ctx context.Context, bun, what string, t *distTarball) (*wanted, error) {
	sweepFetches()
	dir, err := fetchDir(t)
	if err != nil {
		log.Printf("plugins: %s is fetched in plugins/ itself: %v", what, err)
		return &wanted{}, nil
	}
	defer dropFetchDir(dir)
	from := what
	if t != nil {
		from = t.name // what it depends on is the registry's
	}
	if err := askHost(ctx, from, Name(from), func() error {
		host := downloadHost(ctx, from)
		defer downloading(ctx, from, host)()
		err := bunAddIn(ctx, bun, dir, what)
		if wentSilent(err) {
			return &silentAt{err, silentHost(ctx, host, err)}
		}
		return err
	}); err != nil {
		return nil, err
	}
	var pj struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil || json.Unmarshal(b, &pj) != nil || len(pj.Dependencies) != 1 {
		return &wanted{}, nil
	}
	w := &wanted{}
	for w.name = range pj.Dependencies {
	}
	w.pkg = w.name
	at := filepath.Join(dir, "node_modules", filepath.FromSlash(w.name))
	if IsGit(what) {
		w.commit = tagCommit(at)
	} else {
		w.version, _ = versionAt(at)
	}
	if w.version == "" && w.commit == "" {
		return &wanted{pkg: w.pkg}, nil
	}
	return w, nil
}

// fetchDir makes the folder of a fetch: plugins/'s own settings for Bun,
// none of its packages, and t's tarball where t is what is fetched.
func fetchDir(t *distTarball) (dir string, err error) {
	root := appdir.Runtime("bun")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", err
	}
	fetchDirsMu.Lock()
	if dir, err = os.MkdirTemp(root, fetchPrefix+strconv.Itoa(os.Getpid())+"-"); err == nil { // 0700
		fetchDirs[dir] = true
	}
	fetchDirsMu.Unlock()
	if err != nil {
		return "", err
	}
	defer func(made string) {
		if err != nil {
			dropFetchDir(made)
		}
	}(dir)
	// what plugins/'s package.json says besides its packages: overrides,
	// resolutions
	pj := map[string]json.RawMessage{}
	if b, err := os.ReadFile(filepath.Join(Dir(), "package.json")); err == nil {
		_ = json.Unmarshal(b, &pj)
	}
	for _, k := range []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies", "patchedDependencies", "workspaces", "scripts"} {
		delete(pj, k)
	}
	b, err := json.Marshal(pj)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), b, 0o600); err != nil {
		return "", err
	}
	es, err := os.ReadDir(Dir())
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	for _, e := range es {
		n := e.Name()
		if n != ".npmrc" && n != "bunfig.toml" && n != ".env" && !strings.HasPrefix(n, ".env.") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(Dir(), n))
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil {
			return "", err
		}
	}
	if t != nil {
		if err := os.Mkdir(filepath.Join(dir, "dist"), 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, "dist", t.file), t.b, 0o600); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// cloneName is the name Bun has git clone a repository, or check one out,
// under in the install cache, till it is whole. It is made afresh each
// time, so nothing uses one that was left, or takes it out.
var cloneName = lazyre.New(`\.[0-9a-fA-F]+-[0-9a-fA-F]+\.tmp`)

// dropClone takes out the clone or checkout at d, with the lock git has
// beside a checkout while it writes it, and says whether there was any of
// it.
func dropClone(d string) (was bool) {
	for _, p := range []string{d, d + ".index.lock"} {
		if _, err := os.Lstat(p); err == nil {
			was = true
			_ = os.RemoveAll(p)
		}
	}
	return was
}

// dropClones takes out the unfinished clones named in args, the command
// lines of what was ended with a bun run: no other install's. git takes its
// own away when it is asked to end, but gets no time to on Linux, where Bun
// has the kernel kill it once Bun is dead, nor on Windows (#11418).
func dropClones(args []string) {
	var dirs []string
	for _, a := range args {
		if name := cloneName.FindString(a); name != "" {
			dirs = append(dirs, filepath.Join(installCacheDir(), name))
		}
	}
	// looked at again till all are gone: git may be ending still
	for until := time.Now().Add(5 * time.Second); len(dirs) > 0 && time.Now().Before(until); time.Sleep(50 * time.Millisecond) {
		left := false
		for _, d := range dirs {
			left = dropClone(d) || left
		}
		if !left {
			return
		}
	}
}

// sweepClones takes out the unfinished clones left with nobody to take
// them out: magpie or Bun crashed, or was killed. The install cache is
// magpie's own, and in it one is known by Bun's name for it and by what git
// put there (gitMade), not by its age alone. One that a running process
// names is in use, and all are when who runs can't be told.
func sweepClones() {
	root := installCacheDir()
	es, _ := os.ReadDir(root)
	var left []string
	for _, e := range es {
		if !e.IsDir() || cloneName.FindString(e.Name()) != e.Name() {
			continue
		}
		d := filepath.Join(root, e.Name())
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > fetchLeft && gitMade(d) {
			left = append(left, d)
		}
	}
	if len(left) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ps, err := proc.Family(ctx)
	if err != nil {
		return
	}
	for _, d := range left {
		if !slices.ContainsFunc(ps, func(p proc.Kin) bool { return strings.Contains(p.Args, filepath.Base(d)) }) {
			dropClone(d)
		}
	}
}

// gitMade says whether d is a clone (a bare repository), or a package
// checked out (all of it, or git's lock is still beside it), or was to be
// one and has nothing in it.
func gitMade(d string) bool {
	for _, p := range []string{filepath.Join(d, "objects"), filepath.Join(d, "package.json"), d + ".index.lock"} {
		if _, err := os.Lstat(p); err == nil {
			return true
		}
	}
	es, err := os.ReadDir(d)
	return err == nil && len(es) == 0
}

// fetchLeft is how old a fetch's folder, or a clone's, is taken for left
// behind at, whoever made it.
const fetchLeft = 24 * time.Hour

// sweepFetches takes out the fetch folders a magpie that crashed, or was
// killed, left: they can hold a registry's token. The clones it left go
// too, unless an install is running.
func sweepFetches() {
	fetchDirsMu.Lock()
	defer fetchDirsMu.Unlock()
	root := appdir.Runtime("bun")
	es, err := os.ReadDir(root)
	if err != nil {
		return
	}
	running := false
	for _, e := range es {
		rest, ok := strings.CutPrefix(e.Name(), fetchPrefix)
		if !ok || !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		p, _, _ := strings.Cut(rest, "-")
		pid, err := strconv.Atoi(p)
		used := err == nil && pidAlive(pid)
		if pid == os.Getpid() {
			used = fetchDirs[dir]
		} else if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > fetchLeft {
			used = false
		}
		if !used {
			_ = os.RemoveAll(dir)
		}
		running = running || used
	}
	if !running {
		sweepClones()
	}
}
