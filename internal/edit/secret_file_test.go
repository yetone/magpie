//go:build !windows

package edit

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A file magpie writes a secret into, which nothing in its text tells
// (HoldsSecret), is its user's alone to read: a new one from its first
// byte, and one that is there as soon as it is named, before the secret is
// written. One not named keeps the mode it had.
func TestHoldsSecretFileIsItsUsers(t *testing.T) {
	const had, text = `{}`, `{"env":{"TOKEN":"ghp_of_the_users"}}`
	for how, w := range map[string]func(p string) error{
		"WriteAtomic": func(p string) error { HoldsSecret(p); return WriteAtomic(p, []byte(text)) },
		"Batch":       func(p string) error { HoldsSecret(p); return new(Batch).WriteAtomic(p, []byte(text)) },
		"Once, named inside": func(p string) error {
			return Once(p, func(p string) error { HoldsSecret(p); return WriteAtomic(p, []byte(text)) })
		},
		"Once, named before": func(p string) error {
			HoldsSecret(p)
			return Once(p, func(p string) error { return WriteAtomic(p, []byte(text)) })
		},
	} {
		for _, there := range []bool{false, true} {
			p := filepath.Join(t.TempDir(), "config.json")
			if there {
				put(t, p, had, 0o644)
			}
			if err := w(p); err != nil {
				t.Fatalf("%s: %v", how, err)
			}
			if b, _ := os.ReadFile(p); string(b) != text {
				t.Fatalf("%s wrote %q", how, b)
			}
			if m := modeOf(t, p); m != 0o600 {
				t.Errorf("%s, there %v: %o, want 600", how, there, m)
			}
		}
	}

	p := filepath.Join(t.TempDir(), "plain.json")
	if err := WriteAtomic(p, []byte(text)); err != nil {
		t.Fatal(err)
	}
	if m := modeOf(t, p); m != 0o644 {
		t.Errorf("one not named: %o, want 644", m)
	}
	HoldsSecret(p)
	if m := modeOf(t, p); m != 0o600 {
		t.Errorf("one there when named: %o, want 600", m)
	}
}

// A config that is a link, as a dotfiles folder's are, is known by the file
// the link names: the secret is in that one, however it is reached.
func TestHoldsSecretThroughALink(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "dotfiles.json"), filepath.Join(dir, "config.json")
	put(t, real, "{}", 0o644)
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	HoldsSecret(link)
	if m := modeOf(t, real); m != 0o600 {
		t.Errorf("the link's file: %o, want 600", m)
	}
	// the user opened it again: magpie's next write closes it
	if err := os.Chmod(real, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{real, link} {
		if err := WriteAtomic(p, []byte(p)); err != nil {
			t.Fatal(err)
		}
		if m := modeOf(t, real); m != 0o600 {
			t.Errorf("written at %s: %o, want 600", filepath.Base(p), m)
		}
		if err := os.Chmod(real, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is a link no more: %v %v", st, err)
	}
}

// A change that failed puts a file back with the secret it had as its
// user's alone, not as the anyone's it was.
func TestHoldsSecretPutBack(t *testing.T) {
	failed := errors.New("failed")
	dir := t.TempDir()
	p, other := filepath.Join(dir, "a.json"), filepath.Join(dir, "b.json")
	put(t, p, "the secret", 0o644)
	err := OnceEach([]string{p, other}, func(files []string) error {
		HoldsSecret(files[0])
		return errors.Join(WriteAtomic(files[0], []byte("changed")), WriteAtomic(files[1], []byte("x")))
	}, func(i int) error {
		if i == 1 {
			return failed
		}
		return nil
	})
	if !errors.Is(err, failed) {
		t.Fatalf("err %v", err)
	}
	if b, _ := os.ReadFile(p); string(b) != "the secret" {
		t.Fatalf("put back as %q", b)
	}
	if m := modeOf(t, p); m != 0o600 {
		t.Errorf("put back as %o, want 600", m)
	}
}

// So does one of several steps, which learns of the secret only as it runs,
// and finds the file through a link.
func TestHoldsSecretPutBackAfterSteps(t *testing.T) {
	failed := errors.New("failed")
	dir := t.TempDir()
	real, link := filepath.Join(dir, "dotfiles.json"), filepath.Join(dir, "config.json")
	put(t, real, "the secret", 0o644)
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	err := Atomically(func() error {
		HoldsSecret(real)
		return errors.Join(WriteAtomic(link, []byte("changed")), failed)
	}, link)
	if !errors.Is(err, failed) {
		t.Fatalf("err %v", err)
	}
	if b, _ := os.ReadFile(real); string(b) != "the secret" {
		t.Fatalf("put back as %q", b)
	}
	if m := modeOf(t, real); m != 0o600 {
		t.Errorf("put back as %o, want 600", m)
	}
}

// A key whose text the user chose has no mark of magpie's. Told of one
// (KnowKey), a file that holds it is its user's alone, one looked in before
// too; too short a text, which no key is, closes nothing.
func TestKnowKey(t *testing.T) {
	const own = "a-word-of-my-own"
	text := `{"key":"` + own + `"}`
	p := filepath.Join(t.TempDir(), "config.json")
	put(t, p, text, 0o644)
	if KeepKeyed(p); modeOf(t, p) != 0o644 {
		t.Fatal("closed with no key known in it")
	}
	KnowKey("magpie")
	KnowKey("")
	if holdsKey([]byte("magpie")) || holdsKey([]byte(text)) {
		t.Error("a text that is no key is known as one")
	}
	KnowKey(own)
	if KeepKeyed(p); modeOf(t, p) != 0o600 {
		t.Errorf("the file with the user's own key is %o, want 600", modeOf(t, p))
	}
	n := filepath.Join(t.TempDir(), "new.json")
	if err := WriteAtomic(n, []byte(text)); err != nil {
		t.Fatal(err)
	}
	if m := modeOf(t, n); m != 0o600 {
		t.Errorf("a new file with it is %o, want 600", m)
	}
}
