package agent

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// Which of Codex's own models magpie serves on the user's ChatGPT account
// is kept while nothing the catalog is built from changed: Codex's
// options, asked per field of its Drift on every drift poll, built
// Codex's whole catalog each time for these few names. A provider saved
// since is seen at once.
func TestCodexServedKeptWhileCatalogStays(t *testing.T) {
	claims := func(m map[string]any) string {
		b, _ := json.Marshal(m)
		return "h." + base64.RawURLEncoding.EncodeToString(b) + ".s"
	}
	me, _ := json.Marshal(map[string]any{"auth_mode": "chatgpt", "tokens": map[string]any{
		"id_token":      claims(map[string]any{"email": "me@example.com"}),
		"access_token":  claims(map[string]any{"exp": time.Now().Add(time.Hour).Unix()}),
		"refresh_token": "r-1", "account_id": "acct-1"}})
	home, _ := codexHome(t, string(me), "model = \"gpt-5.5\"\n")
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"),
		[]byte(`{"models":[{"slug":"gpt-5.5","display_name":"GPT-5.5","priority":1},
			{"slug":"gpt-5.4","display_name":"GPT-5.4","priority":2}]}`), 0o644)
	var models []string
	for i := range 300 {
		models = append(models, fmt.Sprintf("m-%d", i))
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: models}); err != nil {
		t.Fatal(err)
	}
	// written long enough ago that its time tells a later write apart
	old := time.Now().Add(-time.Hour)
	os.Chtimes(provider.Path(), old, old)

	served := func(model string) bool {
		return codexInMagpie([]Option{{Value: model}})[0].Served
	}
	if !served("gpt-5.5") {
		t.Fatalf("gpt-5.5 on the user's account not marked served: %v", codexServedModels())
	}
	if served("m-1") {
		t.Fatal("a relay's model marked as served on the account")
	}
	if a, b := servedOnCodex.shared("", codexServedModels), servedOnCodex.shared("", codexServedModels); len(a) == 0 || &a[0] != &b[0] {
		t.Fatal("the set magpie serves on Codex was found again while the catalog stayed")
	}
	// Every look takes StampNow, whose environSum copies os.Environ, and
	// on Unix that copy holds every slot a t.Setenv of the package's
	// earlier tests left: ~8,800 on CI, 140 KB a look, which a found set
	// was bounded against (#10243, as #5435 and #7032). Compacted, the
	// look is the call's own few KB.
	testenv.CompactEnv(t)
	bytesPer := func(f func()) uint64 {
		f()
		return leastBytes(20, f)
	}
	built := bytesPer(func() { codexServedModels() })
	kept := bytesPer(func() { served("gpt-5.5") })
	if kept*20 > built {
		t.Fatalf("a set already found took %d bytes, finding it %d", kept, built)
	}

	// the account's models picked since are seen at once
	if err := provider.Save(provider.Provider{ID: "codex", Models: []string{"gpt-5.4"}}); err != nil {
		t.Fatal(err)
	}
	if served("gpt-5.5") || !served("gpt-5.4") {
		t.Fatalf("the account's picks since not followed: %v", codexServedModels())
	}
}
