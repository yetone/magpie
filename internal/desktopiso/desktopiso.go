// Package desktopiso makes the app that starts Claude Desktop in a folder
// of its own (#5671): ~/Applications/Claude Magpie.app, whose executable is
// a script that runs the user's Claude.app with --user-data-dir set to
// desktopdir.Isolated. Desktop's 3p folder is its userData with "-3p"
// added unless it ends so already (GY in Desktop 2.7032's and 4.4212's
// index.pre.js), so that folder holds magpie's whole 3p mode, and the
// user's own Desktop, signed in with Anthropic in
// ~/Library/Application Support/Claude, runs beside it untouched. The
// packaged Desktop drops CLAUDE_USER_DATA_DIR from its environment, so
// the flag is the one way in; it is no switch Desktop refuses to start
// with (its list: remote-debugging-port, host-rules and the like).
//
// Tried on a Mac mini with Desktop 4.4212: started from such a bundle it
// read the folder's configLibrary and asked the gateway for /v1/models,
// while a second Desktop ran in another folder; opening the bundle again
// while it ran started no second copy.
//
// macOS takes a running app for the bundle its executable is in. Run from
// the user's Claude.app, the isolated Desktop was that app to macOS
// (lsappinfo: its bundle path), so opening Claude.app, from the Dock,
// Finder or `open -a`, brought it forward and started nothing (baranwang
// on X: "claude magpie 在开启的时候无法打开 claude"). So the script runs
// Desktop from a copy of Claude.app of its own, in the app's
// Contents/Helpers (Copy): an APFS clone, which takes no room, made again
// when Claude.app's Info.plist differs from the copy's (Claude.app
// updated). Its Info.plist and signature stay Claude's own: a bundle
// whose Info.plist is changed is killed at start (its entitlements need
// the signature whole), so the copy is Claude to macOS, its icon in the
// Dock Claude's, a tile of its own. Where Claude.app is on another volume
// the copy would be a whole one (~900 MB), so none is made and Desktop
// runs from Claude.app as before.
package desktopiso

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// Name is the app's name, and its bundle's without ".app".
const Name = "Claude Magpie"

// BundleID is its CFBundleIdentifier, which says a bundle by that name is
// magpie's: one without it is the user's and is never written over.
const BundleID = "ai.usemagpie.claude-desktop"

// exeName is the script's name in Contents/MacOS.
const exeName = "claude-magpie"

// mark is in every script magpie writes.
const mark = "made by magpie (#5671)"

// scriptVersion is in the script from when it runs Desktop from a copy
// of its own: a script without it is one made before (Outdated).
const scriptVersion = "# magpie launcher 2: Desktop runs from Contents/Helpers/Claude.app"

//go:embed magpie.png
var badgePNG []byte

// Path is where the app goes for home: ~/Applications/Claude Magpie.app.
func Path(home string) string {
	return filepath.Join(home, "Applications", Name+".app")
}

// Mine says the bundle at p is one magpie made.
func Mine(p string) bool {
	info, err := os.ReadFile(filepath.Join(p, "Contents", "Info.plist"))
	return err == nil && bytes.Contains(info, []byte("<string>"+BundleID+"</string>"))
}

// Here is the app for home when magpie made it, "" when there is none.
func Here(home string) string {
	if p := Path(home); Mine(p) {
		return p
	}
	return ""
}

// Copy is the copy of Claude.app the app runs Desktop from, in its
// Contents/Helpers, made by its script.
func Copy(home string) string {
	return filepath.Join(Path(home), "Contents", "Helpers", "Claude.app")
}

// Outdated says the app at p, magpie's, has a script made before it ran
// Desktop from a copy of its own: such an app runs Desktop from Claude.app,
// which then won't open beside it.
func Outdated(p string) bool {
	b, err := os.ReadFile(filepath.Join(p, "Contents", "MacOS", exeName))
	return err == nil && !bytes.Contains(b, []byte(scriptVersion))
}

