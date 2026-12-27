package update

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lazyre"
)

// The Windows app is one exe with no installer, and the site's download
// lands it in Downloads as magpie-windows-amd64.exe. Left there, the Start
// menu shortcut, Open at login and the `magpie` command all name a file
// the user tidies away, and the command came from a magpie.com written
// beside it in Downloads (lucky_eagle_38410 on Discord). So the desktop
// app, opened from a folder downloads land in, installs itself the way a
// Mac app is moved into Applications: it copies itself to
// %LOCALAPPDATA%\Programs\magpie\magpie.exe — the user's own programs
// folder, no administrator — puts that folder on the user's PATH, and
// opens the copy there, which makes the shortcut, Open at login and its
// updates name it. The download is left where it is: it is the user's
// file. Opened again, it opens the installed copy, or puts itself there
// first when it is the newer version.
//
// The first time, before anything is copied, the user is asked where to
// put it (AskFolder, Windows' own dialog in the GUI), with that folder as
// the default (feng_21795_78266 on Discord). A folder other than the
// default is kept in HKCU\Software\magpie (InstallLocation), so a
// download opened later finds it there, never asks again and never moves
// it. A folder the user can't write to is refused with the reason:
// magpie installs for the one user, updates itself without an
// administrator, and its login item and PATH are the user's own, so a
// copy in Program Files would need an administrator for every update.
//
// A copy still named as the site's download (magpie-windows-amd64.exe,
// magpie-windows-amd64 (1).exe) is a download wherever it is kept: a
// browser set to save into D:\下载, or a download moved into a folder of
// the user's own and updated in place there. Run like that, a deleted
// download was a deleted magpie, and each copy opened was an app of its
// own to Windows, with its own Start menu and taskbar entries
// (@XBJNTMs2mDbsvPH on X). So it asks the same question the first time.
// Cancel there is kept (HKCU\Software\magpie, NotInstalled): that copy
// runs where it is from then on and is never asked about again. Outside
// a download folder it is only ever installed through the dialog, which
// the user sees.
//
// It is left alone, and runs where it is as before, when it runs from
// anywhere else under a name of its own (D:\Tools\magpie.exe, a USB
// drive), when it is portable (a data folder or .portable file beside
// it, appdir), or with MAGPIE_NO_INSTALL=1.

// NoInstallEnv, set to 1, keeps a magpie run from Downloads there.
const NoInstallEnv = "MAGPIE_NO_INSTALL"

// installedFromEnv names, for the installed copy started in its place,
// the exe it was installed from, whose leftovers it clears (Settled).
const installedFromEnv = "MAGPIE_INSTALLED_FROM"

// What Settle asks of the system; tests set them.
var (
	// installTarget is %LOCALAPPDATA%\Programs\magpie\magpie.exe, "" off
	// Windows
	installTarget = installPath
	// downloadFolder says whether dir is one downloads land in:
	// Downloads, the Desktop or a temporary folder (an exe opened from
	// inside a zip); not a folder inside them, the home folder or
	// Documents
	downloadFolder = isDownloadFolder
	// fileVersion is the version in an exe's resources, 0 when unknown
	fileVersion = exeVersion
	// portableData is a portable magpie's data folder, "" installed
	portableData = appdir.Portable
	// webViewHome is the folder WebView2 keeps an installed magpie's
	// profile in by default, %APPDATA%\<exe name>; "" off Windows
	webViewHome = webViewDefault
	// installCLI puts the installed folder on the user's PATH with the
	// command a terminal runs there
	installCLI = cliPlace
	// recordedDir is the folder the user chose to install in, "" when
	// none was (the default, or a magpie installed before it could be
	// chosen); recordDir keeps it
	recordedDir = readInstallDir
	recordDir   = writeInstallDir
	// declinedExe is the download kept outside a download folder that
	// the user would rather not install (Cancel); declineExe keeps it
	declinedExe = readDeclined
	declineExe  = writeDeclined
)

// downloadName is the name the site's Windows download has, with the
// suffix a browser adds to a second one: magpie-windows-amd64.exe,
// magpie-windows-arm64 (1).exe.
var downloadName = lazyre.New(`(?i)^magpie-windows-(amd64|arm64)\b[^\\/]*\.exe$`)

// isDownload says whether exe is a download Settle installs: one in a
// folder downloads land in, or one kept elsewhere under the download's
// name that the user hasn't declined to install. ask is whether the
// latter can be asked about; it is never installed unasked.
func isDownload(exe string, ask bool) bool {
	if downloadFolder(filepath.Dir(exe)) {
		return true
	}
	if !ask || !downloadName.MatchString(filepath.Base(exe)) {
		return false
	}
	d := declinedExe()
	return d == "" || !samePath(exe, d)
}

