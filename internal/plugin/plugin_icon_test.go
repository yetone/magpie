package plugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Lemon on Discord: can a plugin give its provider its own icon, and say
// what its API key is asked as? The auth hook's icon, else package.json's
// magpie.icon, is passed on when it is an https URL or a data:image URI;
// an "api" method's placeholder is its key's hint, and its label the
// key's title unless that only says "API key".
func TestPluginOwnIconAndKeyHint(t *testing.T) {
	sandbox(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("testdata/ownicon")
	if _, err := Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	ps, err := Providers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Provider{}
	for _, p := range ps {
		by[p.ID] = p
	}
	lemon, lime := by["lemon"], by["lime"]
	if !strings.HasPrefix(lemon.Icon, "data:image/svg+xml;base64,") {
		t.Errorf("lemon's icon = %.60q", lemon.Icon)
	}
	if lime.Icon != "https://ownicon.example/icon.png" {
		t.Errorf("lime's icon = %q, want package.json's", lime.Icon)
	}
	// how many requests each account takes at once (Discord, Lemon): the
	// auth hook's, else package.json's when the hook's isn't a whole number
	if lemon.MaxConcurrency != 3 || lime.MaxConcurrency != 5 {
		t.Errorf("maxConcurrency = %d, %d, want 3, 5", lemon.MaxConcurrency, lime.MaxConcurrency)
	}
	// how many of its accounts take requests at once (01huadalang on
	// Discord: ZCode bans an address three accounts are used from at once):
	// read the same way
	if lemon.MaxAccounts != 4 || lime.MaxAccounts != 2 {
		t.Errorf("maxAccounts = %d, %d, want 4, 2", lemon.MaxAccounts, lime.MaxAccounts)
	}
	// the page its keys are made on (keysUrl): the auth hook's, trimmed;
	// else the config hook's, http taken too; a page dressed as another's
	// (vendor@elsewhere) or a script's is refused
	if lemon.KeysURL != "https://lemon.example/keys?from=magpie" {
		t.Errorf("lemon's keysUrl = %q, want the auth hook's", lemon.KeysURL)
	}
	if lime.KeysURL != "http://lime.example/keys" {
		t.Errorf("lime's keysUrl = %q, want the config's in place of the auth hook's user@host one", lime.KeysURL)
	}
	if k := by["lychee"].KeysURL; k != "" {
		t.Errorf("lychee's keysUrl = %q, want none for javascript:", k)
	}
	if len(lemon.Methods) != 2 || !reflect.DeepEqual(lemon.Methods[0], Method{Type: "api", Label: "Lemon API key (from lemon.example/keys)", Placeholder: "sk-lemon-…"}) || lemon.Methods[1].Placeholder != "" {
		t.Fatalf("lemon's methods = %+v", lemon.Methods)
	}
	if len(lime.Methods) != 1 || lime.Methods[0].Placeholder != "" {
		t.Fatalf("lime's methods = %+v", lime.Methods)
	}
	if got := lemon.Methods[0].KeyTitle("Lemon"); got != "Lemon API key (from lemon.example/keys)" {
		t.Errorf("lemon's key title = %q", got)
	}
	if got := lime.Methods[0].KeyTitle("Lime"); got != "Lime API key" {
		t.Errorf("lime's key title = %q", got)
	}
	if got := (Method{Type: "api"}).KeyTitle("Lime"); got != "Lime API key" {
		t.Errorf("no label's key title = %q", got)
	}
	// kept for when magpie has only just started
	for _, p := range Cached() {
		if p.ID == "lemon" && (p.Icon != lemon.Icon || p.KeysURL != lemon.KeysURL) {
			t.Errorf("cached icon, keysUrl = %.60q, %q", p.Icon, p.KeysURL)
		}
	}
}

func TestInstalledIconFromAPathUsesTheEntrysPackage(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "index.js")
	if err := os.WriteFile(entry, []byte("export default async () => ({})\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	icon := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("small fixture"))
	pkg, err := json.Marshal(map[string]any{"magpie": map[string]string{"icon": icon}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), pkg, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := InstalledIcon(entry); got != icon {
		t.Fatalf("InstalledIcon of a path to an entry file = %q, want its package's %q", got, icon)
	}
}
