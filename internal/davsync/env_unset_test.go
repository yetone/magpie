package davsync

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/settings"
)

// A library that holds only environment variables is the user's, not an unset
// part a joining computer's library would be cleared by (#5642). An empty
// Env slice keeps the hash it has had since Collect began writing it
// (11-12): the hashes every sync saved since hold it, and a hash that
// moved on an upgrade would count the library changed on both sides.
func TestLibraryEnvNotUnset(t *testing.T) {
	emptyNil := backup.Bundle{Library: &library.Bundle{MCP: []*library.Server{}, Skills: []*library.CarriedSkill{}}}
	emptySlice := backup.Bundle{Library: &library.Bundle{MCP: []*library.Server{}, Skills: []*library.CarriedSkill{}, Env: &[]*library.EnvVar{}}}
	if !unset(emptyNil, "library") || !unset(emptySlice, "library") {
		t.Fatal("an empty library should be unset")
	}
	j, _ := json.Marshal(emptySlice.Library)
	if hashes(emptySlice)["library"] != sum(j) {
		t.Error("an empty Env slice is hashed otherwise than the library as Collect writes it")
	}

	env := []*library.EnvVar{{Name: "MY_CUSTOM_TOKEN", Value: "keep-me-123", Agents: []string{"claude"}}}
	with := backup.Bundle{Library: &library.Bundle{MCP: []*library.Server{}, Skills: []*library.CarriedSkill{}, Env: &env}}
	if unset(with, "library") {
		t.Error("a library with environment variables was reported unset")
	}
	if hashes(with)["library"] == hashes(emptyNil)["library"] {
		t.Error("environment variables didn't change the library's hash")
	}
}

// A computer with only Library environment variables joining a sync folder
// initialized by an empty computer keeps its variables and uploads them.
func TestSyncEmptyFirstKeepsLibraryEnv(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	lib := true
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true, Library: &lib}
	envNames := func(t *testing.T) []string {
		t.Helper()
		v, err := library.Read(nil)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range v.Env {
			out = append(out, e.Name+"="+e.Value)
		}
		return out
	}

	// Machine A writes an empty library.json first.
	a := newComputer(t)
	a.use(t)
	if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settings.Dir(), "library.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	Configure(cfg)
	if err := Now(ctx); err != nil {
		t.Fatal(err)
	}

	// Machine B has only a Library environment variable and joins the folder.
	b := newComputer(t)
	b.use(t)
	if _, err := library.SaveEnv("", library.EnvVar{Name: "MY_CUSTOM_TOKEN", Value: "keep-me-123", Agents: []string{"claude"}}); err != nil {
		t.Fatal(err)
	}
	Configure(cfg)
	if err := Now(ctx); err != nil {
		t.Fatal(err)
	}
	if got := envNames(t); !slices.Equal(got, []string{"MY_CUSTOM_TOKEN=keep-me-123"}) {
		t.Fatalf("Machine B env after joining empty sync folder = %v, want [MY_CUSTOM_TOKEN=keep-me-123]", got)
	}

	// Machine A syncs again and receives Machine B's variable.
	a.use(t)
	if err := Now(ctx); err != nil {
		t.Fatal(err)
	}
	if got := envNames(t); !slices.Equal(got, []string{"MY_CUSTOM_TOKEN=keep-me-123"}) {
		t.Fatalf("Machine A env after sync = %v, want [MY_CUSTOM_TOKEN=keep-me-123]", got)
	}
}
