package artifact

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

// Each of the page's and the viewer's scripts is one function, and a name
// declared twice at its top is one variable: the second `var session`
// there made a shared copy think it had its session already, so the real
// one was dropped, and `var poll` hid the function a watch reads again
// with. JavaScript refuses that of let, so node reads the scripts with
// their top declarations as let.
func TestScriptsDeclareEachNameOnce(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node on PATH")
	}
	top := regexp.MustCompile(`(?m)^  var `)
	check := func(name string, js []byte) (string, error) {
		f := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(f, top.ReplaceAll(js, []byte("  let ")), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(node, "--check", f).CombinedOutput()
		return string(out), err
	}
	for name, js := range map[string][]byte{"runtime.js": runtimeJS, "shell.js": shellJS} {
		if n := len(top.FindAll(js, -1)); n < 30 {
			t.Errorf("%s: %d declarations at its top: is it still one function, indented by two?", name, n)
		}
		if out, err := check(name, js); err != nil {
			t.Errorf("%s declares a name twice at its top: %v\n%s", name, err, out)
		}
	}
	for _, js := range []string{"(function () {\n  var a = 1, b = 2;\n  var b = 3;\n})\n", "(function () {\n  var a = 1;\n  function a() {}\n})\n"} {
		if _, err := check("twice.js", []byte(js)); err == nil {
			t.Errorf("passed:\n%s", js)
		}
	}
}

// The page's runtime and the viewer's shell are two scripts with nothing
// shared between them, and both hear magpie with the one function: a fix
// to it goes to both.
func TestScriptsShareOneStream(t *testing.T) {
	re := regexp.MustCompile(`(?s)\n  // stream hears .*?\n  function stream\(.*?\n  }\n`)
	page, shell := re.Find(runtimeJS), re.Find(shellJS)
	if len(page) == 0 || !bytes.Equal(page, shell) {
		t.Errorf("stream differs:\nruntime.js:%s\nshell.js:%s", page, shell)
	}
}
