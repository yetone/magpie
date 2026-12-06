//go:build linux

package androiddns

import (
	"net"
	"os"
	"path/filepath"
	"runtime"

	"github.com/yetone/magpie/internal/appdir"
)

// etcResolvConf is the file Go's own resolver reads, and finds nowhere on
// Android. A rooted device may have one, and then it is Go's to read.
const etcResolvConf = "/etc/resolv.conf"

// Install points net's resolver at what Android resolves with, when Go's
// resolver would otherwise ask the addresses it made up. The CLI calls it
// before anything looks a name up. GOOS=linux is here too: the Linux arm64
// build runs on Android as well (#2872), and Android's GOOS includes
// linux. Anywhere /etc/resolv.conf names a server, or that isn't Android,
// nothing changes.
func Install() {
	if dial := dialFor(etcResolvConf, onAndroid(), termuxResolvConf()); dial != nil {
		// a build with cgo asks libc, which goes to netd itself and never
		// calls this; only Go's own resolver does
		net.DefaultResolver.Dial = dial
	}
}

// onAndroid is whether this process runs on Android: a GOOS=linux build
// there sees the system's folders and the variables every Android process
// is started with.
func onAndroid() bool {
	if runtime.GOOS == "android" || appdir.Getenv("ANDROID_ROOT") != "" || appdir.Getenv("ANDROID_DATA") != "" {
		return true
	}
	_, err := os.Stat("/system/bin/linker64")
	return err == nil
}

// termuxResolvConf is where Termux keeps the resolv.conf its programs read
// (its resolv-conf package writes it), "" outside Termux.
func termuxResolvConf() string {
	prefix := appdir.Getenv("PREFIX")
	if !filepath.IsAbs(prefix) {
		return ""
	}
	return filepath.Join(prefix, "etc", "resolv.conf")
}
