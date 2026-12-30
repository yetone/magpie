package access

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

func iconHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
}

func storedIcon(t *testing.T, mark string) (ref, path string) {
	t.Helper()
	ref, err := provider.StoreIcon([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR-" + mark))
	if err != nil {
		t.Fatal(err)
	}
	return ref, provider.IconFile(strings.TrimPrefix(ref, "file:"))
}

// A key takes an icon of magpie's own or a kept picture, and gives it up
// (chen on Discord); a name that is neither changes nothing.
func TestKeyIcon(t *testing.T) {
	iconHome(t)
	id, _ := addKey(t, "Laptop")
	shown := func() string {
		t.Helper()
		keys, err := List()
		if err != nil || len(keys) == 0 {
			t.Fatal(keys, err)
		}
		return keys[0].Icon
	}
	set := func(v string) error { _, err := Update("icon-key", Change{Key: id, Icon: v}); return err }
	ref, _ := storedIcon(t, "own")
	for _, v := range []string{"openai", "claude-color", ref} {
		if err := set(v); err != nil || shown() != v {
			t.Fatalf("%q: shown %q, %v", v, shown(), err)
		}
	}
	for _, v := range []string{"file:0123456789abcdef.png", "file:../keys.json", "https://example.com/a.png", "a/b", "<b>", strings.Repeat("a", 81)} {
		if err := set(v); err == nil || shown() != ref {
			t.Errorf("%q was taken: shown %q", v, shown())
		}
	}
	for _, v := range []string{"", "generic"} {
		if err := set("openai"); err != nil {
			t.Fatal(err)
		}
		if err := set(v); err != nil || shown() != "" {
			t.Errorf("%q: shown %q, %v", v, shown(), err)
		}
	}
	if b, err := os.ReadFile(Path()); err != nil || strings.Contains(string(b), `"icon"`) {
		t.Errorf("a key without an icon still names one: %v", err)
	}
}

// An icon is the key's own: the others of its group keep theirs.
func TestKeyIconIsNotTheGroups(t *testing.T) {
	iconHome(t)
	a, _ := addKey(t, "A")
	b, _ := addKey(t, "B")
	for _, id := range []string{a, b} {
		if _, err := Update("group-key", Change{Key: id, Group: "Team"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Update("icon-key", Change{Key: a, Icon: "openai"}); err != nil {
		t.Fatal(err)
	}
	if k := keyByID(t, b); k.Icon != "" {
		t.Errorf("the other key of the group shows %q", k.Icon)
	}
}

// The default key, whose value settings.json holds too, takes an icon
// without that value being written again.
func TestDefaultKeyIcon(t *testing.T) {
	iconHome(t)
	id, _ := addKey(t, "Shared")
	if err := settings.Edit(func(s *settings.Settings) error { s.LANKeyID = id; return nil }); err != nil {
		t.Fatal(err)
	}
	was, err := os.ReadFile(settings.Path())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Update("icon-key", Change{Key: id, Icon: "openai"}); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(settings.Path()); string(now) != string(was) {
		t.Errorf("settings.json was written:\n%s\nwas\n%s", now, was)
	}
}

// A picture a key shows stays when a saved provider clears out the ones
// nothing shows; keys that can't be read are unknown, so all stay then.
func TestKeyIconPictureIsKept(t *testing.T) {
	iconHome(t)
	id, _ := addKey(t, "Laptop")
	ref, own := storedIcon(t, "own")
	_, stray := storedIcon(t, "stray")
	if _, err := Update("icon-key", Change{Key: id, Icon: ref}); err != nil {
		t.Fatal(err)
	}
	prune := func(name string) {
		t.Helper()
		old := time.Now().Add(-2 * time.Hour)
		os.Chtimes(own, old, old)
		os.Chtimes(stray, old, old)
		if err := provider.Save(provider.Provider{ID: name, Name: name, Chat: "http://127.0.0.1:1/v1", Key: "k"}); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), raw[:len(raw)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	prune("one")
	for _, p := range []string{own, stray} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s removed while the keys couldn't be read", p)
		}
	}
	if err := os.WriteFile(Path(), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	prune("two")
	if _, err := os.Stat(own); err != nil {
		t.Errorf("the key's picture was removed: %v", err)
	}
	if _, err := os.Stat(stray); err == nil {
		t.Error("a picture nothing shows was kept")
	}
}
