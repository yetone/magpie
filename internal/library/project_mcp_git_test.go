package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

const aKey = "k7Qm2-vR9x-L4pT8w"

// keyed saves the library server "keyed", whose environment has the key as v
// says it, and gives it to claude in the project: into its .mcp.json.
func keyed(t *testing.T, proj, v string) *Result {
	t.Helper()
	s := Server{Name: "keyed", Transport: "stdio", Command: "npx", Args: []string{"-y", "keyed-mcp"}, Env: map[string]string{"KEYED_API_KEY": v}}
	old := ""
	if l := loadT(t); l.server("keyed") != nil {
		old = "keyed"
	}
	_, err := SaveServer(old, s)
	noErr(t, err)
	r, err := ProjectServer(proj, "keyed", []string{"claude"})
	noErr(t, err)
	return r
}

// projectSaid is what the project's page says of what after r.
func projectSaid(t *testing.T, r *Result, what string) string {
	t.Helper()
	v, err := Read(r.Problems)
	noErr(t, err)
	return v.Projects[0].Problems[what]
}

// A key of a library server's isn't written into a file of the project that
// is committed with it, or would be: it would be published with the project.
func TestProjectKeyStaysOutOfGit(t *testing.T) {
	const file = ".mcp.json"
	for _, c := range []struct {
		name  string
		setUp func(t *testing.T, proj string, git func(...string))
		value string
		wrote bool
	}{
		{name: "tracked", value: aKey, setUp: func(t *testing.T, proj string, git func(...string)) { git("add", file) }},
		{name: "not added yet", value: aKey},
		{name: "tracked, a variable", value: "${KEYED_API_KEY}", wrote: true, setUp: func(t *testing.T, proj string, git func(...string)) { git("add", file) }},
		{name: "ignored", value: aKey, wrote: true, setUp: func(t *testing.T, proj string, git func(...string)) {
			write(t, filepath.Join(proj, ".gitignore"), "node_modules/\n.mcp.json\n")
		}},
		{name: "ignored, and tracked before that", value: aKey, setUp: func(t *testing.T, proj string, git func(...string)) {
			git("add", file)
			write(t, filepath.Join(proj, ".gitignore"), "node_modules/\n.mcp.json\n")
		}},
		{name: "magpie's own file", value: aKey, wrote: true, setUp: func(t *testing.T, proj string, git func(...string)) {
			noErr(t, os.Remove(filepath.Join(proj, file)))
		}},
		{name: "tracked, and deleted here", value: aKey, setUp: func(t *testing.T, proj string, git func(...string)) {
			git("add", file)
			noErr(t, os.Remove(filepath.Join(proj, file)))
		}},
		{name: "magpie's own, which .gitignore lets in", value: aKey, setUp: func(t *testing.T, proj string, git func(...string)) {
			noErr(t, os.Remove(filepath.Join(proj, file)))
			write(t, filepath.Join(proj, ".gitignore"), "/.*\n!.mcp.json\n")
		}},
		{name: "outside git", value: aKey, wrote: true, setUp: func(t *testing.T, proj string, git func(...string)) {
			noErr(t, os.RemoveAll(filepath.Join(proj, ".git")))
		}},
		{name: "git isn't installed", value: aKey, setUp: func(t *testing.T, proj string, git func(...string)) {
			gitPath = func() string { return "" } // realRepo puts it back
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, proj := mcpProject(t)
			git := realRepo(t, proj)
			if c.setUp != nil {
				c.setUp(t, proj, git)
			}
			r := keyed(t, proj, c.value)
			b, _ := os.ReadFile(filepath.Join(proj, file))
			said := projectSaid(t, r, "mcp:keyed")
			if c.wrote {
				if !strings.Contains(string(b), c.value) || said != "" {
					t.Fatalf("not written (%q):\n%s", said, b)
				}
				if c.value == aKey { // and no other account reads it there
					testenv.OnlyMine(t, filepath.Join(proj, file))
				}
				return
			}
			if strings.Contains(string(b), aKey) || strings.Contains(string(b), "keyed") {
				t.Errorf("the key went into a file the project's git keeps:\n%s", b)
			}
			if !strings.Contains(said, file) || !strings.Contains(said, "variable") || strings.Contains(said, aKey) {
				t.Errorf("said %q", said)
			}
			// said as not done to whoever asked for it, not in passing
			if len(Failed(r.Problems)) != 1 {
				t.Errorf("the change answered %+v", r.Problems)
			}
			// the next one, without a key, is written beside it
			_, err := ProjectServer(proj, "fs", []string{"claude"})
			noErr(t, err)
			if servers(t, filepath.Join(proj, file), "mcpServers")["fs"] == nil {
				t.Error("a server without a key wasn't written either")
			}
		})
	}
}

