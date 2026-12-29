package library

// Skills from any git repository (sunset on Discord): GitLab, a company's
// own GitLab on its intranet, Gitea, a bare repository on this machine.
// magpie can't ask such a host for a tarball or its commits the way it
// asks GitHub, so it runs the user's own git, which signs in to the host
// the way it does for the user (a credential helper, a token, an SSH key
// in the agent). The address is data: it reaches git as an argument after
// "--", never through a shell, and what git can't be told apart from an
// option, or a transport that runs a command, is refused before git runs.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	slash "path" // a repository's paths, always with /
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/gitaddr"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// gitPath is where git is, "" when it isn't here; a variable for tests.
var gitPath = func() string { return proc.FindTool("git") }

// gitTimeout is how long one git command may take before it is stopped:
// a host that never answers, or a sign-in no one can see, ends there.
var gitTimeout = 3 * time.Minute

var (
	// remoteHelper is git's <transport>::<address>, which hands the
	// address to a helper program (ext:: runs a command)
	remoteHelper = lazyre.New(`^[A-Za-z][A-Za-z0-9+.-]*::`)
	// scpLike is git's user@host:path for SSH
	scpLike = lazyre.New(`^(?:([\w.-]+)@)?([\w.-]+):(.+)$`)
	gitRef  = lazyre.New(`^[\w./+@-]+$`)
	// a commit, whole or abbreviated: up to 64 hex digits for a SHA-256
	// repository (#9159)
	hexRef = lazyre.New(`^[0-9a-fA-F]{7,64}$`)
)

// gitSchemes are the URL schemes a git source may have. file:// is a
// repository on this machine or a mounted share, which the user named.
var gitSchemes = map[string]bool{"https": true, "http": true, "ssh": true, "git": true, "git+ssh": true, "ssh+git": true, "file": true}

// gitSource reads a git repository out of what the user typed: a URL
// (https://host/group/sub/repo(.git), ssh://, git://, file://), SSH's
// git@host:group/repo.git, or host/group/repo. A GitLab page's
// /-/tree/<ref>/<path> (or /-/blob/…/SKILL.md), and Gitea's
// /src/branch/<ref>/<path>, name a branch and a folder in it; the ref is
// the first part after them, so a branch with a / in its name is read
// as a ref and a folder. ok is false for what isn't meant as one; an
// error is one that is, refused.
func gitSource(s string) (src Source, ok bool, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Source{}, false, nil
	}
	if strings.HasPrefix(s, "-") {
		return Source{}, true, fmt.Errorf("a repository's address can't start with -")
	}
	if remoteHelper.MatchString(s) {
		return Source{}, true, fmt.Errorf("magpie doesn't install from a git address with a transport (%s): give the repository's https or SSH address", s[:strings.Index(s, "::")+2])
	}
	if strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return Source{}, false, nil
	}
	repo, rest := s, ""
	for _, sep := range []string{"/-/tree/", "/-/blob/", "/src/branch/", "/src/tag/", "/src/commit/"} {
		if i := strings.Index(s, sep); i > 0 {
			repo, rest = s[:i], s[i+len(sep):]
			break
		}
	}
	repo = strings.TrimSuffix(repo, "/")
	if strings.HasSuffix(repo, "/-") { // https://host/group/repo/-/ alone
		repo = strings.TrimSuffix(repo, "/-")
	}
	if !strings.Contains(repo, "://") {
		// user@host:path, or host.name:path; a Windows drive (C:) is a
		// folder, never a host
		if m := scpLike.FindStringSubmatch(repo); m != nil && len(m[2]) > 1 && (m[1] != "" || strings.Contains(m[2], ".")) {
			if strings.HasPrefix(m[3], "-") || strings.HasPrefix(m[2], "-") {
				return Source{}, true, fmt.Errorf("a repository's address can't start with -")
			}
		} else if first, _, _ := strings.Cut(repo, "/"); strings.Contains(first, ".") && strings.Count(repo, "/") >= 2 {
			repo = "https://" + repo // gitlab.example.com/group/repo
		} else {
			return Source{}, false, nil
		}
	}
	if strings.Contains(repo, "://") {
		u, err := url.Parse(repo)
		if err != nil || u.Scheme == "" {
			return Source{}, false, nil
		}
		if !gitSchemes[strings.ToLower(u.Scheme)] {
			return Source{}, true, fmt.Errorf("magpie doesn't install from a %s:// address: give the repository's https or SSH address", u.Scheme)
		}
		if _, set := u.User.Password(); set {
			// it would be kept in library.json, shown on the page and
			// carried to a backup
			return Source{}, true, fmt.Errorf("leave the password or token out of the address: magpie runs your own git, which signs in with its credential helper or your SSH key")
		}
		// a token as the user name (https://ghp_…@host/…, #8178) has no
		// password to refuse it by, and a user name alone can't be told
		// from one: it is left out, and git signs in as it does for the
		// address without it
		repo = withoutUser(repo)
		if strings.ToLower(u.Scheme) != "file" && (u.Host == "" || strings.HasPrefix(u.Host, "-")) {
			return Source{}, true, fmt.Errorf("%s names no host", repo)
		}
		if strings.Trim(u.Path, "/") == "" {
			return Source{}, true, fmt.Errorf("%s names no repository", repo)
		}
	}
	src = Source{Kind: "git", Repo: repo}
	if rest != "" {
		ref, path, _ := strings.Cut(strings.Trim(rest, "/"), "/")
		if ref != "HEAD" {
			src.Ref = ref
		}
		if q := strings.IndexAny(path, "?#"); q >= 0 {
			path = path[:q]
		}
		src.Path = strings.Trim(strings.TrimSuffix(strings.TrimSuffix(path, "SKILL.md"), "/"), "/")
		if src.Ref != "" && (!gitRef.MatchString(src.Ref) || strings.HasPrefix(src.Ref, "-") || strings.Contains(src.Ref, "..")) {
			return Source{}, true, fmt.Errorf("%q isn't a branch or tag git can fetch", src.Ref)
		}
		if strings.Contains("/"+src.Path+"/", "/../") {
			return Source{}, true, fmt.Errorf("%q isn't a folder in the repository", src.Path)
		}
	}
	return src, true, nil
}

