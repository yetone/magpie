package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// codexProfile is the permission profile a sent Codex runs under. Its
// workspace-write sandbox keeps a command from writing outside the folder,
// and lets it read the whole disk; what it reads goes into a page, whose
// own scripts may send it anywhere (#12171).
const codexProfile = "magpie-comment"

// codexNoCommands take a Codex's commands and its image viewer away, where
// they can't be kept to the folder.
var codexNoCommands = []string{"-c", "features.shell_tool=false", "-c", "features.unified_exec=false", "-c", "features.view_image=false"}

// codexFeatures is what the Codex at bin prints of its features when it is
// started in dir with args; a var for tests.
var codexFeatures = func(ctx context.Context, dir, bin string, args ...string) string {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := proc.ProbeContext(ctx, bin, append(slices.Clone(args), "features", "list")...)
	cmd.Dir = dir
	out, _ := proc.OutputOf(cmd)
	return string(out)
}

// codexOpensNothing is whether a Codex started with codexNoCommands has
// neither commands nor its image viewer. One before 0.150 has no switch for
// the viewer and passes over the setting without a word, so Codex is asked
// what it makes of them.
func codexOpensNothing(ctx context.Context, dir, bin string) bool {
	off := map[string]bool{}
	for l := range strings.Lines(codexFeatures(ctx, dir, bin, codexNoCommands...)) {
		if f := strings.Fields(l); len(f) > 1 {
			off[f[0]] = f[len(f)-1] == "false"
		}
	}
	return off["shell_tool"] && off["view_image"]
}

// sendCodex runs codex on prompt in dir, home when that is the user's, in
// the session sid when there is one.
func sendCodex(ctx context.Context, dir, prompt, bin, sid string, home bool) (string, error) {
	last, err := appdir.CreateTemp("", "magpie-send-*.txt")
	if err != nil {
		return "", err
	}
	last.Close()
	defer os.Remove(last.Name())
	// the profile names it, and a link is no help to one inside the sandbox
	if real, err := filepath.EvalSymlinks(bin); err == nil {
		bin = real
	}
	// the temp folder every program of the user's shares isn't the run's
	tmp, err := appdir.MkdirTemp("", "magpie-send-tmp-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	env := []string{"TMPDIR=" + tmp, "TMPPREFIX=" + filepath.Join(tmp, "zsh")}
	run := func(held ...string) ([]byte, []byte, []byte, error) {
		args := []string{"exec"}
		if sid != "" {
			args = append(args, "resume", sid)
		}
		args = append(args, "--skip-git-repo-check", "-c", `sandbox_mode="workspace-write"`)
		args = append(append(args, held...), "-o", last.Name(), "-")
		out, errb, err := sendRun(ctx, dir, prompt, env, bin, args...)
		said, _ := os.ReadFile(last.Name())
		return bytes.TrimSpace(said), out, errb, err
	}
	// without the profile, what opens files is off or the run isn't started
	bare := func() ([]byte, []byte, []byte, error) {
		if !codexOpensNothing(ctx, dir, bin) {
			if err := ctx.Err(); err != nil {
				return nil, nil, nil, err
			}
			return nil, nil, nil, errors.New("Codex can't be kept from opening your other files here, so the comment wasn't sent to it. Update Codex and send it again.")
		}
		return run(codexNoCommands...)
	}
	held := []string{"-c", "default_permissions=" + tomlText(codexProfile), "-c", "permissions." + codexProfile + ".filesystem=" + codexFiles(dir, bin, home)}
	var said, out, errb []byte
	if !codexHasProfiles(codexVersion(bin)) {
		// it would pass over the profile without a word
		said, out, errb, err = bare()
	} else if said, out, errb, err = run(held...); len(said) == 0 && (bytes.Contains(errb, []byte("refusing to run unsandboxed")) || bytes.Contains(out, []byte("refusing to run unsandboxed"))) {
		// Windows' sandbox without an administrator's setup keeps nothing
		// from being read, and Codex doesn't start under a profile that
		// asks for it
		said, out, errb, err = bare()
	}
	if len(said) == 0 {
		return "", runError(err, errb, out)
	}
	return string(said), nil
}

// codexFiles is what a sent Codex's commands may open, as the TOML of a
// permission profile's filesystem: the folder it works in, the run's own
// temp folder and what programs need of the system. In the user's home it
// reads what isn't hidden or an app's own, and writes nothing.
func codexFiles(dir, bin string, home bool) string {
	var in []string
	if home {
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			if n := e.Name(); !strings.HasPrefix(n, ".") && !slices.ContainsFunc(appHomes(), func(a string) bool { return strings.EqualFold(a, n) }) {
				in = append(in, tomlText(n)+`="read"`)
			}
		}
	} else {
		in = append(in, `"."="write"`)
		for _, n := range agyKept {
			in = append(in, tomlText(n)+`="read"`)
		}
	}
	all := []string{`":minimal"="read"`, `":tmpdir"="write"`}
	if len(in) > 0 {
		all = append(all, `":workspace_roots"={`+strings.Join(in, ",")+`}`)
	}
	// every program's temp files: a workspace-write sandbox has them open
	for _, p := range []string{"/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp"} {
		if runtime.GOOS == "darwin" || !strings.HasPrefix(p, "/private") {
			all = append(all, tomlText(p)+`="deny"`)
		}
	}
	if runtime.GOOS == "darwin" {
		all = append(all, `"/System/Library/OpenSSL"="read"`) // node doesn't start without its config
	}
	// on Linux the sandbox starts Codex again from inside
	self := bin
	if at := strings.Index(filepath.ToSlash(bin), "/node_modules/@openai/"); at >= 0 {
		self = bin[:at+len("/node_modules/@openai")]
	}
	all = append(all, tomlText(self)+`="read"`)
	return "{" + strings.Join(all, ",") + "}"
}

// tomlText is s as a TOML string: a JSON one is.
func tomlText(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// codexVersion is what the Codex at bin says its version is; a var for
// tests.
var codexVersion = proc.Version

var codexVersionRe = lazyre.New(`(\d+)\.(\d+)\.\d+`)

// codexHasProfiles is whether a Codex of the version that said so keeps to
// a permission profile given on its command line. 0.138.0 was tried.
func codexHasProfiles(said string) bool {
	m := codexVersionRe.FindStringSubmatch(said)
	if m == nil {
		return false
	}
	major, err := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	return errors.Join(err, err2) == nil && (major > 0 || minor >= 138)
}
