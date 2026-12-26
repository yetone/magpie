package plugin

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/yetone/magpie/internal/filelock"
	"github.com/yetone/magpie/internal/ghtoken"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/libc"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/source"
	"github.com/yetone/magpie/internal/stall"
	"github.com/yetone/magpie/internal/update"
)

// BunVersion is the Bun magpie downloads to run plugins with the first
// time one is needed, and the oldest it runs them on: newer releases are
// taken as they come (see CheckBun). Update bunSums below, testenv.MinBun
// and test.yml's bun-version when it changes.
const BunVersion = "1.5.0"

// bunSums are the SHA-256s of BunVersion's builds, from Bun's own
// SHASUMS256.txt. They let the default Bun be downloaded through a mirror
// when Bun's GitHub release page can't be reached.
var bunSums = map[string]string{
	"bun-darwin-aarch64.zip":             "f194c2c97c18cf3b1e55b5be86bcc6f31d8fb614e196da266986df44027e6e67",
	"bun-darwin-x64.zip":                 "02fc11bf84ae4fc0ff8b63e744f4e25599a277109e144f65b0e2f491bc9e29d5",
	"bun-linux-aarch64.zip":              "24f0230bcb70747cf48920197a22ba4e057d67636381a3a764b6a77f7062f159",
	"bun-linux-x64-baseline.zip":         "95e57eecbe15d4570b0353bad0e9eee33656c8a4e533aee867781adbe2da701d",
	"bun-linux-aarch64-musl.zip":         "b5f0ded586b0df8b01e6ed6747c7e34fe3deed2f3e2a5600c5c43172b2af2d43",
	"bun-linux-x64-musl-baseline.zip":    "a68553da0160d45be95d8eca6d4a34320877edf6e5b81286d69080cd956bfa74",
	"bun-windows-x64-baseline.zip":       "b6f2774ac46a886adfc51882b1246fb2bc7ea54eda23de045877c09c65990238",
	"bun-windows-aarch64.zip":            "57487677cf4310a3770b6eab8758611cb267a40b50df5f13eefd0bcdff2e42c5",
	"bun-linux-aarch64-android.zip":      "9610f78e357d65578f6ce79f0737c8b7ac9e4f0388df43f9986da330b58552df",
	"bun-linux-x64-android-baseline.zip": "3f2dd66e873a68f19608068669e6c40d8da73d66e3b84e63bf7353d1151bce41",
}

func bunChecksum(version, target string) string {
	if version != BunVersion {
		return ""
	}
	return bunSums[target+".zip"]
}

// bunRelease is where Bun's releases are; a var for tests.
var bunRelease = "https://github.com/oven-sh/bun/releases/download"

var bunMu sync.Mutex

// bunPlatform is this machine as Bun's builds tell them apart: its OS, its
// architecture, and whether it is a Linux on musl (Alpine), where Bun's
// glibc builds can't start (#1877). A var for tests.
var bunPlatform = func() (goos, goarch string, musl bool) {
	return runtime.GOOS, runtime.GOARCH, libc.Musl()
}

// bunTarget is the name of Bun's build for this machine: bun-darwin-aarch64
// and the like. x64 Linux and Windows get the baseline build, which runs
// on CPUs without AVX2 as well; arm64 has no baseline build, on Windows
// either; a musl Linux gets the musl build.
func bunTarget() (string, error) {
	return bunTargetFor(bunPlatform())
}

func bunTargetFor(goos, goarch string, musl bool) (string, error) {
	arch := map[string]string{"arm64": "aarch64", "amd64": "x64"}[goarch]
	if arch == "" {
		return "", fmt.Errorf("Bun has no build for %s/%s", goos, goarch)
	}
	switch goos {
	case "darwin":
	case "linux":
		if musl {
			// arm64 has no baseline build, musl or not
			t := "bun-linux-" + arch + "-musl"
			if arch == "x64" {
				t += "-baseline"
			}
			return t, nil
		}
	case "android":
		t := "bun-linux-" + arch + "-android"
		if arch == "x64" {
			t += "-baseline"
		}
		return t, nil
	case "windows":
		// Windows on ARM has Bun's native bun-windows-aarch64 (#2183)
	default:
		return "", fmt.Errorf("Bun has no build for %s", goos)
	}
	t := "bun-" + goos + "-" + arch
	if arch == "x64" && goos != "darwin" {
		t += "-baseline"
	}
	return t, nil
}

