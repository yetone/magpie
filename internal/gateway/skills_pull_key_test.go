package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// The gateway key pull.sh runs with is on no command line it starts,
// which every user of the computer can list, and it still arrives as it
// is, one with a quote and a backslash in it too.
func TestSkillsPullKeyOnNoCommandLine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("pull.sh is for macOS and Linux (Git Bash and WSL run it on Windows)")
	}
	const key = `sk-magpie-"te\st'$HOME`
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+key {
			t.Errorf("the key arrived as %q", got)
		}
		asked.Add(1)
		http.Error(w, "no", http.StatusForbidden)
	}))
	defer srv.Close()
	// each program the script may run up to its download, telling its
	// command line before it runs
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	for _, c := range []string{"curl", "sed", "mktemp"} {
		real, err := exec.LookPath(c)
		if err != nil {
			t.Skip("no " + c)
		}
		tell := "#!/bin/sh\nprintf '%s\\n' \"" + c + " $*\" >>'" + log + "'\nexec '" + real + "' \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, c), []byte(tell), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("sh", "-s")
	cmd.Stdin = strings.NewReader(strings.ReplaceAll(skillsPullScript, "@BASE@", srv.URL))
	cmd.Env = []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir(), "MAGPIE_KEY=" + key}
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "answered 403") || asked.Load() != 1 {
		t.Fatalf("asked %d times: %v\n%s", asked.Load(), err, out)
	}
	ran, _ := os.ReadFile(log)
	if !strings.Contains(string(ran), "curl ") || !strings.Contains(string(ran), SkillsArchivePath) {
		t.Fatalf("curl's command line wasn't told:\n%s", ran)
	}
	if strings.Contains(string(ran), "sk-magpie") {
		t.Fatalf("the key is on a command line:\n%s", ran)
	}
}