// Script is the app's executable: Desktop's own executable exe in
// claudeApp (else in /Applications or ~/Applications, where it may have
// moved since) run on dir. A Desktop already running on dir is not started
// a second time on it: two copies on one userData share no lock.
//
// Run as the app's executable on a Mac, it runs Desktop from the app's
// copy of that Claude.app (Copy), cloned first when there is none or
// Claude.app's Info.plist differs from its, so that Claude.app itself
// still opens beside it (package doc). A copy it can't make (another
// volume, a clone that failed) leaves Desktop run from Claude.app. One
// script makes the copy at a time (Contents/.copying, one older than ten
// minutes taken as left behind); another runs what is there.
//
// With claudeDir, the Claude Code Desktop's Code tab runs keeps its files
// there (#6459): Desktop takes CLAUDE_CONFIG_DIR from its environment when
// its own Settings set none (Desktop 4.23118 and 2.7032), and starts its
// sessions with it. "" leaves it ~/.claude, or whatever the user's own
// environment says.
func Script(claudeApp, exe, dir, claudeDir string) string {
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	env := ""
	if claudeDir != "" {
		env = "export CLAUDE_CONFIG_DIR=" + q(claudeDir) + "\n"
	}
	return "#!/bin/sh\n" +
		"# Claude Desktop on magpie, in a folder of its own; " + mark + ".\n" +
		"# magpie's Claude Desktop settings take it away again.\n" +
		scriptVersion + "\n" +
		"dir=" + q(dir) + "\n" +
		env +
		"exe=" + q(exe) + "\n" +
		"if /usr/bin/pgrep -f -- \"--user-data-dir=$dir( |\\$)\" >/dev/null 2>&1; then exit 0; fi\n" +
		"# run from a copy of Claude.app of its own, so macOS doesn't take it\n" +
		"# for Claude.app, which then wouldn't open beside it\n" +
		"here=\n" +
		"case \"$0\" in /*.app/Contents/MacOS/*) [ \"$(/usr/bin/uname)\" = Darwin ] && here=\"${0%/Contents/MacOS/*}\" ;; esac\n" +
		"copy=\"$here/Contents/Helpers/Claude.app\"\n" +
		"for app in " + q(claudeApp) + " /Applications/Claude.app \"$HOME/Applications/Claude.app\"; do\n" +
		"\tif [ -x \"$app/Contents/MacOS/$exe\" ]; then\n" +
		"\t\tif [ -n \"$here\" ] && ! /usr/bin/cmp -s \"$app/Contents/Info.plist\" \"$copy/Contents/Info.plist\" &&\n" +
		"\t\t\t[ \"$(/usr/bin/stat -f %d \"$app\")\" = \"$(/usr/bin/stat -f %d \"$here\")\" ]; then\n" +
		"\t\t\tlock=\"$here/Contents/.copying\"\n" +
		"\t\t\t/usr/bin/find \"$lock\" -maxdepth 0 -type d -mmin +10 -exec /bin/rmdir {} \\; 2>/dev/null\n" +
		"\t\t\tif /bin/mkdir \"$lock\" 2>/dev/null; then\n" +
		"\t\t\t\t/bin/rm -rf \"$copy.new\" \"$copy.old\"\n" +
		"\t\t\t\tif /bin/mkdir -p \"$here/Contents/Helpers\" && /bin/cp -cR \"$app\" \"$copy.new\" 2>/dev/null; then\n" +
		"\t\t\t\t\tif [ ! -e \"$copy\" ] || /bin/mv \"$copy\" \"$copy.old\"; then /bin/mv \"$copy.new\" \"$copy\"; fi\n" +
		"\t\t\t\tfi\n" +
		"\t\t\t\t/bin/rm -rf \"$copy.new\" \"$copy.old\"\n" +
		"\t\t\t\t/bin/rmdir \"$lock\"\n" +
		"\t\t\tfi\n" +
		"\t\tfi\n" +
		"\t\tif [ -n \"$here\" ] && [ -x \"$copy/Contents/MacOS/$exe\" ] && /usr/bin/cmp -s \"$app/Contents/Info.plist\" \"$copy/Contents/Info.plist\"; then\n" +
		"\t\t\texec \"$copy/Contents/MacOS/$exe\" --user-data-dir=\"$dir\" \"$@\"\n" +
		"\t\tfi\n" +
		"\t\texec \"$app/Contents/MacOS/$exe\" --user-data-dir=\"$dir\" \"$@\"\n" +
		"\tfi\n" +
		"done\n" +
		"echo 'Claude Desktop (Claude.app) is not installed' >&2\n" +
		"exit 1\n"
}

