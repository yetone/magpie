package provider

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/settings"
)

// Alex on Discord: with "Download Claude Code automatically" off and no
// Claude Code here, neither an account's request (FetchClaudeCode) nor a
// Claude sign-in downloads one. The sign-in fails at once, saying to
// install it with Anthropic's command.
func TestNoClaudeCodeDownloadWhileOff(t *testing.T) {
	isolate(t)
	var downloads atomic.Int32
	downloadClaudeCode = func(context.Context) error {
		downloads.Add(1)
		return errors.New("downloaded")
	}
	s, err := settings.LoadChecked()
	if err != nil {
		t.Fatal(err)
	}
	s.ClaudeCodeNoDownload = true
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.ClaudeCodeNoDownload = false
		_ = settings.Save(s)
	})

	if fetching, err := FetchClaudeCode(); fetching || !errors.Is(err, claudecode.ErrDownloadOff) {
		t.Fatalf("FetchClaudeCode() while off = %v, %v; want ErrDownloadOff", fetching, err)
	}
	endClaudeCodeFetch()
	if err := fetchClaudeCode(context.Background()); !errors.Is(err, claudecode.ErrDownloadOff) {
		t.Fatalf("fetchClaudeCode while off = %v", err)
	}

	st, err := StartSignInWith("claude", SignInOptions{})
	if err == nil {
		CancelSignIn(st.ID)
		t.Fatalf("the sign-in started (%s) with no Claude Code and the download off", st.State)
	}
	if !strings.Contains(err.Error(), "install it with `"+claudecode.InstallCommand()+"`") || strings.Contains(err.Error(), "magpie claude-code install") {
		t.Errorf("sign-in error %q, want the install command and no magpie download", err)
	}
	if n := downloads.Load(); n != 0 {
		t.Fatalf("%d downloads while off", n)
	}
}