// withoutUser is addr without the user part of an http(s) address, the
// rest as written: https://ghp_…@host/group/repo is https://host/group/repo,
// and so is ghp_…@host/group/repo typed without https://, which
// gitSource reads as https. What magpie keeps of an address it installs
// from (library.json, the page, a sync or backup) never holds a token
// given as the user name (#8178); git's credential helper signs in
// without it. An SSH address keeps its user, as that is who it signs in
// as, and anything else is given back as it is. The plugin host keeps
// its specs the same way (gitaddr, #8194).
func withoutUser(addr string) string { return gitaddr.WithoutUser(addr) }

// userLeftOut is err from fetching what the user typed, saying so when
// the address's user part (a token, perhaps) was left out of the fetch.
func userLeftOut(input string, err error) error {
	if err == nil || withoutUser(strings.TrimSpace(input)) == strings.TrimSpace(input) {
		return err
	}
	return fmt.Errorf("%w (the user name or token in the address isn't used or kept: magpie keeps the address in its library, which is shown and backed up, so git signs in with its credential helper or an SSH key)", err)
}

// gitURL is a git source as the user can type it again: the repository,
// and its ref and folder as a GitLab page names them. An https address
// loses its .git there, so it opens the repository's page; GitLab and
// Gitea fetch it without one too.
func gitURL(s *Source) string {
	if s.Ref == "" && s.Path == "" {
		return s.Repo
	}
	ref := s.Ref
	if ref == "" {
		ref = "HEAD"
	}
	u := s.Repo
	if strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
		u = strings.TrimSuffix(u, ".git") // the page, not the clone
	}
	u += "/-/tree/" + ref
	if s.Path != "" {
		u += "/" + s.Path
	}
	return u
}

// sameGitRepo is whether two addresses are one repository: by host and
// path, however it is reached (https, SSH, with .git or without).
func sameGitRepo(a, b string) bool {
	if strings.EqualFold(strings.TrimSuffix(a, ".git"), strings.TrimSuffix(b, ".git")) {
		return true
	}
	ra, rb := remoteRepo(a), remoteRepo(b)
	return ra != "" && strings.EqualFold(ra, rb)
}

// gitHeads is the commit each git download is at, by its folder.
var gitHeads = struct {
	sync.Mutex
	m map[string]string
}{m: map[string]string{}}

