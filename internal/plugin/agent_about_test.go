package plugin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPackageAbout(t *testing.T) {
	t.Run("homepage and localized summary", func(t *testing.T) {
		dir := t.TempDir()
		pkg := `{
			"name": "magpie-agent-demo",
			"description": "Fallback package description",
			"homepage": "https://demo.example.com/agent",
			"repository": "github:org/demo",
			"magpie": {
				"agent": "demo.agent.js",
				"summary": {
					"en": "Demo agent from summary.",
					"zh": "来自 summary 的示例 Agent。"
				}
			}
		}`
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkg), 0o644); err != nil {
			t.Fatal(err)
		}
		w, d, ds := PackageAbout(dir)
		if w != "https://demo.example.com/agent" {
			t.Errorf("website = %q, want homepage", w)
		}
		if d != "Demo agent from summary." {
			t.Errorf("description = %q, want magpie.summary.en", d)
		}
		if ds["zh"] != "来自 summary 的示例 Agent。" {
			t.Errorf("descriptions[zh] = %q", ds["zh"])
		}
	})

	t.Run("repository fallback when homepage missing or non-http", func(t *testing.T) {
		dir := t.TempDir()
		pkg := `{
			"name": "magpie-agent-repo",
			"description": "Plain npm description.",
			"homepage": "javascript:alert(1)",
			"repository": {"type": "git", "url": "git+https://github.com/org/repo.git"}
		}`
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkg), 0o644); err != nil {
			t.Fatal(err)
		}
		w, d, ds := PackageAbout(dir)
		if w != "https://github.com/org/repo" {
			t.Errorf("website = %q, want repository URL", w)
		}
		if d != "Plain npm description." {
			t.Errorf("description = %q, want package description", d)
		}
		if len(ds) != 0 {
			t.Errorf("descriptions = %v, want empty", ds)
		}
	})

	t.Run("non-directory returns empty", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "foo.agent.js")
		if err := os.WriteFile(f, []byte("export default {}"), 0o644); err != nil {
			t.Fatal(err)
		}
		w, d, ds := PackageAbout(f)
		if w != "" || d != "" || ds != nil {
			t.Errorf("got (%q, %q, %v), want empty", w, d, ds)
		}
	})
}
