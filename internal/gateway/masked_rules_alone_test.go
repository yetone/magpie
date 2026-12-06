package gateway

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// plugins#1749, on 0.1.5223: "the local model read 0 of a request's 1
// texts in 2s". A one-text request is a search's query, Jev's view of a
// turn, a prompt or an embeddings input, none of them a chat turn, and
// only a chat turn was counted as masked by the rules alone, so the
// Privacy page said nothing of it. noteRulesAlone counts one for its
// agent, or Other with no request; none where the model read everything.
func TestRulesAloneCountedOffTheChatPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := settings.Save(settings.Settings{Redact: true}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/v1/images/generations", nil)
	r.Header.Set("User-Agent", "pi/0.70.2")
	pi, other := checkedOf("pi"), checkedOf("other")
	noteRulesAlone(r, maskHits{unread: 1})
	noteRulesAlone(r, maskHits{n: 2})
	noteRulesAlone(nil, maskHits{unread: 1})
	if c := checkedOf("pi"); c.Rules-pi.Rules != 1 || c.Looked != pi.Looked {
		t.Fatalf("pi before %+v, after %+v", pi, c)
	}
	if c := checkedOf("other"); c.Rules-other.Rules != 1 {
		t.Fatalf("other before %+v, after %+v", other, c)
	}
}

// Every request masking reads is recorded with noteMasked or
// noteMaskedUntil. A function that records one counts it as masked by
// the rules alone too, through noteChecked (a chat turn, a native call)
// or noteRulesAlone (any other), so no masked request's rules-only
// masking is said in the log alone. Before, a search, Jev's decision, an
// image, a video, an embeddings or audio input and a Codex compaction
// all recorded what they masked and none counted it.
func TestEveryMaskedRequestCountsRulesAlone(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	seen := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			switch fn.Name.Name {
			case "noteMasked", "noteMaskedUntil":
				continue // the recording itself
			}
			calls := map[string]bool{}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					if id, ok := c.Fun.(*ast.Ident); ok {
						calls[id.Name] = true
					}
				}
				return true
			})
			if !calls["noteMasked"] && !calls["noteMaskedUntil"] {
				continue
			}
			seen++
			if !calls["noteChecked"] && !calls["noteRulesAlone"] {
				t.Errorf("%s: %s records what masking did but never counts its rules-only masking (noteRulesAlone)", fset.Position(fn.Pos()), fn.Name.Name)
			}
		}
	}
	if seen < 8 {
		t.Fatalf("found %d functions that record masking; the scan missed them", seen)
	}
}
