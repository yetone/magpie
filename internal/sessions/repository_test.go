package sessions

import (
	"database/sql"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func forgetRepositories() {
	repositories.Lock()
	defer repositories.Unlock()
	repositories.at = time.Time{}
}

// The remotes Codex and Grok wrote beside a session are its folder's, the
// latest thread's word taken; nothing of a user, a password or a path in
// one is.
func TestRepositories(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex"))
	t.Setenv("CODEX_SQLITE_HOME", "")
	t.Setenv("GROK_HOME", filepath.Join(home, "grok"))
	os.MkdirAll(CodexDir(), 0o755)
	p := filepath.Join(CodexDir(), "state_5.sqlite")
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	run(`CREATE TABLE threads (id TEXT PRIMARY KEY, cwd TEXT NOT NULL, git_origin_url TEXT)`)
	run(`INSERT INTO threads VALUES ('1', '/a', 'git@github.com:old/name.git'), ('2', '/a', 'https://user:ghp_secret@github.com/o/r.git'), ('3', '/b', NULL), ('4', '/c', '/Users/someone/repos/c.git'), ('5', '/d', '')`)
	summary := func(id, body string) {
		t.Helper()
		f := filepath.Join(GrokDir(), "sessions", "x", id, "summary.json")
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	summary("1", `{"info":{"id":"1","cwd":"/g"},"git_remotes":["https://tok@gitlab.com/g/s/r.git"]}`)
	summary("2", `{"info":{"id":"2","cwd":"/two"},"git_remotes":["https://gitlab.com/a/r.git","https://gitlab.com/b/r.git"]}`)
	summary("3", `{"info":{"id":"3","cwd":"/none"}}`)
	summary("4", `not json`)

	forgetRepositories()
	want := map[string]string{"/a": "github.com/o/r", "/g": "gitlab.com/g/s/r"}
	if got := Repositories(); !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// kept for a minute, then what was written since is read
	run(`INSERT INTO threads VALUES ('6', '/e', 'ssh://git@example.com:2222/o/e.git')`)
	if got := Repositories(); !maps.Equal(got, want) {
		t.Fatalf("read again at once: %v", got)
	}
	forgetRepositories()
	if got := Repositories(); got["/e"] != "example.com/o/e" {
		t.Fatalf("a thread since: %v", got)
	}
}

// A Codex that wrote no remote says nothing, and is no error.
func TestRepositoriesOfAnOlderCodex(t *testing.T) {
	home := t.TempDir()
	p := codexStateDB(t, home, "1", "openai")
	if got, err := codexThreadRepositories(p); err != nil || len(got) != 0 {
		t.Fatalf("%v, %v", got, err)
	}
	if err := os.WriteFile(p, []byte("not a database, whatever it is called"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := codexThreadRepositories(p); err == nil {
		t.Fatalf("a file that can't be read is said to hold %v", got)
	}
}

// EachFolder gives the folder the Sessions list gives, by every id the
// gateway can have a session by, and reads no file older than asked.
func TestEachFolder(t *testing.T) {
	setupAgents(t)
	read := func(since time.Time, agents map[string]bool) map[string]string {
		got := map[string]string{}
		EachFolder(since, agents, func(agent, id, folder string) { got[agent+"|"+id] = folder })
		return got
	}
	if got := read(time.Now().Add(time.Hour), map[string]bool{"omp": true, "claude": true}); len(got) != 0 {
		t.Fatalf("files older than asked were read: %v", got)
	}
	agents := map[string]bool{}
	want := map[string]string{}
	for _, s := range List(0) {
		if s.Cwd == "" || s.App != "" {
			continue
		}
		agents[s.Agent] = true
		for _, k := range GatewayKeys(s) {
			want[k] = s.Cwd
		}
	}
	if len(agents) < 5 {
		t.Fatalf("the sandbox has sessions of %v only", agents)
	}
	got := read(time.Time{}, agents)
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: folder %q, the list says %q", k, got[k], w)
		}
	}
	if got := read(time.Time{}, map[string]bool{"omp": true}); len(got) == 0 || got["omp|"+ompMain] == "" {
		t.Fatalf("omp's alone: %v", got)
	}
	for k := range read(time.Time{}, map[string]bool{"omp": true}) {
		if k[:4] != "omp|" {
			t.Fatalf("omp was asked for, not %s", k)
		}
	}
	// an app whose calls are made under its own name, its sessions in the
	// files of the agent it runs
	for app, in := range map[string]string{"claude-desktop": "claude", "cindy": "codex"} {
		theirs, named := read(time.Time{}, map[string]bool{in: true}), read(time.Time{}, map[string]bool{app: true})
		if len(theirs) == 0 {
			t.Fatalf("the sandbox has no sessions of %s", in)
		}
		for k, w := range theirs {
			if as := app + strings.TrimPrefix(k, in); named[as] != w {
				t.Errorf("%s: folder %q, %s has %q", as, named[as], k, w)
			}
		}
	}
}

// What Codex writes in the tick of the read before, over a page in place,
// leaves its database's time and size as they were: it is read again all
// the same, by both that keep what they read of it.
func TestCodexStateReadAgainWhenJustWritten(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CODEX_SQLITE_HOME", "")
	t.Setenv("GROK_HOME", filepath.Join(t.TempDir(), "grok"))
	p := filepath.Join(home, "state_5.sqlite")
	wrote := time.Now().Add(-time.Hour).Truncate(time.Second)
	run := func(q string) {
		t.Helper()
		db, err := sql.Open("sqlite", p)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, wrote, wrote); err != nil {
			t.Fatal(err)
		}
	}
	run(`CREATE TABLE threads (id TEXT PRIMARY KEY, cwd TEXT NOT NULL, git_origin_url TEXT, history_mode TEXT, model_provider TEXT)`)
	run(`INSERT INTO threads VALUES ('1', '/a', 'https://github.com/o/r1.git', 'paginated', 'one')`)
	t.Cleanup(func() { stampNow = time.Now; forgetPaged() })
	forgetPaged()
	says := func(repo, prov string) {
		t.Helper()
		forgetRepositories()
		if got := Repositories()["/a"]; got != "github.com/o/"+repo {
			t.Errorf("the folder's repository is %q, want %s", got, repo)
		}
		if got := codexPagedProviders(home)["1"]; got != prov {
			t.Errorf("the thread's provider is %q, want %s", got, prov)
		}
	}

	stampNow = func() time.Time { return wrote.Add(time.Second) }
	says("r1", "one")
	size := func() int64 {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return fi.Size()
	}
	before := size()
	run(`UPDATE threads SET git_origin_url = 'https://github.com/o/r2.git', model_provider = 'two'`)
	if size() != before {
		t.Fatal("the write shows in the size: this tests nothing")
	}
	stampNow = func() time.Time { return wrote.Add(time.Minute) }
	says("r2", "two")

	// read once it had settled, it is kept until it changes
	run(`UPDATE threads SET git_origin_url = 'https://github.com/o/r3.git', model_provider = 'six'`)
	says("r2", "two")
}
