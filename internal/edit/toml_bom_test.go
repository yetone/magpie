package edit

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// UnmarshalTOML reads an agent's config through a UTF-8 BOM, as the
// agent's own parser does, and TOMLWithout still drops the tables it
// names when the file starts with one (#8795).
func TestUnmarshalTOMLThroughBOM(t *testing.T) {
	in := []byte(utf8BOM + "[session]\r\nauto_compact = true\r\n")
	var doc struct {
		Session map[string]any `toml:"session"`
	}
	if err := UnmarshalTOML(in, &doc); err != nil || doc.Session["auto_compact"] != true {
		t.Fatalf("UnmarshalTOML through a BOM: %v %v", doc, err)
	}
	if err := UnmarshalTOML([]byte(utf8BOM+utf8BOM+"a = 1\n"), &doc); err == nil {
		t.Fatal("two marks are no longer the encoding's, and the file doesn't parse")
	}

	codex := []byte(utf8BOM + "[projects.\"/a\"]\ntrust_level = \"trusted\"\n\n[profiles.p]\nmodel = \"m\"\n")
	rest := string(TOMLWithout(codex, "projects"))
	if strings.Contains(rest, "projects") || !strings.Contains(rest, "[profiles.p]") {
		t.Fatalf("TOMLWithout through a BOM: %q", rest)
	}
}

// Every TOML file magpie reads is decoded through UnmarshalTOML, so one
// saved with a byte order mark is read wherever it is (#8795: Grok Build's,
// jcode's, Vibe's, StepCode's and Penguin's readers and Codex's status
// line refused one, while Codex's and Kimi's own trimmed it).
func TestTOMLReadsGoThroughUnmarshalTOML(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	bare := regexp.MustCompile(`\btoml\.(Unmarshal|NewDecoder)\(`)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || path == filepath.Join(root, "internal", "edit")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			if bare.MatchString(line) {
				rel, _ := filepath.Rel(root, path)
				t.Errorf("%s:%d decodes TOML without trimming a BOM; use edit.UnmarshalTOML: %s", rel, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
