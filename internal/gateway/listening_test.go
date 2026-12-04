package gateway

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// clientShellEnv carries the folder magpie keeps its files in to the
// test binary started again as a command in another shell.
const clientShellEnv = "MAGPIE_TEST_CLIENT_SHELL_CONFIG"

// The serving process writes down where it listens and who it is, so a
// command run in another shell without MAGPIE_ADDR (ljlwlcz on X) finds it;
// the note goes when it ends.
//
// The other shell is another process: this test binary started again with
// MAGPIE_ADDR unset. Cleared in the serving process, it moved the gateway
// itself, whose follow loop read settings' 127.0.0.1:3425 in its place
// and listened there before ClientURL asked (#8967).
func TestServingWritesDownWhereItListens(t *testing.T) {
	if dir := os.Getenv(clientShellEnv); dir != "" {
		t.Setenv("XDG_CONFIG_HOME", dir)
		t.Setenv("MAGPIE_ADDR", "")
		fmt.Printf("client-url=%s\n", ClientURL())
		return
	}
	fresh(t)
	addr := freeAddr(t)
	t.Setenv("MAGPIE_ADDR", addr)
	was := Serves
	Serves = "web"
	t.Cleanup(func() { Serves = was })
	s := New()
	stop, done := listening(t, s)
	// the note is written just after the socket is up, so wait for it
	var l Listening
	var ok bool
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if l, ok = ReadListening(); ok {
			break
		}
	}
	if !ok || l.Addr != addr || l.Pid != os.Getpid() || l.Serves != "web" {
		t.Fatalf("while serving: %+v %v (want %s)", l, ok, addr)
	}
	// what a client without MAGPIE_ADDR is told, in another shell
	cmd := proc.CommandContext(t.Context(), os.Args[0], "-test.run=^TestServingWritesDownWhereItListens$")
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "MAGPIE_ADDR=")
	}), clientShellEnv+"="+os.Getenv("XDG_CONFIG_HOME"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the other shell: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "client-url=http://"+addr+"\n") {
		t.Errorf("ClientURL in another shell, want http://%s:\n%s", addr, out)
	}
	if got, _ := ReadListening(); got.Addr != addr {
		t.Errorf("the serving gateway moved to %s while the other shell asked", got.Addr)
	}
	stop()
	<-done
	if _, ok := ReadListening(); ok {
		t.Error("the note stayed after the gateway ended")
	}
}

// A magpie that took the gateway over has written its own note by the time
// the old one ends: the old one leaves it.
func TestEndingLeavesAnotherPidsNote(t *testing.T) {
	fresh(t)
	recordListening(&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 4000})
	b, err := os.ReadFile(ListeningPath())
	if err != nil {
		t.Fatal(err)
	}
	other := strings.Replace(string(b), `"pid":`, `"pid":1`, 1) // 1<pid>
	if err := os.WriteFile(ListeningPath(), []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	forgetListening()
	if _, ok := ReadListening(); !ok {
		t.Error("a note of another process was removed")
	}
}

// A note that doesn't parse or has no usable address is unknown, never an
// address to ask.
func TestUnreadableNoteIsUnknown(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	os.MkdirAll(ListeningPath()[:strings.LastIndex(ListeningPath(), string(os.PathSeparator))], 0o700)
	for _, body := range []string{`{"addr":"127.0.0.1:99`, `{"addr":"nope","pid":5}`, `{"addr":"127.0.0.1:9","pid":0}`, ``} {
		os.WriteFile(ListeningPath(), []byte(body), 0o600)
		if _, ok := ReadListening(); ok {
			t.Errorf("%q was read as a note", body)
		}
		if got := ClientURL(); got != URL() {
			t.Errorf("%q: ClientURL %s, want %s", body, got, URL())
		}
	}
}

// Moving the gateway (another port) moves the note with it.
func TestRelistenMovesTheNote(t *testing.T) {
	fresh(t)
	s := New()
	first, err := s.listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.ln = first
	to := freeAddr(t)
	t.Setenv("MAGPIE_ADDR", to)
	if err := s.Relisten(); err != nil {
		t.Fatal(err)
	}
	defer s.ln.Close()
	if l, ok := ReadListening(); !ok || l.Addr != to {
		t.Errorf("after moving: %+v %v, want %s", l, ok, to)
	}
}

// Two pods on one volume (a rolling update) both run magpie as pid 1, so
// the old pod's end removed the gateway.json the new pod had written over
// its own. Only this process's own file, by pid, start and machine, is
// removed.
func TestForgetListeningKeepsAnotherPods(t *testing.T) {
	fresh(t)
	other := ownListening("10.0.0.7:3425")
	other.Host = "magpie-7d9f-new"
	b, _ := json.Marshal(other)
	os.MkdirAll(filepath.Dir(ListeningPath()), 0o700)
	if err := os.WriteFile(ListeningPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	forgetListening()
	if _, ok := ReadListening(); !ok {
		t.Fatal("another pod's gateway.json, with this pid, was removed")
	}
	other.Host, other.Started = podName, "2001-01-01T00:00:00Z"
	b, _ = json.Marshal(other)
	os.WriteFile(ListeningPath(), b, 0o600)
	forgetListening()
	if _, ok := ReadListening(); !ok {
		t.Fatal("a gateway.json of another start, with this pid, was removed")
	}
	b, _ = json.Marshal(ownListening("127.0.0.1:3425"))
	os.WriteFile(ListeningPath(), b, 0o600)
	forgetListening()
	if _, ok := ReadListening(); ok {
		t.Fatal("this process's own gateway.json was kept")
	}
}