// AskFolder, when set, asks the user where to install the download,
// offering suggest, a folder: it answers the folder chosen, which check
// has accepted, or "" when the user would rather not install (the
// download then runs where it is). Unset, the suggestion is taken.
var AskFolder func(suggest string, check func(dir string) error) string

// ErrNeedsAdmin is a folder chosen to install in that only an
// administrator can write to.
var ErrNeedsAdmin = errors.New("only an administrator can write to this folder")

// ErrDownloadFolder is a folder chosen to install in that downloads land
// in: the copy there would be taken for a download again.
var ErrDownloadFolder = errors.New("downloads land in this folder")

// InstallDir is the folder a folder picked in AskFolder's dialog means:
// itself when it is named magpie, else a magpie folder inside it, as
// installers do.
func InstallDir(picked string) string {
	picked = filepath.Clean(picked)
	if strings.EqualFold(filepath.Base(picked), "magpie") {
		return picked
	}
	return filepath.Join(picked, "magpie")
}

// Installable says why dir can't be installed in, nil when it can: a
// file is written into it and removed, and the folders made for that are
// removed again, so a folder looked at and then not chosen isn't left.
//
// Only the folders this call made itself are removed, one by one from
// the deepest up and only while empty, so a folder that was there
// already is never taken: a folder whose Stat fails for any reason but
// "not there" (no permission to look, a share that doesn't answer) is
// unknown, and the check refuses rather than make or remove anything.
func Installable(dir string) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("%s is not a full path", dir)
	}
	if downloadFolder(dir) {
		return ErrDownloadFolder
	}
	// who may change the folder may change the program in it
	if err := othersFolder(dir); err != nil {
		return err
	}
	// the folders missing on the way to dir, outermost first
	var missing []string
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		there, err := present(d)
		if err != nil {
			return fmt.Errorf("can't tell whether %s is there: %w", d, err)
		}
		if there {
			break
		}
		if filepath.Dir(d) == d {
			return fmt.Errorf("%s is not there", d)
		}
		missing = append([]string{d}, missing...)
	}
	var made []string
	defer func() {
		for i := len(made) - 1; i >= 0; i-- {
			os.Remove(made[i])
		}
	}()
	for _, d := range missing {
		if err := os.Mkdir(d, 0o755); err != nil {
			if errors.Is(err, fs.ErrExist) {
				continue // made by someone else meanwhile: theirs, kept
			}
			return writeErr(err)
		}
		made = append(made, d)
	}
	f, err := os.CreateTemp(dir, ".magpie-install-*")
	if err != nil {
		return writeErr(err)
	}
	f.Close()
	os.Remove(f.Name())
	return nil
}

func writeErr(err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return ErrNeedsAdmin
	}
	return err
}

// othersFolder and othersMayAdd are appdir's; tests set them.
var (
	othersFolder = appdir.OthersFolder
	othersMayAdd = appdir.OthersMayAdd
)

// KeepProgram has only the user change the running magpie, on Windows,
// where another drive lets every account of the computer (appdir).
func KeepProgram() {
	exe, err := Executable()
	if err != nil {
		return
	}
	keepProgram(exe, InstalledApp())
}

// keepProgram is KeepProgram for the program at exe, app being where
// magpie is installed.
func keepProgram(exe, app string) {
	var beside []string
	for name := range Launchers {
		beside = append(beside, LauncherFile("windows", name))
	}
	if err := appdir.KeepProgram(exe, app != "" && samePath(exe, app), beside...); err != nil {
		log.Println("magpie's own program:", err)
	}
}

// exeName is what the installed copy is called.
const exeName = "magpie.exe"

// installed is where magpie is installed: the folder the user chose, else
// the default; ok is false when neither holds it, and to is then where
// to offer, the folder chosen before first.
func installed() (to string, ok bool) {
	def := installTarget()
	if def == "" {
		return "", false
	}
	var chosen string
	if d := recordedDir(); d != "" && filepath.IsAbs(d) {
		chosen = filepath.Join(d, exeName)
		if exists(chosen) || restoreAside(chosen) {
			return chosen, true
		}
	}
	if exists(def) || restoreAside(def) {
		return def, true
	}
	if chosen != "" {
		return chosen, false
	}
	return def, false
}

// InstalledApp is the Windows app Settle installed, where it is: in the
// folder the user chose, else the default; "" when neither has it, and off
// Windows. Unlike installed, it only looks: nothing kept aside is put back.
func InstalledApp() string {
	def := installTarget()
	if def == "" {
		return ""
	}
	if d := recordedDir(); d != "" && filepath.IsAbs(d) {
		if p := filepath.Join(d, exeName); exists(p) {
			return p
		}
	}
	if exists(def) {
		return def
	}
	return ""
}

