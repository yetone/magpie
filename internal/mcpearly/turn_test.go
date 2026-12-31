//go:build darwin || linux

package mcpearly

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/mcprelay"
	"github.com/yetone/magpie/internal/ownmcp"
)

func TestSameNamesAsTheirPackages(t *testing.T) {
	if !slices.Equal(names[:], mcprelay.Names) {
		t.Errorf("%q, want mcprelay's %q", names, mcprelay.Names)
	}
	if env != ownmcp.Env {
		t.Errorf("%s, want %s", env, ownmcp.Env)
	}
}

func TestOnlyTheRelaysTurn(t *testing.T) {
	for _, n := range mcprelay.Names {
		if !passesOn([]string{"magpie", "mcp", n}) {
			t.Errorf("magpie mcp %s stays", n)
		}
	}
	for _, args := range [][]string{
		nil, {"magpie"}, {"magpie", "mcp"}, {"magpie", "mcp", "image"}, {"magpie", "mcp", "hub"}, {"magpie", "mcp", "--help"},
		{"magpie", "mcp", "vision", "--wsl", "Ubuntu"}, {"magpie", "memory", "mcp"}, {"magpie", "serve"},
	} {
		if passesOn(args) {
			t.Errorf("%q turns", args)
		}
	}
}

func TestStaysMagpie(t *testing.T) {
	// a dir of its own for each: something beside magpie makes it portable
	at := func(t *testing.T, exe string, beside ...string) string {
		dir := t.TempDir()
		exe = filepath.Join(dir, exe)
		for _, p := range append(beside, "") {
			if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755); err != nil {
				t.Fatal(err)
			}
			if p != "" {
				if err := os.WriteFile(filepath.Join(dir, p), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, nil, 0o700); err != nil {
			t.Fatal(err)
		}
		return exe
	}
	const inApp = "Magpie.app/Contents/MacOS/magpie"
	for _, c := range []struct {
		name string
		exe  func(t *testing.T) string
		env  map[string]string
		want bool
	}{
		{"as installed", func(t *testing.T) string { return at(t, "magpie") }, nil, true},
		{"in its app", func(t *testing.T) string { return at(t, inApp, "Magpie.app/Contents/Info.plist") }, nil, true},
		{"folders of the user's", func(t *testing.T) string { return at(t, "magpie") }, map[string]string{"XDG_CONFIG_HOME": "/c"}, true},
		{"turned back", func(t *testing.T) string { return at(t, "magpie") }, map[string]string{ownmcp.Env: "/x/magpie"}, false},
		{"a gateway elsewhere", func(t *testing.T) string { return at(t, "magpie") }, map[string]string{"MAGPIE_GATEWAY": "http://far:1"}, false},
		{"an address given", func(t *testing.T) string { return at(t, "magpie") }, map[string]string{"MAGPIE_ADDR": "127.0.0.1:1"}, false},
		{"no home", func(t *testing.T) string { return at(t, "magpie") }, map[string]string{"HOME": ""}, false},
		{"a home that isn't absolute", func(t *testing.T) string { return at(t, "magpie") }, map[string]string{"HOME": "me"}, false},
		{"a folder that isn't absolute", func(t *testing.T) string { return at(t, "magpie") }, map[string]string{"XDG_STATE_HOME": "s"}, false},
		{"marked portable", func(t *testing.T) string { return at(t, "magpie", appdir.MarkerName) }, nil, false},
		{"its data beside it", func(t *testing.T) string { return at(t, "magpie", appdir.DataName+"/x") }, nil, false},
		{"marked beside its app", func(t *testing.T) string { return at(t, inApp, appdir.MarkerName, "Magpie.app/Contents/Info.plist") }, nil, false},
		{"its app linked to", func(t *testing.T) string {
			exe := at(t, inApp, appdir.MarkerName, "Magpie.app/Contents/Info.plist")
			link := filepath.Join(t.TempDir(), "Magpie.app")
			if err := os.Symlink(filepath.Dir(filepath.Dir(filepath.Dir(exe))), link); err != nil {
				t.Fatal(err)
			}
			return link + "/Contents/MacOS/magpie"
		}, nil, false},
		{"linked to", func(t *testing.T) string {
			exe := at(t, "magpie", appdir.MarkerName)
			link := filepath.Join(t.TempDir(), "magpie")
			if err := os.Symlink(exe, link); err != nil {
				t.Fatal(err)
			}
			return link
		}, nil, false},
		{"linked to by name", func(t *testing.T) string {
			exe := at(t, "real", appdir.MarkerName)
			link := filepath.Join(filepath.Dir(exe), "bin", "magpie")
			if err := os.Mkdir(filepath.Dir(link), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("../real", link); err != nil {
				t.Fatal(err)
			}
			return link
		}, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			getenv := func(k string) string {
				if v, ok := c.env[k]; ok {
					return v
				}
				if k == "HOME" {
					return "/home/me"
				}
				return ""
			}
			if got := plain(c.exe(t), getenv); got != c.want {
				t.Errorf("%v, want %v", got, c.want)
			}
		})
	}
	image := filepath.Join(filepath.Dir(at(t, "Magpie.AppImage", appdir.DataName+"/x")), "Magpie.AppImage")
	getenv := func(k string) string { return map[string]string{"HOME": "/home/me", "APPIMAGE": image}[k] }
	if plain(at(t, "magpie"), getenv) {
		t.Error("an AppImage with its data beside it turns")
	}
}

// Go sets a package up when all it imports is, the first by name of those
// that are ready: one import too many here, and most of magpie is set up
// before it can turn.
func TestTurnsBeforeMagpieIsSetUp(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Skip("no go here:", err)
	}
	var ours []string
	for _, p := range strings.Fields(string(out)) {
		switch {
		case strings.Contains(p, "."):
			ours = append(ours, path.Base(p))
		case p == "path/filepath" || p == "fmt" || p == "net" || p == "regexp" || p == "encoding/json":
			t.Errorf("waits for %s", p)
		}
	}
	if !slices.Equal(ours, []string{"helperexe", "mcpearly"}) {
		t.Errorf("waits for %q", ours)
	}
}
