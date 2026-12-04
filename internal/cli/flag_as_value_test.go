package cli

import (
	"bytes"
	"os"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/profile"
	"github.com/yetone/magpie/internal/provider"
)

func withStdin(t *testing.T, text string, fn func()) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(text); err != nil {
		t.Fatal(err)
	}
	w.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() {
		os.Stdin = old
		r.Close()
	}()
	fn()
}

// CLI commands must never save an unrecognized flag (such as --bogus, --readonly,
// or --force) as an API key, gateway key name, or profile name; `provider key`
// accepts `-` / `--stdin` to read the key from stdin.
func TestCLIRefusesFlagsAsValues(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("DSH_HOME", "")

	if err := provider.Save(provider.Provider{
		ID: "fake", Name: "Fake", Key: "sk-real-key-0123456789", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1"},
	}); err != nil {
		t.Fatal(err)
	}

	// `provider key fake -` reads key from stdin.
	withStdin(t, "sk-from-dash\n", func() {
		if err := providerCmd([]string{"provider", "key", "fake", "-"}); err != nil {
			t.Fatalf("provider key fake -: %v", err)
		}
	})
	if p, err := provider.Find("fake"); err != nil || p.Key != "sk-from-dash" {
		t.Fatalf("after `-`, key = %q (err=%v), want sk-from-dash", p.Key, err)
	}

	// `provider key fake --stdin` also reads key from stdin.
	withStdin(t, "sk-from-stdin\n", func() {
		if err := providerCmd([]string{"provider", "key", "fake", "--stdin"}); err != nil {
			t.Fatalf("provider key fake --stdin: %v", err)
		}
	})
	if p, err := provider.Find("fake"); err != nil || p.Key != "sk-from-stdin" {
		t.Fatalf("after `--stdin`, key = %q (err=%v), want sk-from-stdin", p.Key, err)
	}

	// An unknown flag must be refused without overwriting the stored key.
	if err := providerCmd([]string{"provider", "key", "fake", "--bogus"}); err == nil {
		t.Fatal("provider key fake --bogus succeeded, want error")
	}
	if p, err := provider.Find("fake"); err != nil || p.Key != "sk-from-stdin" {
		t.Fatalf("after refused --bogus, key = %q (err=%v), want sk-from-stdin", p.Key, err)
	}

	// `provider add <preset> --bogus` must refuse the flag rather than saving it as Key.
	if err := addProvider([]string{"openai", "--bogus"}); err == nil {
		t.Fatal("provider add openai --bogus succeeded, want error")
	}
	if _, err := provider.Find("openai"); err == nil {
		t.Fatal("provider add openai --bogus still created openai provider")
	}

	// `gateway-key add --readonly` (typo for --read-only) must not create a full-access key named "--readonly".
	var out bytes.Buffer
	if err := gatewayKeysTo(&out, []string{"add", "--readonly"}); err == nil {
		t.Fatal("gateway-key add --readonly succeeded, want error")
	}
	if ks, err := access.List(); err != nil || len(ks) != 0 {
		t.Fatalf("gateway keys after refused --readonly = %+v (err=%v), want empty", ks, err)
	}

	// `magpie save --force` must not create a profile named "--force".
	if err := profiles([]string{"save", "--force"}); err == nil {
		t.Fatal("save --force succeeded, want error")
	}
	if ps, err := profile.Load(); err != nil || len(ps) != 0 {
		t.Fatalf("profiles after refused --force = %+v (err=%v), want empty", ps, err)
	}
}
