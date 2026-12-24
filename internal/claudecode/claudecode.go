// Package claudecode finds the Claude Code magpie's Claude subscription
// runs, and downloads Anthropic's own build of it when the user asks, for a
// machine with none: a server or a container (Jorben on Discord).
//
// The build comes from where Anthropic's installer (claude.ai/install.sh)
// takes it: the release's manifest.json names each platform's SHA-256 and
// size, and the binary is checked against both before it is kept. It is
// kept in magpie's cache folder, not on PATH: it is what the bridge, the
// sign-in and `magpie claude` run, and the Agents page doesn't take
// ~/.claude for an uninstall's leftover while it is here (agent's
// cliHeld). While magpie serves, it
// keeps that download at the newest release (KeepCurrent), as Claude
// Code's own updater would, which magpie's runs turn off, passing over a
// release that doesn't load the helper's tap (preload.go).
package claudecode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/libc"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/stall"
)

// Base is where Anthropic publishes Claude Code's builds, as its installer
// downloads them; a var for tests.
var Base = "https://downloads.claude.ai/claude-code-releases"

// Root is the folder magpie keeps the Claude Code it downloaded in, one
// folder per version.
func Root() string { return filepath.Join(appdir.Cache(), "claude-code") }

func exeName(goos string) string {
	if goos == "windows" {
		return "claude.exe"
	}
	return "claude"
}

var versionRe = lazyre.New(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)

// Downloaded is the Claude Code magpie downloaded and its version, or ""
// when there is none: the newest of Root's versions that has the binary,
// passing over one that doesn't load the helper's tap (preload.go) while
// one that does is here.
func Downloaded() (path, version string) {
	ents, err := os.ReadDir(Root())
	if err != nil {
		return "", ""
	}
	no := refused()
	var anyPath, anyVersion string
	for _, e := range ents {
		v := e.Name()
		if !e.IsDir() || !versionRe.MatchString(v) {
			continue
		}
		p := filepath.Join(Root(), v, exeName(runtime.GOOS))
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			continue
		}
		if anyVersion == "" || newer(v, anyVersion) {
			anyPath, anyVersion = p, v
		}
		if slices.Contains(no, v) {
			continue
		}
		if version == "" || newer(v, version) {
			path, version = p, v
		}
	}
	if path == "" {
		// none loads it: replies are told whole, but they are told
		return anyPath, anyVersion
	}
	return path, version
}

// newer is whether version a is after b (numbers compared one by one).
func newer(a, b string) bool {
	pa, pb := strings.SplitN(strings.SplitN(a, "-", 2)[0], ".", 3), strings.SplitN(strings.SplitN(b, "-", 2)[0], ".", 3)
	for i := range 3 {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			return x > y
		}
	}
	return a > b
}

// Find is the Claude Code to run on this machine: the user's own (on PATH
// or where its installers put it, the newest of them: Own), else the one
// magpie downloaded; "" when there is neither. With magpie's download
// turned off (DownloadOff) only the user's own is run: one magpie
// downloaded before is left where it is, unrun and not kept current,
// until the user deletes it (Remove).
func Find() string {
	if p := Own(); p != "" {
		return p
	}
	if DownloadOff() {
		return ""
	}
	p, _ := Downloaded()
	return p
}

// InstallHint is what an error about a missing Claude Code adds: how to
// have magpie download it.
const InstallHint = "or run `magpie claude-code install` to download Anthropic's own build for magpie"

// DownloadOff is whether magpie downloads no Claude Code of its own:
// "Download Claude Code automatically" turned off in the Claude
// subscription's Advanced (settings.ClaudeCodeNoDownload; Alex on
// Discord). Then nothing here downloads one (install refuses with
// ErrDownloadOff), KeepCurrent leaves the cache alone and Find runs only
// the user's own. A var for tests.
var DownloadOff = settings.ClaudeCodeDownloadOff

