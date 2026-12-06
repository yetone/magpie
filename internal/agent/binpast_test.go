package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// pathOf is PATH made of dirs, in order.
func pathOf(dirs ...string) string { return strings.Join(dirs, string(os.PathListSeparator)) }

// samePath reports whether got is the program at want, as a lookup may
// spell it (an extension's case on Windows, a Mac's /private/var).
func samePath(got, want string) bool {
	if got == "" {
		return false
	}
	if g, err := filepath.EvalSymlinks(got); err == nil {
		got = g
	}
	if w, err := filepath.EvalSymlinks(want); err == nil {
		want = w
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(got, want)
	}
	return got == want
}

// ailinician's Windows (Discord) has VS Code's bin\copilot-shim, with the
// copilot launcher VS Code ships, before the GitHub Copilot CLI's own
// folder (GitHubCopilotCLI, copilot.exe) on PATH. The first copilot found
// was turned away as the editor's launcher (#3269), and nothing looked
// further, so magpie said Copilot CLI wasn't installed until the CLI's
// folder was moved first. The CLI further down is the CLI, for detection,
// the CLI's version and update, the program magpie starts and the
// leftover-folder check alike. On Windows the launcher is copilot.cmd and
// the CLI copilot.exe, under a PATHEXT that has both.
func TestCopilotCLIFurtherDownPathThanAnEditorsLauncher(t *testing.T) {
	home := t.TempDir()
	shimName, cliName := "copilot", "copilot"
	if runtime.GOOS == "windows" {
		shimName, cliName = "copilot.cmd", "copilot.exe"
		t.Setenv("PATHEXT", ".EXE;.CMD")
	}
	install := filepath.Join(t.TempDir(), "Microsoft VS Code")
	writeAt(t, filepath.Join(install, "resources", "app", "product.json"), `{"nameShort":"Visual Studio Code"}`)
	shim := filepath.Join(install, "bin", "copilot-shim")
	testenv.Program(t, filepath.Join(shim, shimName), "#!/bin/sh\n# vscode-copilot-launcher\n")
	if runtime.GOOS == "windows" {
		// the sh launcher beside it, which no PATHEXT names
		testenv.Program(t, filepath.Join(shim, "copilot"), "#!/bin/sh\n# vscode-copilot-launcher\n")
	}
	cliDir := filepath.Join(t.TempDir(), "GitHubCopilotCLI")
	cli := filepath.Join(cliDir, cliName)
	testenv.Program(t, cli, "#!/bin/sh\n# the CLI\n")

	t.Setenv("PATH", pathOf(shim, cliDir))
	a := copilot(home, filepath.Join(home, ".config"))
	if !a.Detected() {
		t.Error("the Copilot CLI further down PATH than VS Code's launcher is not detected")
	}
	if bin, _ := a.cliBin(); !samePath(bin, cli) {
		t.Errorf("the CLI looked for is %q, want %s", bin, cli)
	}
	if bin := a.BinPath(); !samePath(bin, cli) {
		t.Errorf("the agent's program is %q, want %s", bin, cli)
	}
	if held, known := a.cliHeld(); !held || !known {
		t.Errorf("cliHeld = %v, %v: the CLI is here", held, known)
	}

	// the launcher alone is still nothing of the CLI
	t.Setenv("PATH", shim)
	if a.Detected() || a.BinPath() != "" {
		t.Error("VS Code's copilot launcher alone is taken for the Copilot CLI")
	}

	// a first copilot that is the CLI is the one, as before, though
	// another is further down
	npm := filepath.Join(t.TempDir(), "npm-global")
	first := filepath.Join(npm, cliName)
	testenv.Program(t, first, "#!/bin/sh\n# the CLI, npm's\n")
	t.Setenv("PATH", pathOf(npm, shim, cliDir))
	if bin := a.BinPath(); !samePath(bin, first) {
		t.Errorf("with the CLI first on PATH the agent's program is %q, want %s", bin, first)
	}
	if bin, _ := a.cliBin(); !samePath(bin, first) {
		t.Errorf("with the CLI first on PATH the CLI looked for is %q, want %s", bin, first)
	}
}

