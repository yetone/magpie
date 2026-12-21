package cli

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gui"
	"github.com/yetone/magpie/internal/netfs"
)

// kitemoon_X on X ran the container in Kubernetes with /config on an
// NFS-backed volume, and the SQLite files in it were corrupted with
// nothing said. `magpie web` (and `magpie serve --web`, through printWeb)
// says once, as it starts, which folder is on what and what to do; on a
// local disk it says nothing.
func TestWebStartSaysTheFolderIsOnNFS(t *testing.T) {
	old := onNetworkFS
	t.Cleanup(func() { onNetworkFS = old })
	w := &gui.Web{Addr: "127.0.0.1:3430", Link: "http://127.0.0.1:3430/?k=abc"}

	onNetworkFS = func() []netfs.Mount { return []netfs.Mount{{Dir: "/config/magpie", FS: "NFS"}} }
	out, _ := captureStdout(t, func() error { printWeb(w); return nil })
	if n := strings.Count(out, "/config/magpie is on NFS"); n != 1 {
		t.Fatalf("said %d times, want once:\n%s", n, out)
	}
	for _, s := range []string{"SQLite", "corrupted", "block storage", "ReadWriteOnce", "usemagpie.ai/docs/docker#block-storage"} {
		if !strings.Contains(out, s) {
			t.Errorf("the line lacks %q:\n%s", s, out)
		}
	}

	onNetworkFS = func() []netfs.Mount { return nil }
	out, _ = captureStdout(t, func() error { printWeb(w); return nil })
	if strings.Contains(out, "network filesystem") {
		t.Errorf("a local disk is warned about:\n%s", out)
	}
	if netfsLine() != "" {
		t.Error("netfsLine says something for a local disk")
	}
}

// `magpie serve`, the image's own command, says it as it starts too.
func TestServeStartSaysTheFolderIsOnNFS(t *testing.T) {
	old := onNetworkFS
	t.Cleanup(func() { onNetworkFS = old })
	onNetworkFS = func() []netfs.Mount {
		return []netfs.Mount{{Dir: "/config/magpie", FS: "SMB"}, {Dir: "/config/cache/magpie", FS: "SMB"}}
	}
	out, _ := captureStdout(t, func() error { printServe(); return nil })
	if n := strings.Count(out, "/config/magpie and /config/cache/magpie are on SMB"); n != 1 {
		t.Fatalf("said %d times, want once:\n%s", n, out)
	}
	onNetworkFS = func() []netfs.Mount { return nil }
	out, _ = captureStdout(t, func() error { printServe(); return nil })
	if strings.Contains(out, "network filesystem") {
		t.Errorf("a local disk is warned about:\n%s", out)
	}
}