// InstallCommand is Anthropic's own one-line installer for this system,
// as Claude Code's docs give it: PowerShell's on Windows, the shell's
// elsewhere.
func InstallCommand() string {
	if runtime.GOOS == "windows" {
		return "irm https://claude.ai/install.ps1 | iex"
	}
	return "curl -fsSL https://claude.ai/install.sh | bash"
}

// Hint is what an error about a missing Claude Code ends with: InstallHint
// while magpie may download it, else the install command to run.
func Hint() string {
	if DownloadOff() {
		return "install it with `" + InstallCommand() + "`"
	}
	return InstallHint
}

// ErrDownloadOff is a download refused because the user turned magpie's
// download of Claude Code off.
var ErrDownloadOff = errors.New("magpie downloads no Claude Code: \"Download Claude Code automatically\" is off")

// Platform is the name Anthropic's manifest gives the build for goos/goarch
// (musl: a Linux whose C library is musl, as Alpine's).
func Platform(goos, goarch string, musl bool) (string, error) {
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[goarch]
	if arch == "" {
		return "", fmt.Errorf("Claude Code has no build for %s/%s", goos, goarch)
	}
	switch goos {
	case "darwin":
		return "darwin-" + arch, nil
	case "linux":
		if musl {
			return "linux-" + arch + "-musl", nil
		}
		return "linux-" + arch, nil
	case "windows":
		return "win32-" + arch, nil
	}
	return "", fmt.Errorf("Claude Code has no build for %s", goos)
}

// Release is a build of Claude Code for this machine, as the manifest
// names it.
type Release struct {
	Version  string
	Platform string
	URL      string
	Checksum string // SHA-256, hex
	Size     int64
}

// Latest asks for the newest release (the "latest" channel, Claude Code's
// own default) and its build for this machine. A release found not to load
// the helper's tap (preload.go) gives way to lastLoading, the newest known
// to.
func Latest(ctx context.Context) (Release, error) {
	return latest(ctx, runtime.GOOS, runtime.GOARCH, libc.Musl())
}

func latest(ctx context.Context, goos, goarch string, musl bool) (Release, error) {
	platform, err := Platform(goos, goarch, musl)
	if err != nil {
		return Release{}, err
	}
	v, err := latestVersion(ctx)
	if err != nil {
		return Release{}, err
	}
	if no := refused(); slices.Contains(no, v) && !slices.Contains(no, lastLoading) && newer(v, lastLoading) {
		v = lastLoading
	}
	return releaseOf(ctx, v, platform, goos)
}

// newest is latest, whether or not the release loads the helper's tap.
func newest(ctx context.Context, goos, goarch string, musl bool) (Release, error) {
	platform, err := Platform(goos, goarch, musl)
	if err != nil {
		return Release{}, err
	}
	v, err := latestVersion(ctx)
	if err != nil {
		return Release{}, err
	}
	return releaseOf(ctx, v, platform, goos)
}

// latestVersion is the newest release's version.
func latestVersion(ctx context.Context) (string, error) {
	b, err := get(ctx, Base+"/latest", 256)
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(b))
	if !versionRe.MatchString(v) {
		// an HTML page in its place: a region downloads.claude.ai doesn't serve
		return "", fmt.Errorf("%s/latest didn't name a version (got %q): downloads.claude.ai may not be reachable from here", Base, short(v))
	}
	return v, nil
}