func bunExe() string {
	if runtime.GOOS == "windows" {
		return "bun.exe"
	}
	return "bun"
}

// missingLibRe finds what a musl Linux's loader says when a program needs
// a library the system lacks: "Error loading shared library
// libstdc++.so.6: No such file or directory (needed by …)".
var missingLibRe = lazyre.New(`Error loading shared library ([^:\s]+)`)

// missingLibs says which libraries a bun that started couldn't be linked
// with lacks, from what it printed, "" when that isn't why it failed. Bun's
// musl build needs libstdc++ and libgcc, which a bare Alpine doesn't have
// (#1877); the loader's first line names them, under a screenful of
// "Error relocating" lines.
func missingLibs(out string) string {
	var libs []string
	for _, m := range missingLibRe.FindAllStringSubmatch(out, -1) {
		if !slices.Contains(libs, m[1]) {
			libs = append(libs, m[1])
		}
	}
	if len(libs) == 0 {
		return ""
	}
	return fmt.Sprintf("this system lacks %s, which Bun needs (on Alpine: apk add libstdc++ libgcc), or set MAGPIE_BUN to a bun that runs here", strings.Join(libs, ", "))
}

// whyDied adds to the error of a host that died starting what the bun it
// ran on says when asked its version, when that is a library it lacks.
func whyDied(ctx context.Context, bun string, err error) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, verr := command(ctx, bun, "--version").CombinedOutput()
	if verr == nil {
		return err
	}
	if ue := wontLoad(bun, verr); ue != nil {
		return fmt.Errorf("%w (%v)", ue, err)
	}
	if hint := missingLibs(string(out)); hint != "" {
		return fmt.Errorf("%s: %w", hint, err)
	}
	return err
}

// cantStart says what it means when a bun that is on disk can't be
// started with "no such file or directory": not that the file is missing,
// but that the interpreter it names is. A glibc build on a musl Linux
// (Alpine) names glibc's loader, which isn't there (#1877). A bun that
// Windows or the processor won't load says so (wontLoad). Any other
// error is given back as it is.
func cantStart(bun string, err error) error {
	if ue := wontLoad(bun, err); ue != nil {
		return ue
	}
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if fi, serr := os.Stat(bun); serr != nil || fi.IsDir() {
		return err
	}
	if b := os.Getenv("MAGPIE_BUN"); b != "" && b == bun {
		return fmt.Errorf("this system can't start $MAGPIE_BUN (%s), though it is there: it is likely a build for another C library than this system's (glibc or musl), whose loader isn't here: %w", bun, err)
	}
	target, _ := bunTarget()
	return fmt.Errorf("this system can't start the Bun magpie downloaded (%s, %s), though it is there: the build doesn't match this system's C library (glibc or musl). Set MAGPIE_BUN to a bun built for this system to run plugins on it: %w", target, bun, err)
}

// The statuses Windows ends a program with when it can't load it.
const (
	// a DLL it imports lacks a function it names: Bun 1.3.14 and later
	// import CreatePseudoConsole from kernel32, which Windows has only
	// from Windows 10 1809 and Server 2019 on (zgcwkj on Discord)
	statusEntrypointNotFound = 0xc0000139
	// the processor lacks an instruction it uses
	statusIllegalInstruction = 0xc000001d
)

// BunUnstartableError is a bun this machine can't run at all: Windows is
// older than Bun needs, or the processor lacks an instruction Bun is
// built for. No Bun magpie can download runs here, so an install isn't
// tried again from elsewhere and the GUI says it in the reader's language.
type BunUnstartableError struct {
	Bun string
	// Why is "windows" or "cpu".
	Why string
	Err error
}

