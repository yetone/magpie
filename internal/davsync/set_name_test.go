package davsync

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// gandli on X: "同步失败：bringing in the library: the library: set name
// \"deepseek v3\": use letters, digits, - and _ only". One computer's
// library has an instruction set kept as "deepseek v3", which it reads
// and writes; the other's sync refused the whole library over it. It
// comes in now, its text with it and still the set the agents read.
func TestSyncSetNamedWithASpace(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true, Agents: true}
	now := func(t *testing.T) {
		t.Helper()
		if err := Now(ctx); err != nil {
			t.Fatal(err)
		}
		if v := Status(); v.Error != "" {
			t.Fatalf("sync: %s", v.Error)
		}
	}
	a, b := newComputer(t), newComputer(t)
	a.use(t)
	// the library as the reporter's other computer keeps it
	dir := library.Dir()
	if err := os.MkdirAll(filepath.Join(dir, "instruction-sets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "instruction-sets", "deepseek v3.md"), []byte("Use DeepSeek V3.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := `{"instructions":{"agents":["claude"],"sets":[{"id":"deepseek v3","name":"deepseek v3"}],"active":"deepseek v3"}}`
	if err := os.WriteFile(filepath.Join(filepath.Dir(dir), "library.json"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	if v, err := library.ReadInstructions(); err != nil || v.Shared != "Use DeepSeek V3." {
		t.Fatalf("a doesn't read its own set: %v", err)
	}
	Configure(cfg)
	now(t)

	b.use(t)
	Configure(cfg)
	now(t)
	v, err := library.ReadInstructions()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range v.Sets {
		if s.ID == "deepseek v3" {
			found = true
			if s.Name != "deepseek v3" || s.Text != "Use DeepSeek V3." || !s.Active {
				t.Errorf("b's deepseek v3: %+v", s)
			}
		}
	}
	if !found {
		t.Errorf("b has no deepseek v3: %+v", v.Sets)
	}
	if !strings.Contains(v.Shared, "Use DeepSeek V3.") {
		t.Errorf("b's agents read %q", v.Shared)
	}
	// nothing to push back, and a's next sync takes nothing new
	puts := fake.puts
	now(t)
	if fake.puts != puts {
		t.Errorf("b pushed back the library it brought in (%d puts)", fake.puts-puts)
	}
	a.use(t)
	Configure(cfg)
	now(t)
}