// magpie's own file stays out of git once a key is in it.
func TestProjectKeyFileIsExcluded(t *testing.T) {
	_, proj := mcpProject(t)
	git := realRepo(t, proj)
	noErr(t, os.Remove(filepath.Join(proj, ".mcp.json")))
	keyed(t, proj, aKey)
	git("add", "-A")
	if b := read(t, filepath.Join(proj, ".git", "index")); strings.Contains(b, ".mcp.json") {
		t.Error("git add -A took the file with the key in")
	}
	if !strings.Contains(read(t, filepath.Join(proj, ".mcp.json")), aKey) {
		t.Error("the key wasn't written")
	}
	// added by hand, a new key isn't written into it, the old one stays
	git("add", "-f", ".mcp.json")
	keyed(t, proj, "another-"+aKey)
	if b := read(t, filepath.Join(proj, ".mcp.json")); strings.Contains(b, "another-") || !strings.Contains(b, aKey) {
		t.Errorf("a new key went into a tracked file, or the old one is gone:\n%s", b)
	}
}

// A key the project's file has already, from an older magpie or put there by
// the user, stays, and what else changes about its server is written.
func TestProjectKeyThereAlreadyStays(t *testing.T) {
	_, proj := mcpProject(t)
	git := realRepo(t, proj)
	mcp := filepath.Join(proj, ".mcp.json")
	write(t, filepath.Join(proj, ".gitignore"), ".mcp.json\n")
	keyed(t, proj, aKey) // while the file was ignored
	write(t, filepath.Join(proj, ".gitignore"), "node_modules/\n")
	git("add", ".mcp.json")
	s := *loadT(t).server("keyed")
	s.Args = []string{"-y", "keyed-mcp@2"}
	r := ok(t)(SaveServer("keyed", s))
	if b := read(t, mcp); !strings.Contains(b, "keyed-mcp@2") || !strings.Contains(b, aKey) {
		t.Errorf("the server wasn't brought up to date:\n%s", b)
	}
	if said := projectSaid(t, r, "mcp:keyed"); said != "" {
		t.Errorf("said %q", said)
	}
	// taken from the project, it goes as any other
	ok(t)(ProjectServer(proj, "keyed", nil))
	if b := read(t, mcp); strings.Contains(b, "keyed") || !strings.Contains(b, "team-mcp") {
		t.Errorf("not taken out:\n%s", b)
	}
}

// A link in the project leads the write to another of its files: that one is
// what its git keeps.
func TestProjectKeyFollowsALink(t *testing.T) {
	_, proj := mcpProject(t)
	git := realRepo(t, proj)
	noErr(t, os.Rename(filepath.Join(proj, ".mcp.json"), filepath.Join(proj, "shared.json")))
	symlink(t, "shared.json", filepath.Join(proj, ".mcp.json"))
	write(t, filepath.Join(proj, ".gitignore"), "node_modules/\n.mcp.json\n")
	git("add", "shared.json")
	keyed(t, proj, aKey)
	if b := read(t, filepath.Join(proj, "shared.json")); strings.Contains(b, aKey) {
		t.Errorf("the key went into the tracked file the link names:\n%s", b)
	}
}

