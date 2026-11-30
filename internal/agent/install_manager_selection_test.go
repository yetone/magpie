package agent

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

func TestInstallPackageManagerSelection(t *testing.T) {
	for _, c := range []struct {
		name     string
		programs map[string]string
		manager  string
		command  string
	}{
		{"bun before yarn", map[string]string{"bun": "", "yarn": "1.22.22", "pnpm": "", "npm": ""}, "bun", "bun add -g "},
		{"classic yarn", map[string]string{"yarn": "1.22.22", "pnpm": "", "npm": ""}, "yarn", "yarn global add "},
		{"modern yarn", map[string]string{"yarn": "4.1.0", "pnpm": "", "npm": ""}, "pnpm", "pnpm add -g "},
		{"unknown yarn", map[string]string{"yarn": "unknown", "npm": ""}, "npm", "npm install -g "},
		{"npm", map[string]string{"npm": ""}, "npm", "npm install -g "},
		{"no manager", nil, "", "npm install -g "},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin := t.TempDir()
			t.Setenv("PATH", bin)
			for name, version := range c.programs {
				testenv.Program(t, filepath.Join(bin, name), "#!/bin/sh\nprintf '%s\\n' '"+version+"'\n")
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
				if len(a.Commands) != 1 || a.Commands[0].Command != c.command+"@earendil-works/pi-coding-agent" {
					t.Fatalf("Pi install = %+v", a.Commands)
				}
				return
			}
			t.Fatal("missing Pi install command")
		})
	}
}

func TestInstallManagersLetScriptsRun(t *testing.T) {
	for _, c := range []struct {
		manager string
		want    string
	}{
		{"npm", "npm install -g --allow-scripts=@charmland/crush @charmland/crush"},
		{"bun", "bun add -g --trust @charmland/crush"},
		{"pnpm", "pnpm add -g --allow-build=@charmland/crush @charmland/crush"},
		{"yarn", "yarn global add @charmland/crush"},
	} {
		for _, goos := range []string{"linux", "darwin", "windows"} {
			got := installCommands("crush", goos, c.manager)
			if len(got) != 1 || got[0].Command != c.want || got[0].Via != c.manager {
				t.Errorf("%s on %s = %+v, want %q", c.manager, goos, got, c.want)
			}
		}
	}
}
