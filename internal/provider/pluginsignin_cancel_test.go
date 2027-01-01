package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// #5016, through the window's Cancel: a plugin sign-in cancelled while the
// plugin waits for its vendor's desktop app (AStudio's session file,
// plugins#658) saves nothing when the file comes after; and one whose
// authorize fails says the plugin's reason, not "s.a.callback is not a
// function".
func TestCancelledPluginSignInSavesNothing(t *testing.T) {
	bun := testenv.Bun(t)
	home := claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/signinend/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := StartPluginSignIn("signinend", 2, nil); err == nil || !strings.Contains(err.Error(), "this AStudio account is banned") {
		t.Fatalf("a failed authorize: %v", err)
	}

	st, err := StartPluginSignIn("signinend", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	marked := func(name string) bool {
		for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(filepath.Join(home, name)); err == nil {
				return true
			}
		}
		return false
	}
	if !marked("waiting") {
		t.Fatal("the plugin never began waiting")
	}
	CancelSignIn(st.ID)
	if got, _ := SignInStatus(st.ID); got.State != "canceled" {
		t.Fatalf("after Cancel: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(home, "go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !marked("returned") {
		t.Fatal("the plugin's wait never came true")
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if plugin.SignedIn("signinend") {
		b, _ := os.ReadFile(plugin.AuthPath())
		t.Fatalf("a cancelled sign-in was saved: %s", b)
	}
	if got, _ := SignInStatus(st.ID); got.State != "canceled" {
		t.Fatalf("after the plugin answered: %+v", got)
	}
}

// signInEndFlow adds the signinend plugin in a sandbox of its own, and
// gives its home and a wait for a mark the plugin leaves there.
func signInEndFlow(t *testing.T) (string, func(string)) {
	t.Helper()
	bun := testenv.Bun(t)
	home := claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	abs, _ := filepath.Abs("../plugin/testdata/signinend/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	return home, func(name string) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(filepath.Join(home, name)); err == nil {
				return
			}
		}
		t.Fatalf("the plugin never marked %s", name)
	}
}

// #5532, through the window's Cancel: a sign-in cancelled as the vendor let
// it in, before the plugin's host had read so, was told "canceled" and its
// account was kept. The sign-in reads as what became of it, whether it is
// the window's Cancel or the CLI's Ctrl-C.
func TestCancelSaysWhatBecameOfThePluginSignIn(t *testing.T) {
	for name, cancel := range map[string]func(t *testing.T, id string){
		"cancel": func(_ *testing.T, id string) { CancelSignIn(id) },
		"wait": func(t *testing.T, id string) {
			ctx, stop := context.WithCancel(context.Background())
			stop()
			if st, err := WaitSignIn(ctx, id); (st.State == "done") != (err == nil) {
				t.Errorf("WaitSignIn = %+v, %v", st, err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			home, marked := signInEndFlow(t)
			st, err := StartPluginSignIn("signinend", 10, nil)
			if err != nil {
				t.Fatal(err)
			}
			marked("waiting")
			go func() {
				// room for a caller told "canceled" before the host read it
				time.Sleep(200 * time.Millisecond)
				_ = os.WriteFile(filepath.Join(home, "go"), nil, 0o600)
			}()
			cancel(t, st.ID)
			got, _ := SignInStatus(st.ID)
			marked("returned")
			var kept bool
			for end := time.Now().Add(time.Second); time.Now().Before(end) && !kept; time.Sleep(50 * time.Millisecond) {
				kept = len(plugin.Auths("signinend")) > 0
			}
			if want := map[bool]string{true: "done", false: "canceled"}[kept]; got.State != want {
				t.Fatalf("the sign-in reads %+v, and the account is kept: %v", got, kept)
			}
		})
	}
}

// A key pasted in place of the page's own sign-in was checked and kept
// whatever Cancel said: its check didn't know of it.
func TestCancelEndsAPastedKeysCheck(t *testing.T) {
	was := pluginPostsCallback
	pluginPostsCallback = map[string]string{"signinend": "https://vendor.test/keys"}
	t.Cleanup(func() { pluginPostsCallback = was })
	home, marked := signInEndFlow(t)
	st, err := StartPluginSignIn("signinend", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	marked("waiting")
	if !st.PasteKey {
		t.Fatalf("no key is asked for: %+v", st)
	}
	// a wrong key leaves the page's own sign-in waiting, and another key
	if err := SubmitSignInCallback(st.ID, "tok-wrong"); err == nil || !strings.Contains(err.Error(), "that key is revoked") {
		t.Fatalf("a revoked key: %v", err)
	}
	if got, _ := SignInStatus(st.ID); got.State != "waiting" {
		t.Fatalf("after a revoked key: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(home, "slowkey"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	told := make(chan error, 1)
	go func() { told <- SubmitSignInCallback(st.ID, "tok-key") }()
	marked("checking")
	CancelSignIn(st.ID)
	if got, _ := SignInStatus(st.ID); got.State != "canceled" {
		t.Fatalf("after Cancel: %+v", got)
	}
	if err := <-told; err == nil {
		t.Error("the pasted key reads as taken")
	}
	if err := os.WriteFile(filepath.Join(home, "gokey"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	marked("returned")
	ctx, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()
	for range 3 { // answers from the host after the key's was dealt with
		if _, err := plugin.Providers(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if kept := plugin.Auths("signinend"); len(kept) > 0 {
		t.Fatalf("a cancelled sign-in kept the key: %v", kept)
	}
	// and no key is taken for it any more
	if err := SubmitSignInCallback(st.ID, "tok-key"); err == nil {
		t.Error("a key was taken after the cancel")
	}
}

// A code or a key that comes once the sign-in was given up on isn't taken to
// the plugin at all.
func TestCancelledSignInAsksNothingMore(t *testing.T) {
	for name, s := range map[string]*signInFlow{
		"canceled": {done: make(chan struct{}), canceled: true},
		"finished": {done: make(chan struct{}), finished: true},
	} {
		asked := false
		_, err := s.askPlugin(func() (plugin.Saved, error) {
			asked = true
			return plugin.Saved{}, nil
		})
		if asked || !errors.Is(err, errSignInOver) {
			t.Errorf("%s: asked %v, %v", name, asked, err)
		}
	}
}