func gitHeadOf(dir string) string {
	gitHeads.Lock()
	defer gitHeads.Unlock()
	return gitHeads.m[dir]
}

func noteGitHead(dir, sha string) {
	gitHeads.Lock()
	defer gitHeads.Unlock()
	for d := range gitHeads.m {
		if _, err := os.Stat(d); err != nil {
			delete(gitHeads.m, d) // a download removed since
		}
	}
	gitHeads.m[dir] = sha
}

// errNoGit is git missing from this computer.
func errNoGit() error {
	return errors.New("installing from a git repository runs git, and git isn't installed here (or isn't on PATH): install git and try again")
}

// gitEnv is the environment git runs in: the user's, so their credential
// helper, SSH agent and config work, with every question asked on a
// terminal turned off (no one sees it, and it would wait for ever), and
// git's messages in English, as magpie reads them.
func gitEnv(git string) []string {
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "LANGUAGE=C")
	if os.Getenv("GIT_SSH_COMMAND") == "" && os.Getenv("GIT_SSH") == "" {
		// ssh asks for a passphrase or a new host's key on the terminal:
		// BatchMode refuses instead. A core.sshCommand of the user's own
		// (a key for the intranet) is kept, which GIT_SSH_COMMAND would
		// override.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := proc.CommandContext(ctx, git, "config", "--global", "--get", "core.sshCommand")
		cmd.Env = env
		if out, _ := proc.OutputOf(cmd); strings.TrimSpace(string(out)) == "" {
			env = append(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
		}
	}
	return env
}

// runGit runs git with args in dir, and gives back its output, or an
// error saying plainly what went wrong for src. ctx ends (a timeout), and
// what git started ends with it.
func runGit(ctx context.Context, git string, env []string, dir string, src Source, args ...string) ([]byte, error) {
	out := &gitSays{}
	err := runGitTo(ctx, git, env, dir, src, out, args...)
	if out.over {
		return nil, fmt.Errorf("%s answered git with over %s", src.Repo, mb(int64(gitSaysMost)))
	}
	if err != nil {
		return nil, err
	}
	return out.b, nil
}

// runGitTo is runGit with git's output written to out as it comes. An out
// that fails ends git; it is out's to say why.
func runGitTo(ctx context.Context, git string, env []string, dir string, src Source, out io.Writer, args ...string) error {
	// A downloaded skill's scripts keep their LF bytes even when the
	// Windows user's own checkouts use CRLF (#8490)
	//
	// ProbeContext: git asks the host through git-remote-https or ssh, and
	// for a sign-in through the user's credential helper. Given up on, git
	// was killed alone and left them running for good, a macOS keychain
	// helper waiting for a dialog no one sees among them.
	cmd := proc.ProbeContext(ctx, git, append([]string{"-c", "protocol.ext.allow=never", "-c", "core.symlinks=false", "-c", "core.autocrlf=false"}, args...)...)
	cmd.Dir, cmd.Env = dir, env
	// the end of it says what went wrong; the host can write there too
	// ("remote: …"), for as long as git runs
	stderr := &tail{}
	cmd.Stdout, cmd.Stderr = out, stderr
	err := proc.RunOf(cmd)
	if err == nil {
		return nil
	}
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("git took over %s to fetch %s and was stopped", gitTimeout, src.Repo)
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return fmt.Errorf("couldn't run git: %w", err)
	}
	return gitError(src, stderr.text())
}

// errGitNoRoom is git's message that the disk it wrote on is full
// (Linux's and macOS's, a quota's, Windows').
var errGitNoRoom = errors.New("git ran out of space on the disk")

// gitFormatError is git refusing to fetch a repository of another
// object format than the folder fetched into was made with: server is
// the repository's, sha1 or sha256.
type gitFormatError struct{ server, said string }

func (e *gitFormatError) Error() string {
	return "git couldn't fetch a " + e.server + " repository into a folder of another object format (git said: " + e.said + ")"
}

// mismatchedFormat is git's message for it (LC_ALL=C: gitEnv).
var mismatchedFormat = lazyre.New(`mismatched algorithms: client \w+; server (sha1|sha256)\b`)

