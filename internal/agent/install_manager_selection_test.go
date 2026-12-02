package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// fakeManager puts a Node.js package manager in dir that answers
// --version with version, shaped as this OS has it: a script elsewhere;
// on Windows bun.exe (which is never run here) and the .cmd npm, pnpm
// and yarn have.
func fakeManager(t *testing.T, dir, name, version string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		testenv.Program(t, filepath.Join(dir, name), "#!/bin/sh\nprintf '%s\\n' '"+version+"'\n")
		return
	}
	path, body := filepath.Join(dir, name+".cmd"), "@echo "+version+"\r\n"
	if name == "bun" {
		path, body = filepath.Join(dir, "bun.exe"), "MZ"
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// The install list says which package manager it chose, and Pi's command
// is that manager's, as a terminal here runs it: on Windows npm, pnpm and
// yarn by their .cmd, since PowerShell's default policy refuses the .ps1
// beside it; a Yarn that is 2 or later, or that doesn't say its version,
// is passed over.
func TestInstallPackageManagerSelection(t *testing.T) {
	win := runtime.GOOS == "windows"
	word := func(name string) string {
		if win && name != "bun" {
			return name + ".cmd"
		}
		return name
	}
	for _, c := range []struct {
		name     string
		programs map[string]string
		manager  string
		command  string
	}{
		{"bun before yarn", map[string]string{"bun": "", "yarn": "1.22.22", "pnpm": "", "npm": ""}, "bun", word("bun") + " add -g "},
		{"classic yarn", map[string]string{"yarn": "1.22.22", "pnpm": "", "npm": ""}, "yarn", word("yarn") + " global add "},
		{"modern yarn", map[string]string{"yarn": "4.1.0", "pnpm": "", "npm": ""}, "pnpm", word("pnpm") + " add -g "},
		{"unknown yarn", map[string]string{"yarn": "unknown", "npm": ""}, "npm", word("npm") + " install -g "},
		{"npm", map[string]string{"npm": ""}, "npm", word("npm") + " install -g "},
		{"no manager", nil, "", word("npm") + " install -g "},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin := t.TempDir()
			t.Setenv("PATH", bin)
			for name, version := range c.programs {
				fakeManager(t, bin, name, version)
			}
			b, err := json.Marshal(Installs())
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Agents         []Install `json:"agents"`
				PackageManager string    `json:"packageManager"`
			}
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatalf("install list must include its package manager: %v", err)
			}
			if got.PackageManager != c.manager {
				t.Fatalf("package manager = %q, want %q", got.PackageManager, c.manager)
			}
			for _, a := range got.Agents {
				if a.ID != "pi" {
					continue
				}
				via := c.manager
				if via == "" {
					via = "npm"
				}
				if len(a.Commands) != 1 || a.Commands[0].Command != c.command+"@earendil-works/pi-coding-agent" || a.Commands[0].Via != via {
					t.Fatalf("Pi install = %+v", a.Commands)
				}
				return
			}
			t.Fatal("missing Pi install command")
		})
	}
}

// A Yarn whose --version fails is passed over like a Yarn 2.
func TestInstallYarnThatFailsPassedOver(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a #! script is no program on Windows")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	testenv.Program(t, filepath.Join(bin, "yarn"), "#!/bin/sh\nexit 1\n")
	testenv.Program(t, filepath.Join(bin, "pnpm"), "#!/bin/sh\n")
	if got := packageManager(); got != "pnpm" {
		t.Fatalf("package manager = %q, want pnpm", got)
	}
}

// Each manager is given the flag its update gives a package that needs its
// install script (withScripts), in the shape the terminal runs it by.
func TestInstallManagersLetScriptsRun(t *testing.T) {
	for _, c := range []struct {
		word, via string
		want      string
	}{
		{"npm", "npm", "npm install -g --allow-scripts=@charmland/crush @charmland/crush"},
		{"npm.cmd", "npm", "npm.cmd install -g --allow-scripts=@charmland/crush @charmland/crush"},
		{"bun", "bun", "bun add -g --trust @charmland/crush"},
		{"pnpm", "pnpm", "pnpm add -g --allow-build=@charmland/crush @charmland/crush"},
		{"pnpm.cmd", "pnpm", "pnpm.cmd add -g --allow-build=@charmland/crush @charmland/crush"},
		{"yarn", "yarn", "yarn global add @charmland/crush"},
		{"yarn.cmd", "yarn", "yarn.cmd global add @charmland/crush"},
	} {
		for _, goos := range []string{"linux", "darwin", "windows"} {
			got := installCommands("crush", goos, c.word)
			if len(got) != 1 || got[0].Command != c.want || got[0].Via != c.via {
				t.Errorf("%s on %s = %+v, want %s: %q", c.word, goos, got, c.via, c.want)
			}
		}
	}
}

// On Windows a package manager found as a .cmd is run by that name, and
// with none found npm's command is npm.cmd, which Node.js's installer
// gives; elsewhere, and for an .exe, it is the manager's name.
func TestPMWord(t *testing.T) {
	for _, c := range []struct {
		name, path, goos, want string
	}{
		{"npm", `C:\Program Files\nodejs\npm.cmd`, "windows", "npm.cmd"},
		{"pnpm", `C:\Users\u\AppData\Roaming\npm\pnpm.CMD`, "windows", "pnpm.cmd"},
		{"pnpm", `C:\Users\u\AppData\Local\pnpm\pnpm.exe`, "windows", "pnpm"},
		{"npm", `C:\Users\u\AppData\Local\mise\shims\npm.exe`, "windows", "npm"},
		{"bun", `C:\Users\u\.bun\bin\bun.exe`, "windows", "bun"},
		{"npm", "", "windows", "npm.cmd"},
		{"", "", "windows", ""},
		{"npm", "/usr/local/bin/npm", "darwin", "npm"},
		{"npm", "", "linux", "npm"},
	} {
		if got := pmWord(c.name, c.path, c.goos); got != c.want {
			t.Errorf("pmWord(%q, %q, %s) = %q, want %q", c.name, c.path, c.goos, got, c.want)
		}
	}
}
