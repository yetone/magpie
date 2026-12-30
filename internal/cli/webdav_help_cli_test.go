package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/provider"
)

// --help after any of the Sync commands prints how they are used and does
// nothing, and a word after one that takes none is refused: magpie webdav
// off --help turned sync off, and upload --help put this computer's setup
// over the server's.
func TestWebdavCmdHelpDoesNothing(t *testing.T) {
	webdavHome(t)
	srv := newDAVServer(t, "pw")
	provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k1"})
	piped(t, "pw", "correct horse")
	if err := webdavCmd([]string{"on", srv.url, "user=me", "library=no"}); err != nil {
		t.Fatal(err)
	}
	cfg, _ := davsync.Load()
	up, asked := srv.file(), len(srv.passwords())
	same := func(t *testing.T) {
		t.Helper()
		if c, ok := davsync.Load(); !ok || c.URL != cfg.URL || c.AutoEvery != cfg.AutoEvery || c.FollowServer != cfg.FollowServer {
			t.Errorf("the settings changed: %v %+v", ok, c)
		}
		if n := len(srv.passwords()); n != asked {
			t.Errorf("the server was asked %d times", n-asked)
		}
		if !bytes.Equal(srv.file(), up) {
			t.Error("the server's file changed")
		}
	}
	all := []string{"show", "on", "set", "now", "auto", "usage-days", "page-size", "follow", "restore", "undo", "preview", "undo-sync", "upload", "dismiss", "take", "forget", "update-plugin", "off"}
	for _, cmd := range all {
		for _, flag := range []string{"--help", "-h"} {
			t.Run(cmd+" "+flag, func(t *testing.T) {
				out, err := stdoutOf(t, func() error { return webdavCmd([]string{cmd, flag}) })
				if err != nil || !strings.HasPrefix(out, "usage:\n  magpie webdav ") {
					t.Errorf("not the usage: %v\n%.200s", err, out)
				}
				same(t)
			})
		}
	}
	for _, cmd := range []string{"show", "now", "restore", "undo", "preview", "upload", "dismiss", "off"} {
		t.Run(cmd+" --dry-run", func(t *testing.T) {
			_, err := stdoutOf(t, func() error { return webdavCmd([]string{cmd, "--dry-run"}) })
			if err == nil || !strings.Contains(err.Error(), "takes nothing after it") {
				t.Errorf("a word it doesn't know: %v", err)
			}
			same(t)
		})
	}
	// every command the usage names is one of those tried here
	for _, line := range strings.Split(webdavUsage, "\n") {
		if f := strings.Fields(line); len(f) > 2 && strings.HasPrefix(line, "  magpie webdav ") && !strings.Contains(" "+strings.Join(all, " ")+" whether ", " "+f[2]+" ") {
			t.Errorf("magpie webdav %s isn't tried here", f[2])
		}
	}
}