// gitError says what git's message means for the user.
func gitError(src Source, msg string) error {
	if m := mismatchedFormat.FindStringSubmatch(msg); m != nil {
		return &gitFormatError{server: m[1], said: gitSaid(msg)}
	}
	low := strings.ToLower(msg)
	said := gitSaid(msg)
	host := gitHost(src.Repo)
	switch {
	case strings.Contains(low, "no space left on device") || strings.Contains(low, "disk quota exceeded") ||
		strings.Contains(low, "not enough space on the disk"):
		return fmt.Errorf("%w (git said: %s)", errGitNoRoom, said)
	case strings.Contains(low, "xcrun: error") || strings.Contains(low, "invalid active developer path") || strings.Contains(low, "no developer tools were found"):
		return errors.New("installing from a git repository runs git, and git isn't installed here: install Apple's command line tools (xcode-select --install) and try again")
	case strings.Contains(low, "host key verification failed"):
		return fmt.Errorf("SSH doesn't know %s's host key yet: connect to it once with ssh or git in a terminal to accept it, then try again (git said: %s)", host, said)
	case strings.Contains(low, "could not read username") || strings.Contains(low, "could not read password") ||
		strings.Contains(low, "terminal prompts disabled") || strings.Contains(low, "authentication failed") ||
		strings.Contains(low, "permission denied") || strings.Contains(low, "access denied") ||
		strings.Contains(low, "the requested url returned error: 401") || strings.Contains(low, "the requested url returned error: 403"):
		return fmt.Errorf("git couldn't sign in to %s. magpie runs your own git, so sign in the way git does there (a credential helper or an SSH key that can read the repository), check `git clone %s` works in a terminal, and try again (git said: %s)", host, src.Repo, said)
	case strings.Contains(low, "couldn't find remote ref") || strings.Contains(low, "unknown revision"):
		return fmt.Errorf("%s has no branch or tag %s", src.Repo, src.Ref)
	case strings.Contains(low, "repository not found") || strings.Contains(low, "does not appear to be a git repository") ||
		strings.Contains(low, "not found") && strings.Contains(low, "repository") || strings.Contains(low, "returned error: 404"):
		return fmt.Errorf("there's no git repository at %s, or it can't be read without signing in (git said: %s)", src.Repo, said)
	case strings.Contains(low, "could not resolve host") || strings.Contains(low, "connection refused") ||
		strings.Contains(low, "connection timed out") || strings.Contains(low, "network is unreachable") || strings.Contains(low, "couldn't connect"):
		return fmt.Errorf("git couldn't reach %s (git said: %s)", host, said)
	}
	return fmt.Errorf("git couldn't fetch %s: %s", src.Repo, said)
}

// gitSaid is git's message, its last few lines, for an error.
func gitSaid(s string) string {
	var keep []string
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "hint:") {
			keep = append(keep, l)
		}
	}
	if len(keep) > 3 {
		keep = keep[len(keep)-3:]
	}
	out := strings.Join(keep, " / ")
	if r := []rune(out); len(r) > 400 {
		out = string(r[:399]) + "…"
	}
	if out == "" {
		out = "nothing"
	}
	return out
}

// gitHost is the host of a repository's address, for a message.
func gitHost(repo string) string {
	if u, err := url.Parse(repo); err == nil && u.Scheme != "" {
		if u.Host == "" {
			return repo
		}
		return u.Hostname()
	}
	if m := scpLike.FindStringSubmatch(repo); m != nil {
		return m[2]
	}
	return repo
}

// gitKeep is what fetchGit keeps of a repository over maxFetch.
type gitKeep struct {
	// folder keeps the folder src.Path whole, a plugin's (which is more
	// than its skills), rather than the skills under it; nothing is kept
	// of a whole repository over the limit
	folder bool
	// name keeps only the skills called that, when any is (skillFoldersOf)
	name string
}