func (e *BunUnstartableError) Error() string {
	if e.Why == "windows" {
		return fmt.Sprintf("Bun can't start on this version of Windows: it needs Windows 10 version 1809 or later, or Windows Server 2019 or later, and this one lacks a function it uses (%s exited with 0xc0000139, entry point not found). Update Windows to run plugins, or set MAGPIE_BUN to a bun that runs here: %v", e.Bun, e.Err)
	}
	return fmt.Sprintf("Bun can't start on this computer's processor: it lacks an instruction Bun uses (%s: %v). Bun's x64 build needs SSE4.2 (an Intel or AMD processor from 2008 on; in a virtual machine, a CPU type that passes it through). Run magpie on such a processor to run plugins, or set MAGPIE_BUN to a bun that runs here", e.Bun, e.Err)
}

func (e *BunUnstartableError) Unwrap() error { return e.Err }

// wontLoad is a *BunUnstartableError when err is bun's exit with what
// Windows or the processor says when it can't run it at all: STATUS_
// ENTRYPOINT_NOT_FOUND, STATUS_ILLEGAL_INSTRUCTION, or SIGILL elsewhere.
// Else nil.
func wontLoad(bun string, err error) *BunUnstartableError {
	if err == nil {
		return nil
	}
	var ec interface{ ExitCode() int }
	if errors.As(err, &ec) {
		switch uint32(ec.ExitCode()) {
		case statusEntrypointNotFound:
			return &BunUnstartableError{Bun: bun, Why: "windows", Err: err}
		case statusIllegalInstruction:
			return &BunUnstartableError{Bun: bun, Why: "cpu", Err: err}
		}
	}
	var ps interface{ Sys() any }
	if errors.As(err, &ps) {
		if ws, ok := ps.Sys().(syscall.WaitStatus); ok && ws.Signaled() && ws.Signal() == syscall.SIGILL {
			return &BunUnstartableError{Bun: bun, Why: "cpu", Err: err}
		}
	}
	return nil
}

// Bun is the bun to run plugins with: $MAGPIE_BUN when set, else the one
// magpie downloaded and keeps up to date, downloading it now when there
// is none yet (tried again when a download failed before), for as long as
// ctx lets it wait. The download goes on in the background when ctx ends
// first (bunready.go); the plugin host asks hostBun, which waits less.
func Bun(ctx context.Context) (string, error) {
	if b := os.Getenv("MAGPIE_BUN"); b != "" {
		return b, nil
	}
	v, exe, ok := bunAtHand()
	if ok {
		return exe, nil
	}
	f := fetchBun(v, exe, true)
	select {
	case <-f.done:
		if f.err != nil {
			return "", fmt.Errorf("downloading Bun %s to run plugins: %w", v, f.err)
		}
		return f.got, nil
	case <-ctx.Done():
		return "", f.notReady(ctx.Err())
	}
}

// HasBun is whether a Bun is at hand without a download.
func HasBun() bool {
	if os.Getenv("MAGPIE_BUN") != "" {
		return true
	}
	bunMu.Lock()
	defer bunMu.Unlock()
	return haveBun(inUseLocked())
}

// bunOutgrown is whether the Buns magpie downloaded here are all older
// than it runs now: a magpie update raised BunVersion past them, and
// nothing has downloaded the new one yet. HasBun is false then too, but
// unlike on a machine that never had a Bun, plugins ran here before the
// update, so the one that replaces theirs is downloaded without asking.
func bunOutgrown() bool {
	if os.Getenv("MAGPIE_BUN") != "" {
		return false
	}
	bunMu.Lock()
	defer bunMu.Unlock()
	if haveBun(inUseLocked()) {
		return false
	}
	es, _ := os.ReadDir(bunRoot())
	for _, e := range es {
		if v := e.Name(); e.IsDir() && bunVersionRe.MatchString(v) && update.Newer(BunVersion, v) && haveBun(v) {
			return true
		}
	}
	return false
}