// Qoder IDE ships a code launcher in its bin beside its own (ggbr on
// Discord), and Cursor's is called code too: one first on PATH is turned
// away as another editor's, and VS Code's own further down is VS Code's,
// for detection and for the portable build's data folder.
func TestVSCodeFurtherDownPathThanAnotherEditorsCode(t *testing.T) {
	useVSCodeOS(t, "windows")
	root := t.TempDir()
	name := "code"
	if runtime.GOOS == "windows" {
		name += ".cmd"
		t.Setenv("PATHEXT", ".EXE;.CMD")
	}
	qoder := filepath.Join(root, "Qoder")
	writeAt(t, filepath.Join(qoder, "resources", "app", "product.json"), `{"applicationName":"qoder","nameShort":"Qoder"}`)
	testenv.Program(t, filepath.Join(qoder, "bin", name), "#!/bin/sh\n# qoder's code\n")
	vsc := filepath.Join(root, "VSCode")
	writeAt(t, filepath.Join(vsc, "resources", "app", "product.json"), `{"applicationName":"code","nameShort":"Code"}`)
	testenv.Program(t, filepath.Join(vsc, "bin", name), "#!/bin/sh\n# code\n")
	if err := os.MkdirAll(filepath.Join(vsc, "data"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", pathOf(filepath.Join(qoder, "bin"), filepath.Join(vsc, "bin")))
	if !vscodeAt(filepath.Join(root, "config", "Code", "User")).Detected() {
		t.Error("VS Code further down PATH than Qoder's code launcher is not detected")
	}
	if data := vscodePortableData(vscodeStable); !samePath(data, filepath.Join(vsc, "data")) {
		t.Errorf("the portable VS Code's data is %q, want %s", data, filepath.Join(vsc, "data"))
	}

	// Qoder's alone is not VS Code
	t.Setenv("PATH", filepath.Join(qoder, "bin"))
	if vscodeAt(filepath.Join(root, "config", "Code", "User")).Detected() {
		t.Error("Qoder's code launcher alone is taken for VS Code")
	}
}

// A goose first on PATH may be pressly's database migration tool, a Go
// program, with Block's goose further down: Block's is the agent.
func TestGooseFurtherDownPathThanAGoGoose(t *testing.T) {
	home := t.TempDir()
	goName, blockName := "goose", "goose"
	if runtime.GOOS == "windows" {
		goName, blockName = "goose.exe", "goose.cmd"
		t.Setenv("PATHEXT", ".EXE;.CMD")
	}
	pressly := t.TempDir()
	src := filepath.Join(t.TempDir(), "main.go")
	writeAt(t, src, "package main\nfunc main() {}\n")
	gobin, err := exec.LookPath("go")
	if err != nil {
		gobin = filepath.Join(runtime.GOROOT(), "bin", "go")
	}
	build := exec.Command(gobin, "build", "-o", filepath.Join(pressly, goName), src)
	if out, err := build.CombinedOutput(); err != nil {
		t.Skipf("go build: %v %s", err, out)
	}
	block := t.TempDir()
	testenv.Program(t, filepath.Join(block, blockName), "#!/bin/sh\necho 1.9.0\n")

	t.Setenv("PATH", pressly)
	a := goose(home, filepath.Join(home, ".config"))
	if a.Detected() {
		t.Fatal("a Go goose alone is taken for the agent")
	}
	t.Setenv("PATH", pathOf(pressly, block))
	if !a.Detected() {
		t.Error("Block's goose further down PATH than a Go goose is not detected")
	}
	if held, known := a.cliHeld(); !held || !known {
		t.Errorf("cliHeld = %v, %v: Block's goose is here", held, known)
	}
}

// The JSON viewer's fx first on PATH (30 on) and the agent's fx (0.x)
// further down: the agent's version is the second's.
func TestFxVersionFurtherDownPathThanTheViewer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fx runs on macOS and Linux")
	}
	home := t.TempDir()
	viewer, agent := t.TempDir(), t.TempDir()
	testenv.Program(t, filepath.Join(viewer, "fx"), "#!/bin/sh\n# viewer\n")
	testenv.Program(t, filepath.Join(agent, "fx"), "#!/bin/sh\n# agent\n")
	says := map[string]string{viewer: "39.2.0", agent: "0.0.17"}
	wasRun := runVersion
	runVersion = func(b string) string {
		for dir, v := range says {
			if samePath(filepath.Dir(b), dir) {
				return v
			}
		}
		return ""
	}
	t.Cleanup(func() { runVersion = wasRun })
	t.Setenv("PATH", pathOf(viewer, agent))
	if v := fxVersion(home); v != "0.0.17" {
		t.Errorf("fx's version is %q, want the agent's 0.0.17 from further down PATH", v)
	}
}
