package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A key magpie was to read from a file and couldn't stops it: `magpie web`
// would make up another otherwise, and serve the page with that (#12249).
func TestMainStopsAtAKeyFileItCannotRead(t *testing.T) {
	if os.Getenv("MAGPIE_TEST_RUN_MAIN") == "1" {
		os.Args = []string{"magpie", "version"}
		Main("v0.1.4242")
		return
	}
	gone := filepath.Join(t.TempDir(), "web_key")
	cmd := exec.Command(os.Args[0], "-test.run=^TestMainStopsAtAKeyFileItCannotRead$")
	cmd.Env = append(os.Environ(), "MAGPIE_TEST_RUN_MAIN=1", "HOME=", "USERPROFILE=", "home=",
		"MAGPIE_WEB_KEY=", "MAGPIE_WEB_KEY_FILE="+gone)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Errorf("magpie went on:\n%s", out)
	}
	if !strings.Contains(string(out), "magpie: MAGPIE_WEB_KEY_FILE: open "+gone) {
		t.Errorf("it doesn't say which file:\n%s", out)
	}
	if strings.Contains(string(out), "v0.1.4242") {
		t.Errorf("the command ran:\n%s", out)
	}
}