// What of a server is a key in plain text, and what only looks like one.
func TestPlainKeys(t *testing.T) {
	env := func(k, v string) *Server { return &Server{Env: map[string]string{k: v}} }
	head := func(k, v string) *Server { return &Server{Headers: map[string]string{k: v}} }
	args := func(a ...string) *Server { return &Server{Command: "npx", Args: a} }
	for name, s := range map[string]*Server{
		"env":                    env("LINEAR_API_KEY", aKey),
		"env, only KEY":          env("OPENAI_KEY", aKey),
		"env, a password":        env("DB_PASSWORD", "hunter2"),
		"env, digits only":       env("DB_PASSWORD", "20261231"),
		"env, by its value":      env("GITHUB_PAT", "ghp_"+strings.Repeat("a1B2", 9)),
		"env, a database":        env("DATABASE_URL", "postgres://app:"+aKey+"@db.example/x"),
		"env, beside a variable": env("AUTH_TOKEN", "${USER}:"+aKey),
		"bearer":                 head("Authorization", "Bearer "+aKey),
		"token scheme":           head("Authorization", "Token "+aKey),
		"header":                 head("X-Api-Key", aKey),
		"query":                  {URL: "https://mcp.example/mcp?api_key=" + aKey},
		"path":                   {URL: "https://mcp.example/s/" + strings.Repeat("Ab3d", 12) + "/mcp"},
		"option":                 args("-y", "x", "--api-key", aKey),
		"option=":                args("--token="+aKey, "x"),
		"docker -e":              args("run", "-e", "API_KEY="+aKey, "img"),
		"mcp-remote --header":    args("mcp-remote", "https://x.example", "--header", "X-Api-Key: "+aKey),
		"mcp-remote bearer":      args("mcp-remote", "https://x.example", "--header", "Authorization:Bearer "+aKey),
		"an address argument":    args("server-postgres", "postgresql://app:"+aKey+"@db.example/x"),
	} {
		if len(plainKeys(s)) == 0 {
			t.Errorf("%s: %+v holds a key", name, *s)
		} else if !newKeys(s, nil) || !newKeys(s, map[string]any{"env": map[string]any{"A": "b"}}) {
			t.Errorf("%s: not new to an entry without it", name)
		}
	}
	for name, s := range map[string]*Server{
		"variable":          env("LINEAR_API_KEY", "${LINEAR_API_KEY}"),
		"cursor's":          env("LINEAR_API_KEY", "${env:LINEAR_API_KEY}"),
		"opencode's":        env("LINEAR_API_KEY", "{env:LINEAR_API_KEY}"),
		"bearer variable":   head("Authorization", "Bearer ${LINEAR_API_KEY}"),
		"scheme variable":   head("Authorization", "Token token=${LINEAR_API_KEY}"),
		"header variable":   args("--header", "Authorization: Bearer ${LINEAR_API_KEY}"),
		"query variable":    {URL: "https://mcp.example/mcp?api_key=${KEY}"},
		"magpie's own":      head("Authorization", "Bearer magpie"),
		"number":            env("MAX_TOKEN", "4096"),
		"switch":            env("USE_TOKEN", "true"),
		"word":              env("MCP_AUTH", "none"),
		"kind":              env("AUTH_TYPE", "client_credentials"),
		"file":              env("GOOGLE_APPLICATION_CREDENTIALS", "/srv/x/service-account.json"),
		"home file":         env("SSH_KEY", "~/.ssh/id_ed25519"),
		"windows file":      env("SSH_KEY", `C:\Users\me\.ssh\id_ed25519`),
		"file in variable":  env("SSH_KEY", "${HOME}/.ssh/id_ed25519"),
		"file option":       args("--key-file", "/etc/tls/server-one.pem"),
		"address":           env("TOKEN_URL", "https://auth.example/oauth/token"),
		"plain address":     {URL: "https://mcp.example.com/v1/projects/0b9f1c4e-3b1a-4b67-9d4e-6c1d2f3a4b5c/mcp"},
		"package":           args("-y", "@modelcontextprotocol/server-filesystem@2026.10.1", "/Users/me/work"),
		"a windows path":    args(`C:\work\server-one-two-three.js`),
		"plain environment": env("NODE_ENV", "production"),
		"a text":            env("DESCRIPTION", "Basic authentication server for our team"),
		"nothing":           {Name: "x"},
	} {
		if k := plainKeys(s); len(k) != 0 {
			t.Errorf("%s: %+v holds no key, found %q", name, *s, k)
		}
	}
	s := env("LINEAR_API_KEY", aKey)
	for _, old := range []map[string]any{
		{"env": map[string]any{"LINEAR_API_KEY": aKey}},
		{"environment": map[string]string{"OLD_NAME": aKey}},
		{"command": []any{"docker", "-e", "LINEAR_API_KEY=" + aKey}},
		{"args": []string{"--api-key=" + aKey}},
	} {
		if newKeys(s, old) {
			t.Errorf("%v has the key already", old)
		}
	}
}

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
