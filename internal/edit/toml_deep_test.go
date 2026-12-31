package edit

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"testing"
)

// A TOML text of a megabyte of open brackets, and one that closes them, is
// an error or left as it is to every reader and writer here. Followed down
// it fills the stack, which ends the process: a red here is the test
// binary's end. The 32 MB left to a goroutine stand for the 1 GB it has,
// which the same text filled.
func TestTOMLNestedTooDeeply(t *testing.T) {
	was := debug.SetMaxStack(32 << 20)
	defer debug.SetMaxStack(was)
	const n = 1 << 20
	for what, text := range map[string]string{
		"open":          "a = " + strings.Repeat("[", n),
		"arrays":        "a = " + strings.Repeat("[", n/2) + strings.Repeat("]", n/2) + "\n",
		"inline tables": "a = " + strings.Repeat("{a=", n/4) + "1" + strings.Repeat("}", n/4) + "\n",
		"in a project":  "[projects.\"/a\"]\nb = " + strings.Repeat("[", n/2) + strings.Repeat("]", n/2) + "\n",
	} {
		t.Run(what, func(t *testing.T) {
			var m map[string]any
			if err := UnmarshalTOML([]byte(text), &m); err == nil {
				t.Error("UnmarshalTOML read it")
			}
			if got := TOMLWithout([]byte(text), "projects"); string(got) != text {
				t.Error("TOMLWithout changed it")
			}
			if _, _, ok := TOMLUnder([]byte(text), "projects"); ok {
				t.Error("TOMLUnder took it apart")
			}
			f := filepath.Join(t.TempDir(), "x.toml")
			if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := TOMLTables(f); err == nil {
				t.Error("TOMLTables read it")
			}
			if _, err := TOMLTree(f, "a"); err == nil {
				t.Error("TOMLTree read it")
			}
			if SetTOMLTop(f, KV{"b", "1"}) == nil || SetTOMLTable(f, "t", KV{"b", "1"}) == nil || SetTOML(f, KV{"t.b", "1"}) == nil ||
				SetTOMLArrayTable(f, "t", "b", "1", "[[t]]\nb = \"1\"") == nil || WriteTOMLFile(f, SplitLines(text+"\n")) == nil {
				t.Error("it was written over")
			}
			if got, _ := os.ReadFile(f); string(got) != text {
				t.Error("the file isn't as it was")
			}
		})
	}
}

// The bound counts what the parser goes down: brackets in a string or a
// comment aren't levels, however the string is written, and those after it
// are; a config of more tables than the bound is read.
func TestTOMLDepthAsTheParserCounts(t *testing.T) {
	many := strings.Repeat("[", tomlNest+1)
	arrays := func(n int) string { return strings.Repeat("[", n) + strings.Repeat("]", n) }
	for text, deep := range map[string]bool{
		"a = " + arrays(tomlNest):                               false,
		"a = " + arrays(tomlNest+1):                             true,
		"a = \"" + many + "\"":                                  false,
		"a = \"\\\"" + many + "\"":                              false,
		"a = '" + many + "'":                                    false,
		"a = '\\' # " + many:                                    false,
		"a = \"\"\"\n" + many + "\n\"\"\"":                      false,
		"a = '''\n" + many + "'\n'''":                           false,
		"# " + many + "\na = 1":                                 false,
		"a = 1 # \"\nb = " + arrays(tomlNest+1):                 true,
		"a = \"]\"\nb = " + arrays(tomlNest+1):                  true,
		"a = \"\"\"x\"\"\"\"\"\nb = " + arrays(tomlNest+1):      true,
		"a = \"\"\"x\\\"\"\"\"\"\nb = " + arrays(tomlNest+1):    true,
		"a = '''x''''\nb = " + arrays(tomlNest+1):               true,
		"a = \"\"\nb = ''\nc = " + arrays(tomlNest+1):           true,
		"a = [" + strings.Repeat("[],", tomlNest+1) + "]":       false,
		"a = [ # ]\n" + arrays(tomlNest) + "]":                  true,
		"a = [\"]\", '}', " + arrays(tomlNest) + "]":            true,
		"\"[\" = 1\n'{' = 1\nb = " + arrays(tomlNest+1):         true,
		strings.Repeat("[[t]]\nb = {}\n", tomlNest):             false,
		strings.Repeat("[[t]]\nb = '['\nc = \"{\"\n", tomlNest): false,
	} {
		name := text
		if len(name) > 40 {
			name = name[:20] + "…" + name[len(name)-20:]
		}
		if got := tomlTooDeep([]byte(text)); got != deep {
			t.Errorf("%q: too deep %v, want %v", name, got, deep)
		}
		var m map[string]any
		if err := UnmarshalTOML([]byte(text), &m); (err != nil) != deep {
			t.Errorf("%q: %v", name, err)
		}
	}
}

// A parser made anywhere else follows a text down as deep as it goes.
func TestTOMLParsersComeFromTOMLParser(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	bare := regexp.MustCompile(`unstable\.Parser\{|(var \w+|:=|=) +unstable\.Parser\b|new\(unstable\.Parser\)`)
	seen := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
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
		if n := len(bare.FindAll(b, -1)); n > 0 && filepath.Base(path) != "toml_deep.go" {
			rel, _ := filepath.Rel(root, path)
			t.Errorf("%s makes a TOML parser of its own; use edit.TOMLParser", rel)
		} else {
			seen += n
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen != 1 {
		t.Errorf("%d parsers made in toml_deep.go, want 1", seen)
	}
}