func downloadBun(ctx context.Context, version, exe string) error {
	target, err := bunTarget()
	if err != nil {
		return err
	}
	base := bunRelease + "/bun-v" + version + "/"
	want := bunChecksum(version, target)
	if want == "" {
		sums, err := getURLOfficial(ctx, base+"SHASUMS256.txt", 1<<20)
		if err != nil {
			return err
		}
		sc := bufio.NewScanner(strings.NewReader(string(sums)))
		for sc.Scan() {
			f := strings.Fields(sc.Text())
			if len(f) == 2 && f[1] == target+".zip" {
				want = f[0]
			}
		}
		if want == "" {
			return fmt.Errorf("%s.zip isn't in the release's checksums", target)
		}
	}
	// the zip goes to a file beside where Bun goes, not into memory: read
	// whole (tens of MB, gathered by doubling reads), it raised a server's
	// resident memory by ~65 MB at each Bun update and left the Go heap
	// holding 167 MB of address space where it had held 52, in a 512 MiB
	// container (precis1onz on X)
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		return err
	}
	zf, lasting, err := openBunZip(filepath.Dir(exe), target)
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if keep {
			zf.Close()
			return
		}
		// before it is let go, so that no other magpie takes it up; Windows
		// removes no open file
		if os.Remove(zf.Name()) != nil {
			zf.Close()
			os.Remove(zf.Name())
			return
		}
		zf.Close()
	}()
	n, err := bunZip(ctx, base+target+".zip", want, zf)
	if err != nil {
		if fi, serr := zf.Stat(); lasting && serr == nil && fi.Size() > 0 && !errors.Is(err, errBunSum) {
			keep = true
		}
		return err
	}
	zr, err := zip.NewReader(zf, n)
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		if filepath.Base(f.Name) != bunExe() || f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		tmp := exe + ".part"
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, rc); err != nil {
			out.Close()
			os.Remove(tmp)
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		return os.Rename(tmp, exe)
	}
	return fmt.Errorf("%s.zip has no %s", target, bunExe())
}

// openBunZip opens the file the zip of Bun's build target is fetched into,
// in dir. It has one name for each build, so what a download that broke
// off brought is gone on from by the next (lasting): a 60 MB zip over
// 35 KB/s that went silent began again from nothing each time
// (wangrognjie, #11615). The one fetching into it holds its lock, which
// ends with its process; while another magpie does, or where files can't
// be locked, it is a new file for this download alone.
func openBunZip(dir, target string) (f *os.File, lasting bool, err error) {
	path := filepath.Join(dir, "."+target+".zip")
	for range 3 {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			break
		}
		if ok, err := filelock.TryLock(f); err != nil || !ok {
			f.Close()
			break
		}
		// whoever held it may be done, and have taken it away, since it
		// was opened here
		mine, err1 := f.Stat()
		now, err2 := os.Stat(path)
		if err1 == nil && err2 == nil && os.SameFile(mine, now) {
			return f, true, nil
		}
		f.Close()
	}
	f, err = os.CreateTemp(dir, ".bun-*.zip")
	return f, false, err
}

// errBunSum is a whole download that isn't the release's.
var errBunSum = errors.New("the download's checksum doesn't match the release's")

// bunZip has f hold the zip at url, whose SHA-256 is want, going on from
// what an earlier download left in f, and says how long it is. One put
// together from several answers that isn't want is fetched once more,
// whole: what was kept may not have been this file's.
func bunZip(ctx context.Context, url, want string, f *os.File) (int64, error) {
	sum := func(n int64) (bool, error) {
		h := sha256.New()
		if _, err := io.Copy(h, io.NewSectionReader(f, 0, n)); err != nil {
			return false, err
		}
		return hex.EncodeToString(h.Sum(nil)) == want, nil
	}
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if had := fi.Size(); had > 0 {
		// all of it, when magpie ended before it was unpacked
		if ok, err := sum(had); err != nil || ok {
			return had, err
		}
		log.Printf("plugins: going on with Bun's download from %.1f MB", float64(had)/(1<<20))
	}
	for again := false; ; again = true {
		n, pieced, err := getURLTo(ctx, url, 200<<20, f)
		if err != nil {
			return 0, err
		}
		ok, err := sum(n)
		if err != nil || ok {
			return n, err
		}
		if !pieced || again {
			return 0, errBunSum
		}
		if err := f.Truncate(0); err != nil {
			return 0, err
		}
	}
}

