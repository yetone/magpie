package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/appdir"
)

// babyjiang7, #7551: each Hermes home reads its own SOUL.md before a
// conversation, and its identity must stay there when sharing instructions
func TestHermesInstructionsKeepSoul(t *testing.T) {
	for _, id := range []string{"hermes", "hermes#coder"} {
		for _, persona := range []string{hermesSeed, "# My identity\nI am a careful coding assistant\n"} {
			name := "seeded"
			if persona != hermesSeed {
				name = "own"
			}
			t.Run(id+"/"+name, func(t *testing.T) {
				h := sandbox(t)
				root := filepath.Join(h, "custom-hermes")
				t.Setenv("HERMES_HOME", root)
				other := filepath.Join(root, "profiles", "coder")
				for _, dir := range []string{root, other} {
					write(t, filepath.Join(dir, "config.yaml"), "model:\n  default: kimi-k3\n")
				}
				holdCLI(t, h, "hermes")
				if id != "hermes" {
					root, other = other, root
				}
				soul := filepath.Join(root, "SOUL.md")
				write(t, soul, persona)
				untouched := "# A different identity\n"
				write(t, filepath.Join(other, "SOUL.md"), untouched)
				shared := "Keep private data out of logs"
				ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{id}}))
				want := persona + "\n" + blockBegin + "\n" + shared + "\n" + blockEnd + "\n"
				if got := read(t, soul); got != want {
					t.Fatalf("SOUL.md = %q, want %q", got, want)
				}
				ok(t)(SaveInstructions(InstructionsChange{}))
				if got := read(t, soul); got != want {
					t.Errorf("an unchanged sync changed SOUL.md: %q", got)
				}
				if _, err := ImportInstructions(id); err == nil || !strings.Contains(err.Error(), "profile") {
					t.Errorf("identity import was not refused as a profile: %v", err)
				}
				if got := read(t, soul); got != want {
					t.Errorf("import changed the identity: %q", got)
				}
				ok(t)(SaveInstructions(InstructionsChange{Agents: []string{}}))
				if got := read(t, soul); got != persona {
					t.Errorf("SOUL.md after switching off = %q, want %q", got, persona)
				}
				if got := read(t, filepath.Join(other, "SOUL.md")); got != untouched {
					t.Errorf("another Hermes home changed: %q", got)
				}
				v, err := ReadInstructions()
				if err != nil || v.Shared != shared {
					t.Errorf("shared instructions contain the identity: %+v, %v", v, err)
				}
			})
		}
	}
}

// The default platform folder and a WSL folder get the same instructions
// without writing into this machine's Hermes home for the WSL target
func TestHermesInstructionsInOwnHome(t *testing.T) {
	h := sandbox(t)
	t.Setenv("HERMES_HOME", "")
	root := appdir.HermesHomeIn(h)
	write(t, filepath.Join(root, "config.yaml"), "{}\n")
	write(t, filepath.Join(root, "SOUL.md"), hermesSeed)
	holdCLI(t, h, "hermes")
	wsl := t.TempDir()
	dir := filepath.Join(wsl, "home", "me", ".hermes")
	write(t, filepath.Join(dir, "config.yaml"), "{}\n")
	write(t, filepath.Join(dir, "SOUL.md"), hermesSeed)
	t.Cleanup(agent.FakeWSL(map[string]string{
		"Ubuntu": "home:/home/me\ndir:.hermes\nbin:hermes\n",
	}, map[string]string{"Ubuntu": wsl}))
	shared := "Use the project conventions"
	ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{"hermes@wsl:Ubuntu"}}))
	if got := read(t, filepath.Join(dir, "SOUL.md")); !strings.Contains(got, shared) {
		t.Errorf("WSL Hermes has no shared instructions: %q", got)
	}
	if got := read(t, filepath.Join(root, "SOUL.md")); got != hermesSeed {
		t.Errorf("WSL instructions reached this machine: %q", got)
	}
	ok(t)(SaveInstructions(InstructionsChange{Agents: []string{"hermes"}}))
	if got := read(t, filepath.Join(root, "SOUL.md")); !strings.Contains(got, shared) {
		t.Errorf("default Hermes has no shared instructions: %q", got)
	}
	if got := read(t, filepath.Join(dir, "SOUL.md")); got != hermesSeed {
		t.Errorf("WSL instructions remain after switching targets: %q", got)
	}
}

// hermesSeed stands for the identity Hermes writes into a missing SOUL.md
// on its first run (hermes_cli/default_soul.py's DEFAULT_SOUL_MD)
const hermesSeed = "You are Hermes Agent, an intelligent AI assistant.\n"

// #7551: Hermes reads a SOUL.md with any text in it instead of its built-in
// identity, and seeds its identity only into a missing one. A SOUL.md
// magpie made, or one that holds only magpie's part, would leave Hermes
// with no identity of its own for good, so magpie waits for Hermes's file
func TestHermesInstructionsNeedAnIdentity(t *testing.T) {
	for _, id := range []string{"hermes", "hermes#coder"} {
		for _, before := range []string{"missing", "", " \n", "only magpie's part"} {
			name := map[string]string{"": "empty", " \n": "blank"}[before]
			if name == "" {
				name = before
			}
			t.Run(id+"/"+name, func(t *testing.T) {
				h := sandbox(t)
				root := filepath.Join(h, "custom-hermes")
				t.Setenv("HERMES_HOME", root)
				home := root
				if id != "hermes" {
					home = filepath.Join(root, "profiles", "coder")
				}
				for _, dir := range []string{root, filepath.Join(root, "profiles", "coder")} {
					write(t, filepath.Join(dir, "config.yaml"), "model:\n  default: kimi-k3\n")
				}
				holdCLI(t, h, "hermes")
				soul := filepath.Join(home, "SOUL.md")
				switch before {
				case "missing":
				case "only magpie's part":
					write(t, soul, blockBegin+"\nan older part\n"+blockEnd+"\n")
				default:
					write(t, soul, before)
				}
				shared := "Keep private data out of logs"
				ok(t)(SaveInstructions(InstructionsChange{Shared: &shared, Agents: []string{id}}))
				ok(t)(Sync())
				if raw, err := os.ReadFile(soul); err == nil && strings.Contains(string(raw), blockBegin) {
					t.Fatalf("magpie's part went into a SOUL.md with no identity: %q", raw)
				} else if before == "missing" && !os.IsNotExist(err) {
					t.Fatalf("magpie made a SOUL.md of its own: %v", err)
				}
				// Hermes starts, and seeds its identity into the file
				write(t, soul, hermesSeed)
				ok(t)(Sync())
				want := hermesSeed + "\n" + blockBegin + "\n" + shared + "\n" + blockEnd + "\n"
				if got := read(t, soul); got != want {
					t.Fatalf("SOUL.md after Hermes seeded it = %q, want %q", got, want)
				}
			})
		}
	}
}