// fetchGit fetches the repository's ref (its default branch when "")
// with the user's git, one commit deep, into a new folder, and gives it
// back without its .git: what GitHub's tarball would have. Links are
// checked out as small files holding where they point, as a tarball's
// are left out: never followed out of the folder.
//
// A repository whose files come to more than maxFetch (XYenon's on
// Discord, 254 MB) is checked out only as far as keep says: the folders
// of its skills under src.Path, as fetchSkillFiles fetches them from
// GitHub, or the folder src.Path. It is then in tooBig, and fetched
// again (an install after its probe, an update check) without its
// files' contents (a partial clone, --filter=blob:none): git asks the
// host for the files of the folders kept alone when it checks them out.
// The first fetch is whole, since a host that takes the filter but
// won't hand out a file on its own (allowAnySHA1InWant off) would fail
// every repository, a small one too; one that turns the filter away
// sends everything, and a partial fetch that fails is made whole again.
func fetchGit(ctx context.Context, src Source, keep gitKeep) (string, error) {
	git := gitPath()
	if git == "" {
		return "", errNoGit()
	}
	// git tells nothing of how far it has come: the page's bar doesn't fill
	dlStart(ctx, -1)
	env := gitEnv(git)
	if anonymous(ctx) || src.Anonymous {
		env = anonGitEnv(git)
	}
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	g := &gitFetch{ctx: ctx, git: git, env: env, src: src, keep: keep}
	if tooBig.has(src) && keep.folder && src.Path == "" {
		return "", g.wholeTooBig(nil) // found so this run
	}
	if tooBig.has(src) {
		dir, err := g.run(true)
		var kept *keepError
		var room *NoRoomError
		if err == nil || errors.As(err, &kept) || errors.As(err, &room) || ctx.Err() != nil ||
			!g.fetched && !strings.Contains(strings.ToLower(err.Error()), "filter") {
			return dir, err
		}
		// the host took the filter but couldn't hand out the files left
		// out (or this git has no --filter): all of it, as before
	}
	return g.run(false)
}

// gitFetch is one fetchGit.
type gitFetch struct {
	ctx     context.Context
	git     string
	env     []string
	src     Source
	keep    gitKeep
	fetched bool      // the last run's git fetch worked
	left    []LeftOut // the skills narrow left out as too big
}

// keepError is fetchGit refusing what it would keep as too big, rather
// than git failing.
type keepError struct{ msg string }

func (e *keepError) Error() string { return e.msg }

// run fetches into a new folder; filter leaves the files' contents out
// until a checkout asks for them, and checks out only what keep keeps.
func (g *gitFetch) run(filter bool) (string, error) {
	src := g.src
	g.fetched = false
	tmp, err := newDownload()
	if err != nil {
		return "", roomFor(src.Repo, err, 0)
	}
	fail := func(err error) (string, error) {
		os.RemoveAll(tmp)
		var kept *keepError
		if errors.As(err, &kept) {
			return "", err
		}
		if errors.Is(err, errGitNoRoom) {
			return "", noRoom(src.Repo, 0) // measured with tmp gone
		}
		return "", roomFor(src.Repo, err, 0)
	}
	git := func(args ...string) ([]byte, error) { return runGit(g.ctx, g.git, g.env, tmp, src, args...) }
	ref := src.Ref
	if ref == "" {
		ref = "HEAD"
	}
	var only []string
	if filter {
		only = []string{"--filter=blob:none"}
	}
	fetch := func(init ...string) error {
		if _, err := git(append([]string{"init", "-q"}, init...)...); err != nil {
			return err
		}
		_, err := git(append(append([]string{"fetch", "-q", "--depth", "1", "--no-tags"}, only...), "--", src.Repo, ref)...)
		if err != nil && strings.Contains(strings.ToLower(err.Error()), "shallow") {
			// a host that serves git over plain ("dumb") HTTP can't fetch
			// one commit deep: the whole history then
			_, err = git(append(append([]string{"fetch", "-q", "--no-tags"}, only...), "--", src.Repo, ref)...)
		}
		return err
	}
	// a SHA-256 repository (#9159) is fetched only into a folder made in
	// its object format, and git init makes SHA-1's. A ref of 64 hex
	// digits is one of its commits: a SHA-1 folder would ask for it as a
	// branch, and git would say there's none. For a branch or tag git
	// names the repository's format when it refuses, and the folder is
	// made again in that one.
	var format0 []string
	if len(ref) == 64 && hexRef.MatchString(ref) {
		format0 = []string{"--object-format=sha256"}
	}
	err = fetch(format0...)
	var format *gitFormatError
	if errors.As(err, &format) {
		if err = os.RemoveAll(filepath.Join(tmp, ".git")); err == nil {
			err = fetch("--object-format=" + format.server)
		}
	}
	if err != nil {
		return fail(err)
	}
	g.fetched = true
	narrow := filter
	var listed *gitList
	if !narrow {
		// every file's size is in the fetched objects: a repository over
		// the limit is never written out whole
		if listed, err = g.list(tmp, true); err != nil {
			return fail(err)
		}
		if listed.size > maxFetch || listed.files > maxFiles {
			if g.keep.folder && src.Path == "" {
				return fail(g.wholeTooBig(listed))
			}
			tooBig.add(src)
			narrow = true
		}
	}
	if narrow {
		err = g.narrow(tmp, listed)
	} else {
		listed = nil // not held while git writes the files
		err = g.checkout(tmp)
	}
	if err != nil {
		return fail(err)
	}
	out, err := git("rev-parse", "FETCH_HEAD")
	if err != nil {
		return fail(err)
	}
	if err := os.RemoveAll(filepath.Join(tmp, ".git")); err != nil {
		return fail(err)
	}
	noteGitHead(tmp, strings.TrimSpace(string(out)))
	if narrow && !g.keep.folder {
		noteLeftOut(tmp, g.left)
	}
	return tmp, nil
}