// bunLeft and bunZipLeft are how long ago a file of a Bun download was last
// written to be taken for left behind: one only its own download uses, and
// the zip the next one goes on from (openBunZip).
const (
	bunLeft    = time.Hour
	bunZipLeft = 7 * 24 * time.Hour
)

// sweepBunZips takes out what downloads of Bun left: zips of a magpie that
// was killed, whose names nobody asks for again, a Bun unpacked in part,
// and a zip not gone on with for a week.
func sweepBunZips() {
	dirs, _ := os.ReadDir(bunRoot())
	for _, d := range dirs {
		if !d.IsDir() || !bunVersionRe.MatchString(d.Name()) {
			continue
		}
		dir := filepath.Join(bunRoot(), d.Name())
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			name := e.Name()
			id, zipped := strings.CutPrefix(name, ".bun-")
			id, isZip := strings.CutSuffix(id, ".zip")
			left := bunLeft
			switch {
			case zipped && isZip && strings.Trim(id, "0123456789") != "":
				left = bunZipLeft
			case zipped && isZip, strings.HasSuffix(name, ".part"):
			default:
				continue
			}
			if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() && time.Since(fi.ModTime()) > left {
				_ = os.Remove(filepath.Join(dir, name))
			}
		}
	}
}

func getURL(ctx context.Context, url string, limit int64) ([]byte, error) {
	return getURLFrom(ctx, url, limit, true)
}

func getURLOfficial(ctx context.Context, url string, limit int64) ([]byte, error) {
	return getURLFrom(ctx, url, limit, false)
}

// getURLFrom reads url, once more over HTTP/1.1 when the connection broke
// off (netproxy.AgainOverHTTP1): Bun's zip is tens of MB, which a proxy
// that cuts HTTP/2 streams part way breaks on each try over HTTP/2.
func getURLFrom(ctx context.Context, url string, limit int64, mirror bool) ([]byte, error) {
	ctx = netproxy.Downloads(ctx)
	var b []byte
	err := netproxy.AgainOverHTTP1(ctx, func(ctx context.Context) error {
		var buf bytes.Buffer
		if _, err := getURLOnce(ctx, url, limit, mirror, &buf); err != nil {
			return err
		}
		b = buf.Bytes()
		return nil
	})
	return b, err
}

// goOnGain and goOnMost bound how a download that broke off is asked for
// its rest at once: while each try brings goOnGain more than there ever
// was, goOnMost times. After them the caller hears of it, and may have
// another Bun to use (bunFromPath).
const (
	goOnGain = 1 << 20
	goOnMost = 5
)

// getURLTo is getURL into f, going on from the bytes f has, and says how
// many f then has, and whether they came in more than one answer. What a
// failure leaves in f can be gone on from; f is empty after one that says
// it can't be (too large, or a disk that took no more).
func getURLTo(ctx context.Context, url string, limit int64, f *os.File) (n int64, pieced bool, err error) {
	ctx = netproxy.Downloads(ctx)
	size := func() int64 {
		if fi, err := f.Stat(); err == nil {
			return fi.Size()
		}
		return 0
	}
	most := size()
	for try := 0; ; try++ {
		err = netproxy.AgainOverHTTP1(ctx, func(ctx context.Context) (err error) {
			pieced, err = getRestOnce(ctx, url, limit, f)
			return err
		})
		n = size()
		if err == nil || ctx.Err() != nil || try == goOnMost || n < most+goOnGain {
			return n, pieced, err
		}
		log.Printf("plugins: %s broke off at %.1f MB, going on: %v", url, float64(n)/(1<<20), err)
		most = n
	}
}

