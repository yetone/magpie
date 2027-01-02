//go:build !windows

package library

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// usersSecret looks like no key by itself: what it is given as says so.
const usersSecret = "s3cr3t-0f-the-users"

// holding is the files under h with the user's secret in them, and which of
// those another account may read.
func holding(t *testing.T, h string) (all, open []string) {
	t.Helper()
	err := filepath.WalkDir(h, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		if !strings.Contains(read(t, p), usersSecret) {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(h, p)
		if all = append(all, rel); fi.Mode().Perm()&0o077 != 0 {
			open = append(open, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return all, open
}

// openAll makes those files anyone's to read, as an older magpie, or the
// agent, left them; not magpie's own, which are in a folder of its user's.
func openAll(t *testing.T, h string, files []string) {
	t.Helper()
	for _, f := range files {
		if strings.HasPrefix(f, ".config/magpie/") {
			continue
		}
		if err := os.Chmod(filepath.Join(h, f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// An agent's config the library writes a secret of the user's into, a
// server's variable, header, address or argument, is the user's alone to
// read, in every format, whether the file was there or not; and one an
// older magpie wrote is made so by a sync that changes nothing in it.
// magpie keeps the library itself so, and every other account of a Mac is
// in the group a new file is open to.
func TestServerSecretFilesAreTheUsersAlone(t *testing.T) {
	for name, s := range map[string]Server{
		"variable": {Name: "s", Transport: "stdio", Command: "npx", Env: map[string]string{"ACCOUNT": usersSecret}},
		"header":   {Name: "s", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"X-Account": usersSecret}},
		"address":  {Name: "s", Transport: "http", URL: "https://example.com/mcp?api_key=" + usersSecret},
		"argument": {Name: "s", Transport: "stdio", Command: "npx", Args: []string{"-y", "s", "--api-key", usersSecret}},
	} {
		t.Run(name, func(t *testing.T) {
			h := sandbox(t)
			s.Agents = ids(Targets())
			// every agent's file is there first, with a server in it that
			// has no secret: as open as the agent, or magpie, made it
			plain := Server{Name: "plain", Transport: "stdio", Command: "npx", Args: []string{"-y", "plain"}, Agents: s.Agents}
			ok(t)(SaveServer("", plain))
			codex := filepath.Join(h, ".codex/config.toml")
			if fi, err := os.Stat(codex); err != nil || fi.Mode().Perm() != 0o644 {
				t.Fatalf("with no secret codex's config is %v %v, want 644", fi, err)
			}
			ok(t)(SaveServer("", s))
			all, open := holding(t, h)
			if len(all) < 10 {
				t.Fatalf("written to %v only", all)
			}
			if len(open) > 0 {
				t.Errorf("open to other accounts: %v", open)
			}
			openAll(t, h, all)
			if _, err := Sync(); err != nil {
				t.Fatal(err)
			}
			if _, open := holding(t, h); len(open) > 0 {
				t.Errorf("still open after a sync: %v", open)
			}
		})
	}
}

// One that isn't there yet is the user's alone from the start, and a server
// without a secret leaves the files' modes be.
func TestServerSecretInANewFile(t *testing.T) {
	h := sandbox(t)
	agents := ids(Targets())
	ok(t)(SaveServer("", Server{Name: "s", Transport: "stdio", Command: "npx", Env: map[string]string{"GITHUB_TOKEN": usersSecret}, Agents: agents}))
	if all, open := holding(t, h); len(all) < 10 || len(open) > 0 {
		t.Errorf("open to other accounts: %v of %v", open, all)
	}
}

// The Library's variables go into Claude Code's settings, Codex's config
// and Pi's extension the same way.
func TestEnvFilesAreTheUsersAlone(t *testing.T) {
	h := sandbox(t)
	write(t, filepath.Join(h, ".pi/agent/settings.json"), "{}\n")
	settings := filepath.Join(h, ".claude/settings.json")
	write(t, settings, `{"model": "opus"}`)
	openAll(t, h, []string{".claude/settings.json"})
	ok(t)(SaveEnv("", EnvVar{Name: "NPM_TOKEN", Value: usersSecret, Agents: []string{"claude", "codex", "pi"}}))
	all, open := holding(t, h)
	for _, want := range []string{".claude/settings.json", ".codex/config.toml", ".pi/agent/extensions/magpie-env.ts"} {
		if !strings.Contains(strings.Join(all, "\n"), want) {
			t.Errorf("%s has no variable: %v", want, all)
		}
	}
	if len(open) > 0 {
		t.Errorf("open to other accounts: %v", open)
	}
	openAll(t, h, all)
	if _, err := Sync(); err != nil {
		t.Fatal(err)
	}
	if _, open := holding(t, h); len(open) > 0 {
		t.Errorf("still open after a sync: %v", open)
	}
}

// Claude Desktop's profile, where a remote server goes on magpie's gateway.
func TestDesktopManagedFileIsTheUsersAlone(t *testing.T) {
	h := sandbox(t)
	pf := desktopOnMagpie(t, h, `{"inferenceProvider": "gateway", "inferenceGatewayBaseUrl": "http://127.0.0.1:3425"}`)
	if err := os.Chmod(pf, 0o644); err != nil {
		t.Fatal(err)
	}
	ok(t)(SaveServer("", Server{Name: "web", Transport: "http", URL: "https://example.com/mcp",
		Headers: map[string]string{"Authorization": "Bearer " + usersSecret}, Agents: []string{"claude-desktop"}}))
	if !strings.Contains(read(t, pf), usersSecret) {
		t.Fatalf("not in the profile:\n%s", read(t, pf))
	}
	if _, open := holding(t, h); len(open) > 0 {
		t.Errorf("open to other accounts: %v", open)
	}
}