func (g *gitFetch) wholeTooBig(l *gitList) error {
	is := fmt.Sprintf("is over the %s or %d files", mb(maxFetch), maxFiles)
	switch {
	case l == nil: // found so earlier this run
	case l.size > maxFetch:
		is = "is " + mb(l.size) + ", over the " + mb(maxFetch)
	default:
		is = fmt.Sprintf("has %d files, over the %d", l.files, maxFiles)
	}
	return &keepError{fmt.Sprintf("%s %s magpie fetches whole: give the address of the folder in it you want", g.src.Repo, is)}
}

// narrow checks out of the fetched commit only what g.keep keeps (git's
// sparse checkout, its patterns read literally), and measures it. listed
// is what the commit holds, with the files' sizes: what is too big is
// then never written. nil is a fetch that left the files' contents out,
// whose sizes are known once they are there.
func (g *gitFetch) narrow(tmp string, listed *gitList) error {
	src := g.src
	g.left = nil
	if g.keep.folder && src.Path == "" {
		return g.wholeTooBig(listed)
	}
	if listed == nil {
		var err error
		if listed, err = g.list(tmp, false); err != nil {
			return err
		}
	}
	entries := listed.entries
	var sk skillFolders
	dirs := []string{src.Path}
	of := func(p string) string {
		if inRepoDir(p, src.Path) {
			return src.Path
		}
		return ""
	}
	if !g.keep.folder {
		var mds []string
		for _, e := range entries {
			if e.Type == "blob" && slash.Base(e.Path) == "SKILL.md" {
				mds = append(mds, e.Path)
			}
		}
		sk = skillFoldersOf(mds, src.Path, g.keep.name)
		dirs, of = sk.dirs, sk.of
	}
	// the other folders there, empty, as fetchSkillFiles leaves them
	empty := func(e gitEntry) bool {
		return e.Type == "tree" && inRepoDir(e.Path, src.Path) && (!sk.named || sk.has(e.Path))
	}
	files, folders := map[string]int{}, 0
	size := map[string]int64{}
	for _, e := range entries {
		if empty(e) {
			folders++
		}
		if e.Type != "blob" {
			continue
		}
		if d := of(e.Path); d != "" {
			files[d]++
			size[d] += max(e.Size, 0)
		}
	}
	left, err := g.fits(dirs, size)
	if err != nil {
		return err
	}
	out := map[string]bool{} // the skills left out
	for _, l := range left {
		out[dirOf(l)] = true
	}
	n := 0
	for d, m := range files {
		if !out[d] {
			n += m
		}
	}
	if most := max(n, folders); most > maxFiles {
		return &keepError{fmt.Sprintf("what to install from %s has %d files, over the %d magpie fetches", src.Repo, most, maxFiles)}
	}
	// a folder's line comes after those of the folders it is in, and the
	// last one that matches a file counts
	dirs = slices.Clone(dirs)
	slices.SortStableFunc(dirs, func(a, b string) int { return len(a) - len(b) })
	var patterns []string
	some := false
	for _, d := range dirs {
		if p, ok := sparsePattern(d); ok && out[d] {
			patterns = append(patterns, "!"+p)
		} else if ok {
			patterns, some = append(patterns, p), true
		}
	}
	if some {
		info := filepath.Join(tmp, ".git", "info")
		if err := os.MkdirAll(info, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(info, "sparse-checkout"), []byte(strings.Join(patterns, "\n")+"\n"), 0o644); err != nil {
			return err
		}
		if err := g.checkout(tmp, "-c", "core.sparseCheckout=true", "-c", "core.sparseCheckoutCone=false"); err != nil {
			return err
		}
	}
	// what was checked out, by the skill each file is in
	clear(size)
	walkFiles(tmp, func(rel string, n int64) { size[of(rel)] += n })
	for _, l := range left {
		size[dirOf(l)] = l.Size // not there
	}
	if left, err = g.fits(dirs, size); err != nil {
		return err
	}
	if len(left) > 0 {
		clear(out)
		for _, l := range left {
			out[dirOf(l)] = true
		}
		walkFiles(tmp, func(rel string, _ int64) {
			if out[of(rel)] {
				os.Remove(filepath.Join(tmp, filepath.FromSlash(rel)))
			}
		})
	}
	for _, e := range entries {
		if empty(e) {
			dst := filepath.Join(tmp, filepath.FromSlash(e.Path))
			if strings.HasPrefix(dst, tmp+string(filepath.Separator)) && !strings.HasPrefix(e.Path, ".git/") && e.Path != ".git" {
				if err := os.MkdirAll(dst, 0o755); err != nil {
					return err
				}
			}
		}
	}
	g.left = left
	return nil
}