// restoreAside puts back the copy an update kept aside of exe when exe is
// gone, and says whether it did: what an update ended between moving the
// running exe aside and moving the new version in left (moveAside, which
// keepAside falls back to and which every update did before it), with
// nothing at the login item's path to start. Of several, the newest.
func restoreAside(exe string) bool {
	if _, err := os.Lstat(exe); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	olds, _ := filepath.Glob(exe + ".old-*")
	olds = append([]string{exe + ".old"}, olds...)
	var best string
	var bestV uint64
	for _, o := range olds {
		fi, err := os.Stat(o)
		if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
			continue
		}
		if v := fileVersion(o); best == "" || v > bestV {
			best, bestV = o, v
		}
	}
	if best == "" {
		return false
	}
	if err := moveIn(best, exe); err != nil {
		log.Printf("install: putting %s back from %s: %v", exe, filepath.Base(best), err)
		return false
	}
	log.Printf("install: %s was missing; put back from %s", exe, filepath.Base(best))
	return true
}

// Settle installs the desktop app run from a download folder (see
// above), and says what to open instead of running on here: from is this
// exe and to the installed one, both "" when this one runs on. Anything
// that goes wrong leaves this one running, as before.
func Settle() (from, to string) {
	if os.Getenv(NoInstallEnv) == "1" {
		return "", ""
	}
	exe, err := Executable()
	if err != nil {
		return "", ""
	}
	to, err = settle(exe)
	if err != nil {
		log.Println("install:", err)
		return "", ""
	}
	if to == "" {
		return "", ""
	}
	return exe, to
}

// settle is Settle for exe: the installed exe to open instead, "" to run
// exe where it is.
func settle(exe string) (string, error) {
	to, ok := installed()
	if to == "" || samePath(exe, to) || !isDownload(exe, ok || AskFolder != nil) || portableData() != "" {
		return "", nil
	}
	if !ok {
		dir := filepath.Dir(to)
		if AskFolder != nil {
			if dir = AskFolder(dir, Installable); dir == "" {
				if !downloadFolder(filepath.Dir(exe)) {
					// kept where the user put it: not asked again
					if err := declineExe(exe); err != nil {
						log.Println("install: keeping the answer:", err)
					}
				}
				return "", nil
			}
		}
		to = filepath.Join(dir, exeName)
		if samePath(exe, to) {
			return "", nil
		}
		// the default needs no record, unless one names another folder
		if !samePath(to, installTarget()) || recordedDir() != "" {
			if err := recordDir(dir); err != nil {
				log.Println("install: keeping the folder chosen:", err)
			}
		}
		there, err := present(to)
		if err != nil {
			// a file there that can't be looked at would be moved over
			return "", fmt.Errorf("can't tell whether %s is there: %w", to, err)
		}
		if !there {
			if err := installFresh(exe, to); err != nil {
				return "", err
			}
			return to, nil
		}
	}
	if sameFile(exe, to) || sameBytes(exe, to) {
		return to, nil
	}
	mine, theirs := fileVersion(exe), fileVersion(to)
	if mine == 0 || theirs == 0 || mine <= theirs {
		// the installed copy is as new or newer, or it can't be told:
		// that one is kept, and updates itself
		return to, nil
	}
	// a newer version, downloaded again: it goes in place of the
	// installed one, as an update would
	staged, err := copyBeside(exe, to)
	if err != nil {
		return "", err
	}
	if _, err := InstallBinaryAside(staged, to); err != nil {
		os.Remove(staged)
		return "", fmt.Errorf("putting %s in place of %s: %w", filepath.Base(exe), to, err)
	}
	return to, nil
}

// installFresh puts a copy of exe at to, puts its folder on the user's
// PATH with the `magpie` command a terminal runs there (cliPlace), and
// points the installed copy at the webview profile exe had, which is kept
// by its file name.
func installFresh(exe, to string) error {
	dir := filepath.Dir(to)
	if err := othersFolder(dir); err != nil {
		return err
	}
	// only the user's to change, on another drive too
	if err := appdir.MkdirProgram(dir); err != nil {
		return err
	}
	staged, err := copyBeside(exe, to)
	if err != nil {
		return err
	}
	if err := moveIn(staged, to); err != nil {
		os.Remove(staged)
		return fmt.Errorf("installing to %s: %w", to, err)
	}
	keepWebView(exe, to)
	if err := installCLI(to, dir); err != nil {
		// the app runs the same without the command; Settings' Command
		// line says it isn't there and offers it again
		log.Println("install: the magpie command:", err)
	}
	return nil
}