// getRestOnce asks url for what f doesn't have yet and adds it. goneOn is
// whether f's first bytes stayed: a server that sends the file whole, or
// can't go on from there, has f written from its start.
func getRestOnce(ctx context.Context, url string, limit int64, f *os.File) (goneOn bool, err error) {
	ctx, w := stall.Start(ctx, downloadStall)
	defer w.Stop()
	defer func() { err = w.Err(err) }()
	have, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return false, err
	}
	over := func() error {
		have = 0
		if err := f.Truncate(0); err != nil {
			return err
		}
		_, err := f.Seek(0, io.SeekStart)
		return err
	}
	res, err := askURL(ctx, url, true, have)
	if err != nil {
		return false, err
	}
	goesOn := res.StatusCode == http.StatusPartialContent && strings.HasPrefix(res.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", have))
	if have > 0 && !goesOn && (res.StatusCode == http.StatusPartialContent || res.StatusCode == http.StatusRequestedRangeNotSatisfiable) {
		// what f has isn't the start of the file there, or the server
		// doesn't say where its answer starts: once more, whole
		res.Body.Close()
		if err := over(); err != nil {
			return false, err
		}
		if res, err = askURL(ctx, url, true, 0); err != nil {
			return false, err
		}
	}
	defer res.Body.Close()
	switch {
	case have > 0 && goesOn:
	case res.StatusCode == http.StatusOK:
		if err := over(); err != nil {
			return false, err
		}
	default:
		return false, fmt.Errorf("%s: %s", url, res.Status)
	}
	goneOn = have > 0
	n, err := io.Copy(f, io.LimitReader(w.Reader(res.Body), limit+1-have))
	var disk *fs.PathError
	switch {
	case err == nil && have+n > limit:
		err = fmt.Errorf("%s: too large", url)
	case err == nil || !errors.As(err, &disk):
		return goneOn, err
	}
	_ = over()
	return false, err
}

// downloadStall is how long a download from Bun's release waits for its
// next byte; there is no bound on the whole, so a slow link still moving
// finishes (#5572). A var for tests.
var downloadStall = 60 * time.Second

// getURLOnce writes url's body to to, limit bytes at most, and says how
// many it wrote.
func getURLOnce(ctx context.Context, url string, limit int64, mirror bool, to io.Writer) (n int64, err error) {
	ctx, w := stall.Start(ctx, downloadStall)
	defer w.Stop()
	defer func() { err = w.Err(err) }()
	res, err := askURL(ctx, url, mirror, 0)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("%s: %s", url, res.Status)
	}
	n, err = io.Copy(to, io.LimitReader(w.Reader(res.Body), limit+1))
	if err != nil {
		return n, err
	}
	if n > limit {
		return n, fmt.Errorf("%s: too large", url)
	}
	return n, nil
}

// askURL asks for url, from its byte from on.
func askURL(ctx context.Context, url string, mirror bool, from int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if from > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", from))
	}
	// Bun's newest release is asked of GitHub's API: with the user's
	// GitHub token, as every request magpie makes to it is (#1942)
	res, _, err := ghtoken.Do(req, githubAPI, func(r *http.Request) (*http.Response, error) {
		if mirror {
			return source.Do(http.DefaultClient, r)
		}
		return source.DoOfficial(http.DefaultClient, r)
	})
	return res, err
}

// bunCommand runs bun with args in dir, the environment's proxy settings
// passed on (a SOCKS5 one bridged, as Bun can't use it: #1409), the roots
// the system trusts added to Bun's (caEnv), and the npm registry in use
// where bun wouldn't find it itself (registryEnv): one set in magpie, the
// login shell's, or npm's registry in China with the 「国内镜像」 switch on
// (its packages are npm's own, checked against the integrity npm gave).
// One that downloads gives up on a server that says nothing (silenceEnv).
var bunCommand = func(ctx context.Context, bun, dir string, args ...string) *exec.Cmd {
	cmd := command(ctx, bun, args...)
	cmd.Dir = dir
	// bun run is the host, whose requests are the plugins' own to their
	// vendors: magpie's proxy. Every other command downloads plugins, and
	// takes plugin downloads' proxy (dlEnv).
	e := dlEnv()
	if len(args) > 0 && args[0] == "run" {
		e = env()
	} else {
		e = append(e, silenceEnv(e)...)
		// one stopped takes the git clone it runs with it, and what that
		// had of the repository
		proc.EndWithChildren(cmd, dropClones)
	}
	cmd.Env = append(netproxy.EnvForBun(e), "BUN_INSTALL_CACHE_DIR="+installCacheDir())
	cmd.Env = append(cmd.Env, caEnv(cmd.Env, dir)...)
	cmd.Env = append(cmd.Env, registryEnvFor(ctx, cmd.Env)...)
	return cmd
}