func plist(claudeApp string) string {
	version := "1.0"
	if v := plistString(filepath.Join(claudeApp, "Contents", "Info.plist"), "CFBundleShortVersionString"); v != "" {
		version = v
	}
	esc := func(s string) string {
		return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleExecutable</key>
	<string>` + exeName + `</string>
	<key>CFBundleIdentifier</key>
	<string>` + BundleID + `</string>
	<key>CFBundleName</key>
	<string>` + Name + `</string>
	<key>CFBundleDisplayName</key>
	<string>` + Name + `</string>
	<key>CFBundleIconFile</key>
	<string>` + exeName + `</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>` + esc(version) + `</string>
	<key>LSMinimumSystemVersion</key>
	<string>11.0</string>
	<key>NSHighResolutionCapable</key>
	<true/>
</dict>
</plist>
`
}

var plistKeyRe = lazyre.New(`(?s)<key>([^<]*)</key>\s*<string>([^<]*)</string>`)

// plistString is key's string in the XML Info.plist at path, "" when it
// has none or can't be read (Claude.app's is XML).
func plistString(path, key string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, m := range plistKeyRe.FindAllSubmatch(b, -1) {
		if string(m[1]) == key {
			return strings.TrimSpace(string(m[2]))
		}
	}
	return ""
}

// register has macOS read the app again (its icon among it); a var so
// tests run none.
var register = func(p string) {
	_ = proc.Command("/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister", "-f", p).Run()
}

// ErrTheirs: a bundle by the app's name is there and isn't magpie's.
var ErrTheirs = errors.New(Name + ".app is there already and isn't magpie's")

// Add makes the app for home, starting the Desktop at claudeApp on dir,
// its Code tab's Claude Code on claudeDir when one is given (Script), and
// gives its path. One of magpie's there already is made again; one that
// isn't magpie's stays, and Add fails (ErrTheirs).
func Add(home, claudeApp, dir, claudeDir string) (string, error) {
	p := Path(home)
	if _, err := os.Lstat(p); err == nil && !Mine(p) {
		return "", ErrTheirs
	}
	exe := plistString(filepath.Join(claudeApp, "Contents", "Info.plist"), "CFBundleExecutable")
	if exe == "" {
		exe = "Claude"
	}
	info := []byte(plist(claudeApp))
	script := []byte(Script(claudeApp, exe, dir, claudeDir))
	// the icon: Claude's with magpie's badge, or none when Claude's can't
	// be read (the app still starts Desktop)
	icns, iconErr := Icon(claudeApp)
	if Mine(p) {
		// made again in place, file by file: the copy of Claude.app in
		// its Contents/Helpers stays, with a Desktop that may run from it
		for _, d := range []string{"MacOS", "Resources"} {
			if err := os.MkdirAll(filepath.Join(p, "Contents", d), 0o755); err != nil {
				return "", err
			}
		}
		if err := writeOver(filepath.Join(p, "Contents", "Info.plist"), info, 0o644); err != nil {
			return "", err
		}
		if err := writeOver(filepath.Join(p, "Contents", "MacOS", exeName), script, 0o755); err != nil {
			return "", err
		}
		if iconErr == nil {
			if err := writeOver(filepath.Join(p, "Contents", "Resources", exeName+".icns"), icns, 0o644); err != nil {
				return "", err
			}
		}
		register(p)
		return p, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(p), "."+Name+".app-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	for _, d := range []string{"MacOS", "Resources"} {
		if err := os.MkdirAll(filepath.Join(tmp, "Contents", d), 0o755); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(filepath.Join(tmp, "Contents", "Info.plist"), info, 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(tmp, "Contents", "MacOS", exeName), script, 0o755); err != nil {
		return "", err
	}
	if iconErr == nil {
		if err := os.WriteFile(filepath.Join(tmp, "Contents", "Resources", exeName+".icns"), icns, 0o644); err != nil {
			return "", err
		}
	}
	// nothing at p (Mine said no and Lstat found none): a dangling
	// half-made one at most
	if err := os.RemoveAll(p); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, p); err != nil {
		return "", err
	}
	register(p)
	return p, nil
}

// writeOver writes b to name through a file beside it renamed over it, so
// a script running name reads it whole, old or new.
func writeOver(name string, b []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(name), "."+filepath.Base(name)+"-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), mode); err != nil {
		return err
	}
	return os.Rename(f.Name(), name)
}

// Remove takes the app away when magpie made it, and gives the path it
// was at, "" when there was none of magpie's.
// A Desktop running from the app's copy of Claude.app is quit first: the
// copy goes with the app.
func Remove(home string) (string, error) {
	p := Here(home)
	if p == "" {
		return "", nil
	}
	if err := quitCopy(Copy(home)); err != nil {
		return "", err
	}
	if err := os.RemoveAll(p); err != nil {
		return "", err
	}
	return p, nil
}

// quitCopy quits what runs from the copy of Claude.app at twin (its main
// executable; Electron's helpers end with it): SIGTERM, which Electron
// takes as a quit, then a wait of up to ten seconds for it to be gone. A
// var for tests.
var quitCopy = func(twin string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	pat := "^" + regexp.QuoteMeta(filepath.Join(twin, "Contents", "MacOS")) + "/"
	if on, err := copyRunning(pat); err != nil || !on {
		return err
	}
	askTool("/usr/bin/pkill", "-TERM", "-f", pat)
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if on, err := copyRunning(pat); err != nil || !on {
			return err
		}
	}
	return errors.New("Claude Magpie is still running")
}

// copyRunning says a process whose command line matches pat runs: pgrep
// through proc.Ask, so one stuck in the kernel holds no caller. Its exit
// 1 is none; any other failure is not known, and nothing is removed from
// under a Desktop that may still run.
func copyRunning(pat string) (bool, error) {
	_, err := askTool("/usr/bin/pgrep", "-f", pat)
	var ee *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &ee) && ee.ExitCode() == 1:
		return false, nil
	}
	return false, fmt.Errorf("can't tell whether Claude Magpie runs: %w", err)
}

// askTool runs a process tool with five seconds to answer.
func askTool(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return proc.Ask(ctx, name, args...)
}

// Icon is the app's icon, as an .icns: Claude.app's own (its
// CFBundleIconFile, electron.icns in 2.7032 and 4.4212), its largest
// picture with magpie's badge at the bottom right, at 1024, 512, 256 and
// 128 pixels.
func Icon(claudeApp string) ([]byte, error) {
	name := plistString(filepath.Join(claudeApp, "Contents", "Info.plist"), "CFBundleIconFile")
	if name == "" {
		name = "electron.icns"
	}
	if filepath.Ext(name) == "" {
		name += ".icns"
	}
	b, err := os.ReadFile(filepath.Join(claudeApp, "Contents", "Resources", filepath.Base(name)))
	if err != nil {
		return nil, err
	}
	base, err := largestPNG(b)
	if err != nil {
		return nil, err
	}
	big := Badged(base, 1024)
	var out bytes.Buffer
	out.WriteString("icns")
	binary.Write(&out, binary.BigEndian, uint32(0))
	for _, e := range []struct {
		kind string
		size int
	}{{"ic10", 1024}, {"ic09", 512}, {"ic08", 256}, {"ic07", 128}} {
		img := image.Image(big)
		if e.size != 1024 {
			img = scaled(big, e.size)
		}
		var pb bytes.Buffer
		if err := png.Encode(&pb, img); err != nil {
			return nil, err
		}
		out.WriteString(e.kind)
		binary.Write(&out, binary.BigEndian, uint32(8+pb.Len()))
		out.Write(pb.Bytes())
	}
	res := out.Bytes()
	binary.BigEndian.PutUint32(res[4:8], uint32(len(res)))
	return res, nil
}

// IcnsPNG is the largest picture an .icns holds as a PNG of size pixels
// across, for an app's icon shown at a small size (clientapp).
func IcnsPNG(b []byte, size int) ([]byte, error) {
	img, err := largestPNG(b)
	if err != nil {
		return nil, err
	}
	if s := img.Bounds().Size(); s.X > size || s.Y > size {
		img = scaled(img, size)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// largestPNG is the largest PNG picture an .icns holds.
func largestPNG(b []byte) (image.Image, error) {
	if len(b) < 8 || string(b[:4]) != "icns" {
		return nil, errors.New("not an icns file")
	}
	var best image.Image
	area := 0
	for i := 8; i+8 <= len(b); {
		n := int(binary.BigEndian.Uint32(b[i+4 : i+8]))
		if n < 8 || i+n > len(b) {
			break
		}
		data := b[i+8 : i+n]
		if bytes.HasPrefix(data, []byte("\x89PNG")) {
			if img, err := png.Decode(bytes.NewReader(data)); err == nil {
				if s := img.Bounds().Size(); s.X*s.Y > area {
					best, area = img, s.X*s.Y
				}
			}
		}
		i += n
	}
	if best == nil {
		return nil, errors.New("no PNG picture in the icns")
	}
	return best, nil
}

func scaled(src image.Image, size int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	return dst
}

// Badged is base at size pixels with magpie's badge over its bottom
// right: a white disc with a hairline rim and magpie's bird in it, a
// little over a third of the icon across. macOS's icon grid keeps the
// picture inside ~80% of the canvas, so the disc sits on the artwork's
// corner, not the canvas's.
func Badged(base image.Image, size int) *image.NRGBA {
	out := scaled(base, size)
	d := size * 38 / 100
	right := size * 91 / 100
	r := image.Rect(right-d, right-d, right, right)
	disc := image.NewNRGBA(image.Rect(0, 0, d, d))
	// drawn at four times its size and scaled down, for smooth edges
	const ss = 4
	big := image.NewNRGBA(image.Rect(0, 0, d*ss, d*ss))
	c := float64(d*ss) / 2
	rim := float64(d*ss) * 0.03
	for y := 0; y < d*ss; y++ {
		for x := 0; x < d*ss; x++ {
			dx, dy := float64(x)+0.5-c, float64(y)+0.5-c
			dist2 := dx*dx + dy*dy
			switch {
			case dist2 <= (c-rim)*(c-rim):
				big.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 255})
			case dist2 <= c*c:
				big.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 40})
			}
		}
	}
	xdraw.CatmullRom.Scale(disc, disc.Bounds(), big, big.Bounds(), xdraw.Src, nil)
	xdraw.Draw(out, r, disc, image.Point{}, xdraw.Over)
	if bird, err := png.Decode(bytes.NewReader(badgePNG)); err == nil {
		in := d * 74 / 100
		off := (d - in) / 2
		xdraw.CatmullRom.Scale(out, image.Rect(r.Min.X+off, r.Min.Y+off, r.Min.X+off+in, r.Min.Y+off+in), bird, bird.Bounds(), xdraw.Over, nil)
	}
	return out
}
