package plugin

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPrivacyRulesWithWindowAndHooks(t *testing.T) {
	for _, variant := range []struct {
		name, exports, hooks string
		host, service        bool
	}{
		{"page and panel", `null`, `""`, false, false},
		{"hooks", `null`, `"hooks.ts"`, true, false},
		{"module", `"./host.js"`, `""`, true, true},
		{"non-null exports", `""`, `"hooks.ts"`, true, true},
	} {
		t.Run(variant.name, func(t *testing.T) {
			dir := t.TempDir()
			manifest := `{"main":"   ","exports":` + variant.exports + `,"magpie":{
				"page":{"file":"page.html","service":{"port":3478}},
				"panels":[{"slot":"usage","file":"page.html"}],"hooks":` + variant.hooks + `,
				"privacyRules":{"command":"detect","categories":[{"id":"code","label":"CODE"}]}}}`
			for name, body := range map[string]string{"package.json": manifest, "page.html": "<p>Rules</p>"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			window, _ := Window(dir)
			if window == nil || window.Page == nil || len(window.Panels) != 1 || (window.Page.Service != nil) != variant.service {
				t.Fatalf("unexpected window or service for %s: %+v", variant.name, window)
			}
			if got := InMagpieOnly(dir); got == variant.host {
				t.Fatalf("InMagpieOnly = %v; host needed = %v", got, variant.host)
			}
		})
	}
}

func TestPrivacyFreshReadRejectsHeldPath(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"magpie":{"privacyRules":{"command":"detect","categories":[{"id":"code","label":"CODE"}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if info, err := ReadPrivacyInfoFresh(dir); err != nil || !info.DeclaredRules {
		t.Fatalf("initial rules: %+v, %v", info, err)
	}
	release := make(chan struct{})
	done := make(chan struct{})
	defer func() {
		close(release)
		select {
		case <-done:
		case <-time.After(time.Minute):
			t.Error("held read did not finish")
		}
	}()
	if _, err := OnPath(dir, "held", func() (string, error) {
		defer close(done)
		<-release
		return "", nil
	}); !errors.Is(err, ErrPathHeld) {
		t.Fatalf("holding the path: %v", err)
	}
	if info, err := ReadPrivacyInfoFresh(dir); !errors.Is(err, ErrPathHeld) || info.DeclaredRules {
		t.Fatalf("a held path returned a stale manifest: %+v, %v", info, err)
	}
}

// A plugin that only declares magpie.privacyRules has nothing for the host
// to load: its launcher runs in magpie, as a privacy model's does.
func TestPrivacyRulesAloneRunInMagpie(t *testing.T) {
	dir := t.TempDir()
	rules := `{"name":"rules-test","version":"1.0.0","magpie":{"privacyRules":{"command":"bin/detect","categories":[{"id":"uscc","name":"USCC","label":"USCC"}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}
	if !InMagpieOnly(dir) {
		t.Fatal("a privacyRules-only plugin was left for the host to load")
	}
	if err := notPlugin(dir); err != nil {
		t.Fatalf("a privacyRules-only plugin was not accepted: %v", err)
	}
	// declaring privacyModels beside privacyRules keeps the rule pack, and
	// the package is still a plugin: magpie-privacy-cn declares both.
	both := t.TempDir()
	manifest := `{"name":"rules-both","version":"1.0.0","magpie":{"privacyModels":{"command":"bin/detect"},"privacyRules":{"command":"bin/detect","categories":[{"id":"uscc","name":"USCC","label":"USCC"}]}}}`
	if err := os.WriteFile(filepath.Join(both, "package.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if !InMagpieOnly(both) {
		t.Fatal("a package with privacyRules and privacyModels was left for the host to load")
	}
	if err := notPlugin(both); err != nil {
		t.Fatalf("a package with privacyRules and privacyModels was not accepted: %v", err)
	}
	// one with a host entry is the host's to load, its rules or not
	dir = t.TempDir()
	withMain := `{"name":"rules-with-main","version":"1.0.0","main":"index.mjs","magpie":{"privacyRules":{"command":"bin/detect","categories":[{"id":"uscc","name":"USCC","label":"USCC"}]}}}`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(withMain), 0o644); err != nil {
		t.Fatal(err)
	}
	if InMagpieOnly(dir) {
		t.Fatal("a plugin with main was left out of the host")
	}
}

// A declared rule pack whose manifest is malformed is still a magpie-only
// package: the rule-pack loader reports it and fails closed, rather than
// the host trying to import a package that has no host module.
func TestInvalidPrivacyRulesStayInMagpie(t *testing.T) {
	for _, c := range []struct {
		name, manifest string
		declared, only bool
	}{
		{
			name:     "missing launcher and categories",
			manifest: `{"name":"rules-incomplete","magpie":{"privacyRules":{}}}`,
			declared: true, only: true,
		},
		{
			name:     "privacyRules wrong type",
			manifest: `{"name":"rules-wrong-type","magpie":{"privacyRules":"bin/detect"}}`,
			declared: true, only: true,
		},
		{
			name:     "privacyModels wrong type",
			manifest: `{"name":"models-wrong-type","magpie":{"privacyModels":7}}`,
			declared: true, only: true,
		},
		{
			name:     "blank main and null exports",
			manifest: `{"name":"rules-blank-main","main":"   ","exports":null,"magpie":{"privacyRules":{"command":"bin/detect","categories":[{"id":"uscc","name":"USCC","label":"USCC"}]}}}`,
			declared: true, only: true,
		},
		{
			name:     "invalid rules beside a host main",
			manifest: `{"name":"rules-host","main":"index.mjs","magpie":{"privacyRules":"bad"}}`,
			declared: true, only: false,
		},
		{
			name:     "null is not a declaration",
			manifest: `{"name":"rules-null","magpie":{"privacyRules":null}}`,
			declared: false, only: true,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(c.manifest), 0o644); err != nil {
				t.Fatal(err)
			}
			declared, only := PrivacyDeclared(dir)
			if declared != c.declared || only != c.only {
				t.Fatalf("PrivacyDeclared = %v, %v; want %v, %v", declared, only, c.declared, c.only)
			}
			if got := InMagpieOnly(dir); got != (c.declared && c.only) {
				t.Fatalf("InMagpieOnly = %v; want %v", got, c.declared && c.only)
			}
			if err := notPlugin(dir); c.declared && err != nil {
				t.Fatalf("a declared privacy plugin was rejected: %v", err)
			}
		})
	}
}
