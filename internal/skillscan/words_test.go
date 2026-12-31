package skillscan

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/lazyre/lazyretest"
)

// fixtures are every text the tests here scan: testdata's files and the
// strings in the tests themselves.
func fixtures(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir("testdata", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[filepath.ToSlash(p)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	tests, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, p := range tests {
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
				if s, err := strconv.Unquote(l.Value); err == nil && len(s) > 3 {
					out[fset.Position(l.Pos()).String()] = s
				}
			}
			return true
		})
	}
	if len(out) < 500 {
		t.Fatalf("only %d fixtures", len(out))
	}
	return out
}

// always makes every pattern run on every text until undo.
func always() (undo func()) {
	var undos []func()
	for _, r := range lazyre.All() {
		undos = append(undos, r.Always())
	}
	return func() {
		for _, f := range undos {
			f()
		}
	}
}

// looking for a pattern's words first changes no finding: every fixture,
// as each kind of file, has the same ones with every pattern run on every
// line
func TestWordsChangeNoFinding(t *testing.T) {
	texts := fixtures(t)
	scan := func() (map[string][]Finding, int) {
		out, n := map[string][]Finding{}, 0
		for at, s := range texts {
			for _, name := range []string{"SKILL.md", "run.sh", "run.js", "run.py", "run.ps1", "package.json", "conf.yaml", "a.css"} {
				for _, plugin := range []bool{false, true} {
					k := at + " as " + name + " " + strconv.FormatBool(plugin)
					out[k] = fileOf(name, []byte(s), plugin, nil)
					n += len(out[k])
				}
			}
			if strings.HasPrefix(at, "testdata/") {
				out[at] = File(strings.TrimPrefix(at, "testdata/"), []byte(s))
			}
		}
		return out, n
	}
	got, n := scan()
	undo := always()
	want, wantN := scan()
	undo()
	if wantN < 1000 {
		t.Fatalf("only %d findings to compare", wantN)
	}
	if n != wantN {
		t.Errorf("%d findings, %d with every pattern run", n, wantN)
	}
	for k := range want {
		if !reflect.DeepEqual(got[k], want[k]) {
			t.Errorf("%s: %+v, with every pattern run %+v", k, got[k], want[k])
		}
	}
}

// each pattern finds what it would without its words, in texts made to
// match it: a rule no fixture is about is held to it too
func TestWordsLetEveryMatchThrough(t *testing.T) {
	rnd := rand.New(rand.NewPCG(3, 4))
	none := 0
	for _, r := range lazyre.All() {
		if len(r.Words()) == 0 {
			none++
			continue
		}
		matched := 0
		for range 300 {
			s := lazyretest.Match(r.String(), rnd)
			if !r.Regexp().MatchString(s) {
				continue // a \b it isn't at
			}
			matched++
			if !r.MatchString(s) {
				t.Fatalf("%s matches %q, which has none of %q", r, s, r.Words())
			}
		}
		if matched == 0 {
			t.Errorf("%s: no text was made that matches it", r)
		}
	}
	t.Logf("%d patterns run on every text", none)
}

// the quick looks at a line, written by hand, let through every text one of
// the rules behind them matches: also with a path's parts or a command's
// words as strings of their own, as a program has them
func TestQuickLooksLetEveryRuleThrough(t *testing.T) {
	words := regexp.MustCompile(`/|\s+`)
	login := regexp.MustCompile(`(?i)login", "item`)
	apart := func(s string) string {
		s = words.ReplaceAllString(s, `", "`)
		return login.ReplaceAllString(s, "login item") // in an AppleScript, one string
	}
	parts := func(s string) string { return strings.ReplaceAll(s, "/", `", "`) }
	start := append([]*lazyre.RE{schedules, hooksDir, asksNothing, runsMiner, getsMiner}, append(takesFrom[:len(takesFrom)-1:len(takesFrom)-1], takesFromNow[:4]...)...)
	paths := []*lazyre.RE{runsFrom, shellStart, gitHook, agentFile, skillsDir}
	whole := append([]*lazyre.RE{asksNothingArg, asksNothingVal, asksNothingOpt, guardSet, poolURL, webMiner}, append(takesFromNow[4:], takesFrom...)...)
	orders := []*lazyre.RE{dropsRules, refusesNone, tellsNone, keepsFrom, untold, unasked, zhDrops, zhNone, zhHides}
	rnd := rand.New(rand.NewPCG(5, 6))
	for _, c := range []struct {
		name  string
		look  *lazyre.RE
		rules []*lazyre.RE
		as    func(string) string
	}{
		{"actWord", actWord, append(append(slices.Clone(start), paths...), whole...), nil},
		{"actWord, words apart", actWord, start, apart},
		{"actWord, parts apart", actWord, paths, parts},
		{"configWord", configWord, []*lazyre.RE{guardSet, poolURL, takesFrom[len(takesFrom)-1]}, nil},
		{"orderWord", orderWord, orders, nil},
		{"turnWord", turnWord, orders, plain},
	} {
		if len(c.look.Words()) == 0 {
			t.Fatalf("%s has no words to look for", c.name)
		}
		for _, r := range c.rules {
			matched := 0
			for range 2000 {
				s := lazyretest.Match(r.String(), rnd)
				if !r.MatchString(s) {
					continue // a \b it isn't at
				}
				matched++
				if c.as != nil {
					s = c.as(s)
				}
				if c.look.WordAt(s) < 0 {
					t.Errorf("%s has no word of %q, which %s matches", c.name, s, r)
					break
				}
			}
			if matched == 0 {
				t.Errorf("no text was made that matches %s", r)
			}
		}
	}
}