// fits is the skills to leave out, of those in dirs, when size is what
// each one's files come to, or what is wrong when the others are still
// over maxFetch. A folder kept whole isn't left out, but refused.
func (g *gitFetch) fits(dirs []string, size map[string]int64) ([]LeftOut, error) {
	src := g.src
	if g.keep.folder {
		if n := size[src.Path]; n > maxFetch {
			return nil, &keepError{fmt.Sprintf("%s in %s is %s, over the %s magpie fetches", src.Path, src.Repo, mb(n), mb(maxFetch))}
		}
		return nil, nil
	}
	left, err := bigSkills(src, dirs, size)
	if err != nil {
		return nil, &keepError{err.Error()}
	}
	total := int64(0)
	for d, n := range size {
		if d != "" && n <= maxFetch {
			total += n
		}
	}
	if total > maxFetch {
		return nil, &keepError{skillsTooBig(src).Error()}
	}
	return left, nil
}

// dirOf is the folder of a skill left out, as skillFolders has it.
func dirOf(l LeftOut) string {
	if l.Path == "" {
		return "."
	}
	return l.Path
}

// sparsePattern is the pattern of git's sparse checkout (gitignore's, not
// cone mode's) for a repository's folder d and everything in it, or the
// file d, its name read literally.
func sparsePattern(d string) (string, bool) {
	if d == "." || d == "" {
		return "/*", true
	}
	if strings.ContainsAny(d, "\n\r") {
		return "", false // a line of the file can't hold it
	}
	var b strings.Builder
	b.WriteByte('/')
	for _, r := range d {
		if strings.ContainsRune(`\*?[ `, r) {
			b.WriteByte('\\') // a trailing space is dropped unless escaped
		}
		b.WriteRune(r)
	}
	return b.String(), true
}

// walkFiles calls fn with each file under dir, but git's own, by its path
// in the repository and its size.
func walkFiles(dir string, fn func(rel string, size int64)) {
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if fi.IsDir() && p == filepath.Join(dir, ".git") {
			return filepath.SkipDir
		}
		if fi.Mode().IsRegular() {
			if rel, err := filepath.Rel(dir, p); err == nil {
				fn(filepath.ToSlash(rel), fi.Size())
			}
		}
		return nil
	})
}

