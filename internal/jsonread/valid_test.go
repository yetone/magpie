package jsonread

import (
	"encoding/json"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"testing"
)

// A text of nothing but brackets is answered, not followed down until the
// stack is full: that ends the process, this test's too.
func TestValidDeep(t *testing.T) {
	was := debug.SetMaxStack(32 << 20) // of 1 GB, which takes a longer text
	defer debug.SetMaxStack(was)
	const n = 1 << 20
	for name, s := range map[string]string{
		"open":    strings.Repeat("[", n),
		"arrays":  strings.Repeat("[", n) + strings.Repeat("]", n),
		"objects": strings.Repeat(`{"a":`, n) + "1" + strings.Repeat("}", n),
		"spaced":  strings.Repeat("[ \n", n) + strings.Repeat("] ", n),
		"late":    `{"a":"]]]]\"]]]]","b":[{},[],{"c":[]}],"d":` + strings.Repeat("[", n),
	} {
		if Valid(s) || ValidBytes([]byte(s)) {
			t.Errorf("%s: valid", name)
		}
	}
}

// Everything else is answered as before, and as encoding/json has it.
func TestValidAsJSON(t *testing.T) {
	deep := func(n int) string { return strings.Repeat("[", n) + strings.Repeat("]", n) }
	texts := []string{
		"", " ", "1", "[]", `"[[["`, "nul", deep(MaxNest), deep(MaxNest + 1),
		strings.Repeat(`{"a":`, MaxNest) + "1" + strings.Repeat("}", MaxNest),
		strings.Repeat(`{"a":`, MaxNest+1) + "1" + strings.Repeat("}", MaxNest+1),
		"[" + strings.Repeat("[],", 2*MaxNest) + "{}]",                  // many, not deep
		`["` + strings.Repeat("[{", 2*MaxNest) + `"]`,                   // in a string
		`["` + strings.Repeat(`\"[`, 2*MaxNest) + `\\",[]]`,             // after its quotes
		`{"` + strings.Repeat(`[\\`, 2*MaxNest) + `":{}}`,               // in a name
		strings.Repeat("]", 2*MaxNest) + strings.Repeat("[", MaxNest+5), // no JSON
		`["` + strings.Repeat("[", 2*MaxNest),                           // a string with no end
		`["` + strings.Repeat("[", 2*MaxNest) + `\`,
	}
	const some = `[]{}",:1 \a`
	for range 2000 {
		b := []byte(strings.Repeat("[1,", MaxNest/2+rand.IntN(MaxNest)))
		for range rand.IntN(40) {
			b = append(b, some[rand.IntN(len(some))])
		}
		texts = append(texts, string(b[len(b)-min(len(b), 20+rand.IntN(60)):]), string(b))
	}
	for _, s := range texts {
		if want := json.Valid([]byte(s)); Valid(s) != want || ValidBytes([]byte(s)) != want {
			t.Errorf("Valid %v, ValidBytes %v, encoding/json %v: %.60q… of %d bytes", Valid(s), ValidBytes([]byte(s)), want, s, len(s))
		}
	}
}

// TestGjsonValidIsAskedHere holds magpie to Valid and ValidBytes: gjson's own
// follow a text down as deep as it nests, and end the process on one of a
// few megabytes of "[".
func TestGjsonValidIsAskedHere(t *testing.T) {
	asks := regexp.MustCompile(`\bgjson\.Valid(Bytes)?\b`)
	root := filepath.Join("..", "..")
	read := 0
	for _, dir := range []string{"internal", "build"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || p == filepath.Join(root, "internal", "jsonread", "valid.go") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			read++
			for i, line := range strings.Split(string(b), "\n") {
				if asks.MatchString(line) {
					t.Errorf("%s:%d asks gjson, which has no end to how deep it goes: ask jsonread.Valid or ValidBytes", p, i+1)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if read < 500 {
		t.Fatalf("only %d files read", read)
	}
}