// releaseOf is release v's build for platform, as its manifest names it.
func releaseOf(ctx context.Context, v, platform, goos string) (Release, error) {
	b, err := get(ctx, Base+"/"+v+"/manifest.json", 1<<20)
	if err != nil {
		return Release{}, err
	}
	var m struct {
		Platforms map[string]struct {
			Binary   string `json:"binary"`
			Checksum string `json:"checksum"`
			Size     int64  `json:"size"`
		} `json:"platforms"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return Release{}, fmt.Errorf("Claude Code %s's manifest: %w", v, err)
	}
	p, ok := m.Platforms[platform]
	if !ok {
		return Release{}, fmt.Errorf("Claude Code %s has no %s build", v, platform)
	}
	if ok, _ := regexp.MatchString(`^[0-9a-f]{64}$`, p.Checksum); !ok {
		return Release{}, fmt.Errorf("Claude Code %s's manifest has no checksum for %s", v, platform)
	}
	if p.Size <= 0 {
		return Release{}, fmt.Errorf("Claude Code %s's manifest has no size for %s", v, platform)
	}
	bin := p.Binary
	if bin == "" || strings.ContainsAny(bin, `/\`) {
		bin = exeName(goos)
	}
	return Release{Version: v, Platform: platform, URL: Base + "/" + v + "/" + platform + "/" + bin, Checksum: p.Checksum, Size: p.Size}, nil
}

func short(s string) string {
	if len(s) > 60 {
		return s[:60] + "…"
	}
	return s
}

func get(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s: larger than expected", url)
	}
	return b, nil
}

// Install downloads r into Root, checks its size and SHA-256 against the
// manifest's, and keeps it as the Claude Code magpie runs when the machine
// has none of its own; the versions downloaded before are removed. progress,
// when set, is told the bytes so far. It returns the binary's path: of
// lastLoading's in r's place when r doesn't load the helper's tap
// (installLoading).
func Install(ctx context.Context, r Release, progress func(done int64)) (string, error) {
	exe, err := installLoading(ctx, r, progress)
	if err == nil {
		prune(filepath.Base(filepath.Dir(exe)))
	}
	return exe, err
}

// installLoading is install, then asks the build whether it loads the
// helper's tap (preload.go). One that doesn't is listed, and Latest's
// release, which is then lastLoading, is installed in its place and r's
// removed. Where that can't be had, r's stays: it runs, its replies told
// whole.
func installLoading(ctx context.Context, r Release, progress func(done int64)) (string, error) {
	exe, err := install(ctx, r, progress)
	if err != nil {
		return "", err
	}
	if loads, known := loadsPreload(exe); loads || !known {
		return exe, nil
	}
	refuse(r.Version)
	lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	b, err := keep.latest(lctx)
	cancel()
	if err != nil {
		log.Printf("Claude Code %s doesn't load magpie's tap (#9445), so its replies are told whole; the release before it couldn't be found: %v", r.Version, err)
		return exe, nil
	}
	if b.Version == r.Version {
		return exe, nil
	}
	held := filepath.Join(Root(), b.Version, exeName(runtime.GOOS))
	if st, err := os.Stat(held); err != nil || st.IsDir() {
		if held, err = install(ctx, b, progress); err != nil {
			log.Printf("Claude Code %s doesn't load magpie's tap (#9445), so its replies are told whole; %s couldn't be downloaded in its place: %v", r.Version, b.Version, err)
			return exe, nil
		}
	}
	if loads, known := loadsPreload(held); known && !loads {
		refuse(b.Version)
		return exe, nil
	}
	_ = os.RemoveAll(filepath.Dir(exe))
	return held, nil
}

// installing holds this process to one download at a time. KeepCurrent's
// first look and a download for a Claude account just added (Alex on
// Discord, in Docker) both put lastLoading in place of a release that
// doesn't load the tap, and wrote the same .part at once: one rename
// failed under the other.
var installing sync.Mutex

// install is Install without removing the versions before it. A version
// another install put in place while this one waited is taken as it is:
// only a build that passed the manifest's checks is renamed there.
func install(ctx context.Context, r Release, progress func(done int64)) (string, error) {
	return installIn(ctx, Root(), r, progress)
}

// installIn is install into root, Root or the second download's folder
// (newer.go).
func installIn(ctx context.Context, root string, r Release, progress func(done int64)) (string, error) {
	dir := filepath.Join(root, r.Version)
	if !versionRe.MatchString(r.Version) {
		return "", fmt.Errorf("not a version: %q", r.Version)
	}
	installing.Lock()
	defer installing.Unlock()
	if DownloadOff() {
		return "", ErrDownloadOff
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	exe := filepath.Join(dir, exeName(runtime.GOOS))
	if st, err := os.Stat(exe); err == nil && st.Mode().IsRegular() {
		return exe, nil
	}
	// this process's own: `magpie claude-code install` in a terminal may
	// download beside the serving magpie
	tmp := fmt.Sprintf("%s%s%d", exe, partSuffix, os.Getpid())
	if err := download(ctx, r, tmp, progress); err != nil {
		os.Remove(tmp)
		return "", err
	}
	// turned off while it downloaded: nothing is kept
	if DownloadOff() {
		os.Remove(tmp)
		os.Remove(dir)
		return "", ErrDownloadOff
	}
	if err := os.Rename(tmp, exe); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return exe, nil
}

// partSuffix and a process id name a download under way, beside the
// binary it becomes.
const partSuffix = ".part-"

// prune removes every version but kept: what a run takes is the newest, and
// each is ~240 MB. A folder with a download under way (a .part, or the
// .part-<pid> of a process) stays.
// Removing the binary of a Claude Code still running is fine on Linux and
// macOS (the run keeps its file); on Windows that one stays, for the next
// prune.
func prune(kept string) { pruneIn(Root(), kept) }

func pruneIn(root, kept string) {
	ents, _ := os.ReadDir(root)
	for _, e := range ents {
		if !e.IsDir() || e.Name() == kept || !versionRe.MatchString(e.Name()) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if downloading(dir) {
			continue
		}
		_ = os.RemoveAll(dir)
	}
}

// downloading is whether dir holds a download under way.
func downloading(dir string) bool {
	part := exeName(runtime.GOOS) + ".part"
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if n := e.Name(); n == part || strings.HasPrefix(n, part+"-") {
			return true
		}
	}
	return false
}

// download fetches r to to, once more over HTTP/1.1 when the connection
// broke off (netproxy.AgainOverHTTP1): a proxy that cuts HTTP/2 streams
// part way carries HTTP/1.1 whole.
func download(ctx context.Context, r Release, to string, progress func(int64)) error {
	return netproxy.AgainOverHTTP1(ctx, func(ctx context.Context) error { return downloadOnce(ctx, r, to, progress) })
}

// downloadStall is how long a download waits for its next byte. There is
// no bound on the whole: a slow link still moving finishes the ~200 MB
// build (#5572). A var for tests.
var downloadStall = 60 * time.Second

func downloadOnce(ctx context.Context, r Release, to string, progress func(int64)) (err error) {
	ctx, w := stall.Start(ctx, downloadStall)
	defer w.Stop()
	defer func() { err = w.Err(err) }()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.URL, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", r.URL, res.Status)
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h, progressWriter(progress)), io.LimitReader(w.Reader(res.Body), r.Size+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n != r.Size {
		return fmt.Errorf("the download is %d bytes, the manifest says %d", n, r.Size)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != r.Checksum {
		return errors.New("the download's SHA-256 doesn't match the one in Anthropic's manifest")
	}
	return nil
}

type progressFunc func(int64)

func progressWriter(f func(int64)) io.Writer {
	var done int64
	return progressFunc(func(n int64) {
		done += n
		if f != nil {
			f(done)
		}
	})
}

func (f progressFunc) Write(p []byte) (int, error) {
	f(int64(len(p)))
	return len(p), nil
}

// Remove deletes every Claude Code magpie downloaded: its cache folder
// (Root) and nothing else, never a Claude Code the user installed.
func Remove() error { return os.RemoveAll(Root()) }

// Kept is whether magpie's cache holds anything of Claude Code's (a
// download, one under way, its list of refused versions), for Remove.
func Kept() bool {
	ents, err := os.ReadDir(Root())
	return err == nil && len(ents) > 0
}