// gitRemoteHead asks the repository, with git ls-remote, which commit its
// ref (its default branch when "") is at now. A ref that is a commit is
// that commit.
func gitRemoteHead(src Source) (string, error) {
	if hexRef.MatchString(src.Ref) {
		return strings.ToLower(src.Ref), nil
	}
	git := gitPath()
	if git == "" {
		return "", errNoGit()
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	args := []string{"ls-remote", "--", src.Repo}
	if src.Ref == "" {
		args = append(args, "HEAD")
	} else {
		args = append(args, "refs/heads/"+src.Ref, "refs/tags/"+src.Ref, "refs/tags/"+src.Ref+"^{}")
	}
	env := gitEnv(git)
	if src.Anonymous {
		env = anonGitEnv(git)
	}
	out, err := runGit(ctx, git, env, os.TempDir(), src, args...)
	if err != nil {
		return "", err
	}
	refs := map[string]string{}
	for _, l := range strings.Split(string(out), "\n") {
		if sha, name, ok := strings.Cut(strings.TrimSpace(l), "\t"); ok {
			refs[name] = sha
		}
	}
	for _, k := range []string{"HEAD", "refs/tags/" + src.Ref + "^{}", "refs/heads/" + src.Ref, "refs/tags/" + src.Ref} {
		if sha := refs[k]; hexRef.MatchString(sha) {
			return sha, nil
		}
	}
	if src.Ref == "" {
		return "", fmt.Errorf("%s names no default branch", src.Repo)
	}
	return "", fmt.Errorf("%s has no branch or tag %s any more", src.Repo, src.Ref)
}

// checkGitSkill checks a skill from a git repository: git ls-remote says
// which commit its ref is at; one the skill was fetched at is current,
// and for another the repository is fetched and the skill's folder
// compared with the library's, since a commit elsewhere in the repository
// doesn't change it. When its files are the repository's, it gives back
// the commit they're at and their hash, for the library to keep.
func checkGitSkill(s *Skill, f *fetcher, asked map[string]string) (SkillCheck, string, string) {
	src := *s.Source
	c := SkillCheck{Name: s.Name, Status: "unknown"}
	head, ok := asked[src.Ref]
	if !ok {
		var err error
		if head, err = gitRemoteHead(src); err != nil {
			c.Error = err.Error()
			return c, "", ""
		}
		asked[src.Ref] = head
	}
	c.Commit = head
	if s.Commit != "" && strings.EqualFold(s.Commit, head) {
		c.Status = "current"
		return c, "", ""
	}
	tmp, err := f.fetch(src)
	if err != nil {
		c.Error = err.Error()
		return c, "", ""
	}
	from := filepath.Join(tmp, filepath.FromSlash(src.Path))
	if _, ok := readMeta(from); !ok {
		if goneFrom(tmp, src.Path) {
			return goneCheck(&GoneError{Name: s.Name, Source: src.Repo}), "", ""
		}
		c.Error = fmt.Sprintf("%s has no SKILL.md at %s any more", src.Repo, src.Path)
		return c, "", ""
	}
	have := s.Hash
	if have == "" {
		have = hashDir(skillDir(s.Name))
	}
	if theirs := s.fetchedHash(from); theirs == "" || theirs != have {
		c.Status = "update"
		return c, "", ""
	}
	c.Status = "current"
	if h := gitHeadOf(tmp); h != "" {
		c.Commit = h
	}
	return c, c.Commit, have
}

// isGit is whether what the user typed is a git repository's address
// magpie fetches from.
func isGit(s string) bool {
	_, ok, err := gitSource(s)
	return ok && err == nil
}

// RemoteSkillSource refuses, for skills installed by a caller that isn't
// this computer's user (the management API's Library key, new_niu_ma on
// X), a source that isn't a repository on another host reached over
// https: a folder on this computer, a file:// address, or an SSH one,
// which git reaches with this computer's own key.
func RemoteSkillSource(input string) error {
	input = strings.TrimSpace(skillsCommand(input))
	if dir := expand(input); input == "" || filepath.IsAbs(dir) || filepath.VolumeName(dir) != "" {
		return fmt.Errorf("give a skills repository's https address: a folder on this computer is installed from the app")
	}
	if src, ok := githubSource(input); ok {
		owner, repo, _ := strings.Cut(src.Repo, "/")
		if strings.HasPrefix(owner, ".") || strings.HasPrefix(repo, ".") {
			return fmt.Errorf("%s isn't a GitHub repository", input)
		}
		return nil
	}
	src, ok, err := gitSource(input)
	if err != nil {
		return err
	}
	if u, perr := url.Parse(src.Repo); !ok || perr != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return fmt.Errorf("give a skills repository's https address: %s isn't one", input)
	}
	return nil
}
