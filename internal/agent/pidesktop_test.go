package agent

import (
	"bytes"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// piDesktopSchemaSQL is the tables of pi.sqlite magpie writes, as
// PI-Desktop 0.23.0 made them on its first start.
//
//go:embed testdata/pidesktop/schema.sql
var piDesktopSchemaSQL string

// piDesktopFixtureKey is the machine key of PI-Desktop's own secrets test
// vector: the bytes 0 to 31.
func piDesktopFixtureKey() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(i)
	}
	return k
}

// piDesktopMake makes PI-Desktop's data folder dir as its first start
// does: pi.sqlite in WAL with its tables, and secrets/.machine-key; with a
// provider of the user's own, its key in its file as PI-Desktop wrote it.
func piDesktopMake(t *testing.T, dir string) {
	t.Helper()
	os.MkdirAll(filepath.Join(dir, "secrets"), 0o700)
	if err := os.WriteFile(filepath.Join(dir, "secrets", ".machine-key"), piDesktopFixtureKey(), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "pi.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{`PRAGMA journal_mode = WAL`, piDesktopSchemaSQL,
		`INSERT INTO providers (id, name, vendor_key, type, protocol, api_style, base_url, secret_ref, default_model_id, config_json, created_at, updated_at)
		 VALUES ('5b0c1a6e-0000-4000-8000-000000000001', 'OpenAI', 'openai', 'openai_compatible', 'openai_compatible', 'responses', 'https://api.openai.com/v1', 'secret:provider:openai:api_key', 'gpt-5', '{"models":[{"id":"gpt-5"}]}', 1, 2)`,
		`INSERT INTO secrets_meta VALUES ('secret:provider:openai:api_key', 'provider', '5b0c1a6e-0000-4000-8000-000000000001', 'api_key', 'file_fallback', 2)`,
		`INSERT INTO models (provider_id, model_id, display_name, updated_at) VALUES ('5b0c1a6e-0000-4000-8000-000000000001', 'gpt-5', 'GPT-5', 2)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%.60s: %v", q, err)
		}
	}
	// PI-Desktop's own vector (crates/host-core/src/secrets.rs's format)
	if err := os.WriteFile(filepath.Join(dir, "secrets", "98c9443fcbc5c60d4da31a04e6cf07028f6144cbfbdb0fd7b86f2e19b463280d.bin"),
		[]byte("CwoJCAcGBQQDAgEAU5Z0dF8QGeiN27cNAqFSeAYGwMXktbI1htFNv2eSmf0="), 0o600); err != nil {
		t.Fatal(err)
	}
}

// piDesktopRead is a row of providers as PI-Desktop's list_providers
// reads it.
type piDesktopRead struct {
	Name, VendorKey, Type, Protocol, APIStyle, AuthKind, BaseURL, SecretRef, DefaultModel, Config string
	Enabled                                                                                       int
	Created, Updated                                                                              int64
	Owner                                                                                         sql.NullString
}

func piDesktopRowAt(t *testing.T, dir, id string) (piDesktopRead, bool) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "pi.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var r piDesktopRead
	err = db.QueryRow(`SELECT name, vendor_key, type, protocol, coalesce(api_style, ''), auth_kind, coalesce(base_url, ''), coalesce(secret_ref, ''), coalesce(default_model_id, ''), config_json, enabled, created_at, updated_at, owner_plugin_id FROM providers WHERE id = ?`, id).
		Scan(&r.Name, &r.VendorKey, &r.Type, &r.Protocol, &r.APIStyle, &r.AuthKind, &r.BaseURL, &r.SecretRef, &r.DefaultModel, &r.Config, &r.Enabled, &r.Created, &r.Updated, &r.Owner)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false
	} else if err != nil {
		t.Fatal(err)
	}
	return r, true
}

func piDesktopExec(t *testing.T, dir, q string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "pi.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

func piDesktopCount(t *testing.T, dir, q string, args ...any) int {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "pi.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// magpie's key is kept the way PI-Desktop keeps one: a file named for the
// SHA-256 of its secret ref, base64 of nonce, AES-256-GCM ciphertext and
// tag under the machine key. PI-Desktop's own vector reads back, and what
// magpie writes reads back the same way.
func TestPIDesktopSecretIsPIDesktops(t *testing.T) {
	dir := t.TempDir()
	piDesktopMake(t, dir)
	key := piDesktopFixtureKey()
	if got, err := piDesktopReadSecret(dir, key, "secret:provider:openai:api_key"); err != nil || got != "sk-fixture-value" {
		t.Fatalf("PI-Desktop's own vector: %q %v", got, err)
	}
	if p := piDesktopSecretPath(dir, "secret:provider:openai:api_key"); filepath.Base(p) != "98c9443fcbc5c60d4da31a04e6cf07028f6144cbfbdb0fd7b86f2e19b463280d.bin" {
		t.Fatalf("path %s", p)
	}
	e := &piDesktopTx{dir: dir, key: key}
	if changed, err := piDesktopPutKey(e, "magpie-key"); err != nil || !changed {
		t.Fatalf("put: %v %v", changed, err)
	}
	raw, _ := os.ReadFile(piDesktopSecretPath(dir, piDesktopSecretRef))
	if got, err := piDesktopReadSecret(dir, key, piDesktopSecretRef); err != nil || got != "magpie-key" {
		t.Fatalf("read back: %q %v (%s)", got, err, raw)
	}
	if fi, _ := os.Stat(piDesktopSecretPath(dir, piDesktopSecretRef)); fi.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("mode %v, want the owner's alone", fi.Mode())
	}
	if changed, _ := piDesktopPutKey(e, "magpie-key"); changed {
		t.Error("the same key written again")
	}
	if again, _ := os.ReadFile(piDesktopSecretPath(dir, piDesktopSecretRef)); !bytes.Equal(again, raw) {
		t.Error("the same key's file rewritten")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "secrets", ".magpie-*")); len(left) > 0 {
		t.Errorf("temp files left: %v", left)
	}
}

// PI-Desktop lists the providers of pi.sqlite in its model picker. magpie
// adds its own row "magpie" on the gateway's Chat Completions with the key
// that names PI-Desktop and its models, as PI-Desktop's Settings ›
// Providers would save one; a sync keeps the user's name, on/off and their
// headers on it, and writes nothing when nothing changed; off takes out
// magpie's row, its key and its cached models, and nothing of the user's.
func TestPIDesktopProvider(t *testing.T) {
	home := syncHome(t)
	t.Setenv("PI_DESKTOP_DATA_DIR", "")
	piDesktopOS = "linux"
	t.Cleanup(func() { piDesktopOS = runtime.GOOS })
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash"}}); err != nil {
		t.Fatal(err)
	}
	a := piDesktop(home)
	if !slices.ContainsFunc(All(), func(x *Agent) bool { return x.ID == "pi-desktop" && x.Name == "PI-Desktop" && x.Icon == "pi-desktop" }) {
		t.Fatal("PI-Desktop is not among the agents")
	}
	dir := filepath.Join(home, ".pi-desktop")
	if a.Path != filepath.Join(dir, "pi.sqlite") {
		t.Fatalf("path %s", a.Path)
	}
	if a.Detected() {
		t.Fatal("found with no data folder")
	}
	f := a.Field("provider")
	if err := f.Set(magpieID); !errors.Is(err, errPIDesktopNoDB) {
		t.Fatalf("set before PI-Desktop's first start: %v", err)
	}
	piDesktopMake(t, dir)
	if !a.Detected() {
		t.Fatal("not found with its data folder")
	}
	if f.Get() != "" {
		t.Fatalf("get: %q", f.Get())
	}
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if f.Get() != magpieID {
		t.Fatalf("get after set: %q", f.Get())
	}

	gw := gateway.URL()
	r, ok := piDesktopRowAt(t, dir, piDesktopID)
	if !ok {
		t.Fatal("no row")
	}
	if r.Name != "magpie" || r.VendorKey != "custom" || r.Type != "openai_compatible" || r.Protocol != "openai_compatible" || r.APIStyle != "chat_completions" ||
		r.AuthKind != "api_key_and_base_url" || r.BaseURL != gw+"/v1" || r.Enabled != 1 || r.SecretRef != "secret:provider:magpie:api_key" || r.Owner.Valid || r.Created == 0 {
		t.Fatalf("row %+v", r)
	}
	var cfg struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal([]byte(r.Config), &cfg); err != nil {
		t.Fatalf("config_json PI-Desktop can't read: %v\n%s", err, r.Config)
	}
	var ids []string
	for _, m := range cfg.Models {
		id, _ := m["id"].(string)
		ids = append(ids, id)
		if id == "" || m["contextWindow"] == nil || m["maxTokens"] == nil || len(m["thinkingLevels"].([]any)) == 0 {
			t.Errorf("model %v", m)
		}
		if a, _ := m["alias"].(string); len([]rune(a)) > piDesktopAliasMax {
			t.Errorf("alias over PI-Desktop's %d: %q", piDesktopAliasMax, a)
		}
		if d, _ := m["defaultThinkingLevel"].(string); !slices.Contains(m["thinkingLevels"].([]any), any(d)) {
			t.Errorf("%s's default level %q isn't one it has", id, d)
		}
	}
	if !slices.Contains(ids, "deepseek/pro") || !slices.Contains(ids, "deepseek/flash") || r.DefaultModel != ids[0] {
		t.Fatalf("models %v, default %q", ids, r.DefaultModel)
	}
	key := agentKeyAt("pi-desktop", gw)
	if got, err := piDesktopReadSecret(dir, piDesktopFixtureKey(), r.SecretRef); err != nil || got != key {
		t.Fatalf("key %q %v, want %q", got, err, key)
	}
	if piDesktopCount(t, dir, `SELECT count(*) FROM secrets_meta WHERE secret_ref = ? AND owner_kind = 'provider' AND owner_id = ? AND kind = 'api_key' AND backend = 'file_fallback'`, r.SecretRef, piDesktopID) != 1 {
		t.Fatal("no secrets_meta row for magpie's key")
	}

	// the user renames it, turns it off, sets default_model_id, gives it a
	// header, a limit, and per-model PI-Desktop settings (#10859), and
	// PI-Desktop caches its models
	piDesktopExec(t, dir, `UPDATE providers SET name = 'My magpie', enabled = 0, default_model_id = 'deepseek/flash', config_json = ? WHERE id = 'magpie'`,
		`{"headers":{"User-Agent":"pi-desktop/0.23.0"},"models":[{"id":"old"},{"id":"deepseek/pro","alias":"Custom Pro","contextWindow":500000,"contextWindowSource":"user","maxTokens":64000,"maxTokensSource":"user","thinkingLevels":["low","high","max"],"defaultThinkingLevel":"high","supportsImages":false,"availableForSubagents":true,"supportsDocuments":true,"thinkingProtocol":"anthropic","supportsReasoningEffort":true,"nativeWebSearch":true,"fastModeAllowed":true,"allowEmptyThinkingSignature":true}],"limits":{"rpm":5}}`)
	piDesktopExec(t, dir, `INSERT INTO models (provider_id, model_id, display_name, updated_at) VALUES ('magpie', 'deepseek/pro', 'pro', 3)`)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	r, _ = piDesktopRowAt(t, dir, piDesktopID)
	if r.Name != "My magpie" || r.Enabled != 0 {
		t.Fatalf("the user's name or off went: %+v", r)
	}
	var kept map[string]json.RawMessage
	json.Unmarshal([]byte(r.Config), &kept)
	if r.DefaultModel != "deepseek/flash" {
		t.Fatalf("user default_model_id after sync = %q, want deepseek/flash", r.DefaultModel)
	}
	if string(kept["headers"]) != `{"User-Agent":"pi-desktop/0.23.0"}` || string(kept["limits"]) != `{"rpm":5}` || strings.Contains(string(kept["models"]), `"old"`) {
		t.Fatalf("config after sync: %s", r.Config)
	}
	// #10859: per-model user/PI-Desktop settings on deepseek/pro survive sync
	var syncedModels []map[string]any
	if err := json.Unmarshal(kept["models"], &syncedModels); err != nil {
		t.Fatalf("models json: %v", err)
	}
	var pro map[string]any
	for _, m := range syncedModels {
		if m["id"] == "deepseek/pro" {
			pro = m
			break
		}
	}
	if pro == nil {
		t.Fatalf("deepseek/pro missing after sync: %s", kept["models"])
	}
	if pro["availableForSubagents"] != true || pro["supportsDocuments"] != true || pro["maxTokensSource"] != "user" || pro["contextWindowSource"] != "user" ||
		pro["alias"] != "Custom Pro" || pro["defaultThinkingLevel"] != "high" || pro["supportsImages"] != false ||
		pro["thinkingProtocol"] != "anthropic" || pro["supportsReasoningEffort"] != true || pro["nativeWebSearch"] != true ||
		pro["fastModeAllowed"] != true || pro["allowEmptyThinkingSignature"] != true ||
		pro["contextWindow"] != float64(500000) || pro["maxTokens"] != float64(64000) {
		t.Fatalf("per-model PI-Desktop settings lost on sync: %#v", pro)
	}

	// nothing changed: nothing written, the key's file neither
	secret := piDesktopSecretPath(dir, piDesktopSecretRef)
	before, _ := os.ReadFile(secret)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if again, _ := piDesktopRowAt(t, dir, piDesktopID); again != r {
		t.Fatalf("a sync with nothing to change wrote the row:\n%+v\n%+v", r, again)
	}
	if after, _ := os.ReadFile(secret); !bytes.Equal(before, after) {
		t.Fatal("a sync with nothing to change wrote the key")
	}

	// a new gateway address moves the row and its key
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:3999")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	r, _ = piDesktopRowAt(t, dir, piDesktopID)
	if r.BaseURL != "http://127.0.0.1:3999/v1" || r.Name != "My magpie" {
		t.Fatalf("after the gateway moved: %+v", r)
	}
	if got, _ := piDesktopReadSecret(dir, piDesktopFixtureKey(), r.SecretRef); got != agentKeyAt("pi-desktop", gateway.URL()) {
		t.Fatalf("key after the gateway moved: %q", got)
	}

	if err := f.Set(""); err != nil {
		t.Fatal(err)
	}
	if f.Get() != "" {
		t.Fatal("still connected")
	}
	if _, ok := piDesktopRowAt(t, dir, piDesktopID); ok {
		t.Fatal("magpie's row stayed")
	}
	if _, err := os.Stat(secret); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("magpie's key stayed: %v", err)
	}
	if n := piDesktopCount(t, dir, `SELECT count(*) FROM secrets_meta WHERE secret_ref = ?`, piDesktopSecretRef) + piDesktopCount(t, dir, `SELECT count(*) FROM models WHERE provider_id = 'magpie'`); n != 0 {
		t.Fatalf("%d rows of magpie's stayed", n)
	}
	if u, ok := piDesktopRowAt(t, dir, "5b0c1a6e-0000-4000-8000-000000000001"); !ok || u.Name != "OpenAI" || u.Updated != 2 {
		t.Fatalf("the user's provider: %+v %v", u, ok)
	}
	if piDesktopCount(t, dir, `SELECT count(*) FROM secrets_meta`)+piDesktopCount(t, dir, `SELECT count(*) FROM models`) != 2 {
		t.Fatal("the user's key or models went")
	}
	if got, err := piDesktopReadSecret(dir, piDesktopFixtureKey(), "secret:provider:openai:api_key"); err != nil || got != "sk-fixture-value" {
		t.Fatalf("the user's key: %q %v", got, err)
	}
	if err := f.Set(""); err != nil {
		t.Fatalf("off again: %v", err)
	}
}

// A row "magpie" one of PI-Desktop's plugins declared is the plugin's:
// neither connecting nor disconnecting touches it, and it doesn't read as
// magpie's.
func TestPIDesktopLeavesAPluginsRow(t *testing.T) {
	home := syncHome(t)
	t.Setenv("PI_DESKTOP_DATA_DIR", filepath.Join(home, "pd"))
	dir := filepath.Join(home, "pd")
	piDesktopMake(t, dir)
	piDesktopExec(t, dir, `INSERT INTO providers (id, name, base_url, config_json, created_at, updated_at, owner_plugin_id) VALUES ('magpie', 'Plugin magpie', 'https://p.example/v1', '{}', 1, 1, 'some-plugin')`)
	f := piDesktop(home).Field("provider")
	if f.Get() != "" {
		t.Fatal("a plugin's row read as magpie's")
	}
	if err := f.Set(magpieID); !errors.Is(err, errPIDesktopPlugin) {
		t.Fatalf("set: %v", err)
	}
	if err := f.Set(""); !errors.Is(err, errPIDesktopPlugin) {
		t.Fatalf("unset: %v", err)
	}
	if r, ok := piDesktopRowAt(t, dir, "magpie"); !ok || r.Name != "Plugin magpie" || r.BaseURL != "https://p.example/v1" {
		t.Fatalf("the plugin's row: %+v %v", r, ok)
	}
	if _, err := os.Stat(piDesktopSecretPath(dir, piDesktopSecretRef)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a key written for the plugin's row")
	}
}

// What magpie can't read is unknown, and nothing is written on it: a
// storage-location.json PI-Desktop wouldn't start with, a relative
// $PI_DESKTOP_DATA_DIR, a missing or short machine key, a database
// without the columns magpie writes, and config_json that isn't an object.
func TestPIDesktopUnknownIsLeftAlone(t *testing.T) {
	home := syncHome(t)
	t.Setenv("PI_DESKTOP_DATA_DIR", "")
	piDesktopOS = "linux"
	t.Cleanup(func() { piDesktopOS = runtime.GOOS })
	dir := filepath.Join(home, ".pi-desktop")
	piDesktopMake(t, dir)
	a := piDesktop(home)
	f := a.Field("provider")
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	loc := filepath.Join(home, ".config", "PI-Desktop", "storage-location.json")
	os.MkdirAll(filepath.Dir(loc), 0o755)
	os.WriteFile(loc, []byte(`{"version":1,"roots":`), 0o644)
	if f.Get() != "" || a.Detected() && !macBundle(piDesktopApp) {
		t.Fatal("read through a storage-location.json PI-Desktop can't")
	}
	if err := f.Set(""); err == nil {
		t.Fatal("unset with the folder unknown")
	}
	if _, ok := piDesktopRowAt(t, dir, piDesktopID); !ok {
		t.Fatal("a row taken out of a folder that may not be PI-Desktop's")
	}
	if err := a.Sync(); err != nil {
		t.Fatalf("sync: %v", err)
	}
	os.Remove(loc)

	t.Setenv("PI_DESKTOP_DATA_DIR", "rel")
	if err := f.Set(""); err == nil || f.Get() != "" {
		t.Fatalf("a relative $PI_DESKTOP_DATA_DIR: %v", err)
	}
	t.Setenv("PI_DESKTOP_DATA_DIR", "")

	mk := filepath.Join(dir, "secrets", ".machine-key")
	os.WriteFile(mk, []byte("short"), 0o600)
	if err := f.Set(""); err == nil {
		t.Fatal("unset with a key PI-Desktop doesn't read")
	}
	os.Remove(mk)
	if err := f.Set(""); !errors.Is(err, errPIDesktopNoDB) {
		t.Fatalf("unset with no key: %v", err)
	}
	os.WriteFile(mk, piDesktopFixtureKey(), 0o600)

	piDesktopExec(t, dir, `UPDATE providers SET config_json = '[1]' WHERE id = 'magpie'`)
	if err := f.Set(magpieID); err == nil {
		t.Fatal("wrote over config_json that isn't an object")
	}
	if r, _ := piDesktopRowAt(t, dir, piDesktopID); r.Config != "[1]" {
		t.Fatalf("config_json %s", r.Config)
	}

	piDesktopExec(t, dir, `ALTER TABLE providers DROP COLUMN api_style`)
	if err := f.Set(magpieID); err == nil || !strings.Contains(err.Error(), "laid out") {
		t.Fatalf("a database magpie doesn't know: %v", err)
	}
}

// PI-Desktop's data folder on each system: ~/.pi-desktop, or where its
// storage-location.json in that system's userData moved it.
func TestPIDesktopFolderPerSystem(t *testing.T) {
	home := syncHome(t)
	t.Setenv("PI_DESKTOP_DATA_DIR", "")
	t.Cleanup(func() { piDesktopOS = runtime.GOOS })
	moved := filepath.Join(home, "elsewhere")
	for goos, ud := range map[string]string{
		"darwin":  filepath.Join(home, "Library", "Application Support", "PI-Desktop"),
		"windows": filepath.Join(home, "AppData", "Roaming", "PI-Desktop"),
		"linux":   filepath.Join(home, ".config", "PI-Desktop"),
	} {
		piDesktopOS = goos
		if d, err := piDesktopDir(home); err != nil || d != filepath.Join(home, ".pi-desktop") {
			t.Errorf("%s: %q %v", goos, d, err)
		}
		os.MkdirAll(ud, 0o755)
		b, _ := json.Marshal(map[string]any{"version": 1, "roots": map[string]string{"data": moved, "browser": moved + "-b"}})
		os.WriteFile(filepath.Join(ud, "storage-location.json"), b, 0o644)
		if d, err := piDesktopDir(home); (goos == runtime.GOOS || goos != "windows" && runtime.GOOS != "windows") && (err != nil || d != moved) {
			t.Errorf("%s moved: %q %v", goos, d, err)
		}
		os.RemoveAll(ud)
	}
}

// A running PI-Desktop lists the providers it read at start, so the
// Agents row says to restart it and offers a Restart on macOS: after
// magpie connected it or disconnected it, not after PI-Desktop's own
// writes to pi.sqlite (the user renaming magpie's row in it) or a sync
// that wrote nothing new.
func TestPIDesktopRestart(t *testing.T) {
	home := restartSandbox(t)
	t.Setenv("PI_DESKTOP_DATA_DIR", "")
	piDesktopOS = "linux"
	t.Cleanup(func() { piDesktopOS = runtime.GOOS })
	dir := filepath.Join(home, ".pi-desktop")
	piDesktopMake(t, dir)
	apps := filepath.Join(home, "Applications")
	bundle := macApp(t, apps, "PI-Desktop.app", "net.aiuo.pi-desktop", "PI-Desktop")
	restartOnMac = true
	appFolders = func() []string { return []string{apps} }
	start := time.Now().Add(-time.Hour)
	running = func(pat string) []runningProc {
		var out []runningProc
		for _, cmd := range []string{
			bundle + "/Contents/MacOS/PI-Desktop",
			bundle + "/Contents/Frameworks/PI-Desktop Helper (Renderer).app/Contents/MacOS/PI-Desktop Helper (Renderer) --type=renderer",
			bundle + "/Contents/Resources/bin/pi-desktop-host-core",
		} {
			if regexp.MustCompile(pat).MatchString(cmd) {
				out = append(out, runningProc{time.Since(start), cmd})
			}
		}
		return out
	}
	open := true
	wasRunning := Running
	Running = func(pats ...string) bool {
		for _, p := range pats {
			if open && regexp.MustCompile(p).MatchString(bundle+"/Contents/MacOS/PI-Desktop --user-data-dir=x") {
				return true
			}
		}
		return false
	}
	t.Cleanup(func() { Running = wasRunning })
	for _, helper := range []string{"/Contents/Frameworks/PI-Desktop Helper.app/Contents/MacOS/PI-Desktop Helper --type=gpu-process", "/Contents/Resources/bin/pi-desktop-host-core"} {
		for _, p := range piDesktopProc {
			if regexp.MustCompile(p).MatchString(bundle + helper) {
				t.Fatalf("%s reads as PI-Desktop", helper)
			}
		}
	}

	a := piDesktop(home)
	if a.AppBehind() != nil || a.Notice() != "" {
		t.Fatal("a Restart or notice before magpie changed anything")
	}
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if a.Notice() != noticePIDesktop.String() {
		t.Fatalf("notice: %q", a.Notice())
	}
	open = false
	if a.Notice() != "" {
		t.Fatal("the restart notice with PI-Desktop closed")
	}
	open = true
	wrote := time.Now().Add(-30 * time.Minute)
	for _, f := range []string{a.Path, a.Path + "-wal"} {
		os.Chtimes(f, wrote, wrote)
	}
	if a.AppBehind() == nil {
		t.Fatal("no Restart for PI-Desktop started before magpie wrote its row")
	}

	// restarted, then the user renames magpie's row in PI-Desktop
	start = time.Now().Add(-10 * time.Second)
	piDesktopExec(t, dir, `UPDATE providers SET name = 'Mine', updated_at = updated_at + 1 WHERE id = 'magpie'`)
	if got := a.AppBehind(); got != nil {
		t.Fatalf("PI-Desktop's own write read as magpie's change: behind since %v", got.Since)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := a.AppBehind(); got != nil {
		t.Fatalf("a sync with nothing new read as a change: behind since %v", got.Since)
	}
	// a model magpie adds is one PI-Desktop started without
	if err := provider.Save(provider.Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com/v1", Key: "k", Models: []string{"pro", "flash"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if a.AppBehind() == nil {
		t.Fatal("no Restart after magpie added a model")
	}

	// restarted a minute after that change, then disconnected in magpie
	past := time.Now().Add(-2 * time.Minute)
	for _, f := range []string{a.Path, a.Path + "-wal"} {
		os.Chtimes(f, past, past)
	}
	forget("pi-desktop.started")
	start = time.Now().Add(-time.Minute)
	if a.AppBehind() != nil {
		t.Fatal("a Restart for a PI-Desktop started since")
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if a.AppBehind() == nil {
		t.Fatal("no Restart after magpie took its row out")
	}
	if r := restartApps["pi-desktop"]; r.mac.id != "net.aiuo.pi-desktop" || r.win != nil {
		t.Fatalf("restartable: %+v", r)
	}
}

// billion-context for PI-Desktop (connor_yang on Discord): bili has no
// plugin for it, so magpie's row goes through bili's /bili/ prefix as
// Hermes's provider does. A sync keeps the prefix, a port move brings the
// row to the new port behind the same prefix, and "" puts it on the
// gateway again.
func TestPIDesktopThrough(t *testing.T) {
	t.Setenv("MAGPIE_ADDR", "")
	home := syncHome(t)
	t.Setenv("PI_DESKTOP_DATA_DIR", "")
	piDesktopOS = "linux"
	t.Cleanup(func() { piDesktopOS = runtime.GOOS })
	setPort(t, 3593)
	dir := filepath.Join(home, ".pi-desktop")
	piDesktopMake(t, dir)
	a := piDesktop(home)
	const lane = "http://127.0.0.1:8787/bili/"
	if err := PIDesktopThrough(a, lane); err == nil {
		t.Fatal("through before PI-Desktop is on magpie")
	}
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	gw := gateway.URL() + "/v1"
	if err := PIDesktopThrough(a, lane); err != nil {
		t.Fatal(err)
	}
	if u := PIDesktopURL(a); u != lane+gw {
		t.Fatalf("url %q", u)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if u := PIDesktopURL(a); u != lane+gw {
		t.Fatalf("after a sync: %q", u)
	}
	setPort(t, 3594)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if u, want := PIDesktopURL(a), lane+gateway.URL()+"/v1"; u != want || gateway.URL()+"/v1" == gw {
		t.Fatalf("after the port moved: %q, want %q", u, want)
	}
	if err := PIDesktopThrough(a, ""); err != nil {
		t.Fatal(err)
	}
	if u := PIDesktopURL(a); u != gateway.URL()+"/v1" {
		t.Fatalf("off: %q", u)
	}
	// an address of the user's elsewhere is magpie's again on a sync,
	// as before
	piDesktopExec(t, dir, `UPDATE providers SET base_url = 'https://example.com/v1' WHERE id = ?`, piDesktopID)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if u := PIDesktopURL(a); u != gateway.URL()+"/v1" {
		t.Fatalf("after a sync from elsewhere: %q", u)
	}
	if PIDesktopThrough(piDesktop(home), "") != nil || PIDesktopThrough(&Agent{ID: "pi"}, "") == nil {
		t.Fatal("through takes PI-Desktop alone")
	}
}
