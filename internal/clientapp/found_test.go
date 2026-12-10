package clientapp

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRememberKeepsAFoundApp(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stored := 0
	store := func(b []byte) (string, error) {
		stored++
		return "file:" + string(b) + ".png", nil
	}
	if len(Found()) != 0 {
		t.Fatalf("Found with no file = %v", Found())
	}
	Remember("Cherry-Studio", App{Name: "Cherry Studio", Icon: []byte("c")}, store)
	Remember("Chatbox", App{Name: "Chatbox"}, store)
	got := Found()
	if got["Cherry-Studio"] != (Look{Name: "Cherry Studio", Icon: "file:c.png"}) || got["Chatbox"] != (Look{Name: "Chatbox"}) {
		t.Fatalf("Found = %v", got)
	}
	b, _ := os.ReadFile(path())
	st, _ := os.Stat(path())
	Remember("Cherry-Studio", App{Name: "Cherry Studio", Icon: []byte("c")}, store)
	Remember("Chatbox", App{Name: "Chatbox"}, store)
	if st2, _ := os.Stat(path()); stored != 1 || !st2.ModTime().Equal(st.ModTime()) {
		t.Errorf("found again unchanged: %d icons stored, file written again %v", stored, !st2.ModTime().Equal(st.ModTime()))
	}
	if b2, _ := os.ReadFile(path()); string(b2) != string(b) {
		t.Errorf("the file changed with nothing new:\n%s\n%s", b, b2)
	}
	// an icon found later, a name changed with the app's new version
	Remember("Chatbox", App{Name: "Chatbox CE", Icon: []byte("x")}, store)
	if got := Found()["Chatbox"]; got != (Look{Name: "Chatbox CE", Icon: "file:x.png"}) {
		t.Errorf("found changed: %v", got)
	}
	// an icon the store refuses leaves the name
	Remember("Big", App{Name: "Big", Icon: []byte("big")}, func([]byte) (string, error) { return "", errors.New("too big") })
	if got := Found()["Big"]; got != (Look{Name: "Big"}) {
		t.Errorf("an icon refused: %v", got)
	}
}

func TestRememberLeavesAFileItCantRead(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(path()), 0o755); err != nil {
		t.Fatal(err)
	}
	bad := []byte(`{"Cherry-Studio": {"name": "Cherry St`)
	if err := os.WriteFile(path(), bad, 0o644); err != nil {
		t.Fatal(err)
	}
	Remember("Chatbox", App{Name: "Chatbox"}, nil)
	if b, _ := os.ReadFile(path()); string(b) != string(bad) {
		t.Errorf("a half-written file was written over: %s", b)
	}
	if Found() != nil {
		t.Errorf("Found of a half-written file = %v", Found())
	}
}