// keepWebView has the copy at to keep the webview profile exe had: the
// pages' storage there would be lost to a new profile under magpie.exe's
// name. Nothing when that one has a profile already.
func keepWebView(exe, to string) {
	home := webViewHome
	old, now := home(exe), home(to)
	if old == "" || now == "" || samePath(old, now) || exists(now) || !exists(old) {
		return
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(to), appdir.WebViewNote), []byte(old+"\n"), 0o644); err != nil {
		log.Println("install: the webview profile:", err)
	}
}

// copyBeside copies exe into a new file in to's folder, ready to be moved
// in at to; the file is its path.
func copyBeside(exe, to string) (string, error) {
	src, err := os.Open(exe)
	if err != nil {
		return "", err
	}
	defer src.Close()
	f, err := appdir.CreateProgram(filepath.Dir(to), ".magpie-install-*")
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, src)
	if err == nil {
		err = f.Sync() // on disk before it is renamed in
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", fmt.Errorf("copying %s to %s: %w", filepath.Base(exe), filepath.Dir(to), err)
	}
	return f.Name(), nil
}

// Forward opens the installed magpie at to with this one's arguments, and
// waits for it to say it is up; the caller then quits. A restart to
// update waits on this one for that word (MAGPIE_STARTED): it is passed on
// once the installed one has said it. When to can't be started, this one
// runs on.
func Forward(from, to string) error {
	marker := markerPath(fmt.Sprintf("magpie-installed-%d", os.Getpid()), to)
	defer os.Remove(marker)
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, startedEnv+"=") && !strings.HasPrefix(e, installedFromEnv+"=") {
			env = append(env, e)
		}
	}
	env = append(env, startedEnv+"="+marker, installedFromEnv+"="+from)
	exited, kill, err := launch(to, os.Args[1:], env)
	if err == nil {
		err = awaitStarted(marker, exited, kill)
	}
	if err != nil {
		return fmt.Errorf("opening %s: %w", to, err)
	}
	reportStarted()
	return nil
}

// Settled clears, in the installed magpie Forward opened, what magpie left
// beside the exe it was installed from: what updates moved aside there,
// an update downloaded for it (magpie.exe.new), and the magpie.com or magpie.cmd magpie wrote there to run it, which
// the `magpie` on PATH is now. A file it didn't write, or wrote for
// another program, is left.
func Settled() {
	from := os.Getenv(installedFromEnv)
	os.Unsetenv(installedFromEnv)
	if from == "" || !filepath.IsAbs(from) {
		return
	}
	clearBeside(from)
}

func clearBeside(from string) {
	RemoveOld(from)
	// an update the download had fetched is never put in now: the
	// installed one updates itself
	removeStaged(from)
	dir := filepath.Dir(from)
	coms := []string{filepath.Join(dir, comName)}
	if to := installTarget(); to != "" { // comDir's, of an app installed elsewhere since
		coms = append(coms, filepath.Join(filepath.Dir(to), comName))
	}
	for _, p := range coms {
		if !comRuns(p, from) {
			continue
		}
		RemoveOld(p)
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			log.Println("install: removing", p+":", err)
		}
	}
	if p := filepath.Join(dir, shimName); shimRuns(p, from) {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			log.Println("install: removing", p+":", err)
		}
	}
}

// forwards says whether exe is a download Settle opens the installed
// magpie in place of: nothing is written beside it for a terminal, which
// runs the installed one.
func forwards(exe string) bool {
	if runtime.GOOS != "windows" || os.Getenv(NoInstallEnv) == "1" {
		return false
	}
	to, ok := installed()
	return ok && !samePath(exe, to) && isDownload(exe, true) && portableData() == ""
}

// samePath says whether two paths name the same file, Windows' way: in
// any case.
func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// sameBytes says whether the files at a and b hold the same bytes.
func sameBytes(a, b string) bool {
	sa, err1 := os.Stat(a)
	sb, err2 := os.Stat(b)
	if err1 != nil || err2 != nil || sa.Size() != sb.Size() {
		return false
	}
	ha, hb := fileHash(a), fileHash(b)
	return ha != "" && ha == hb
}

// inFolder says whether path is dir or lies in it, in any case.
func inFolder(path, dir string) bool {
	if dir == "" || !filepath.IsAbs(dir) {
		return false
	}
	rel, err := filepath.Rel(strings.ToLower(filepath.Clean(dir)), strings.ToLower(filepath.Clean(path)))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
