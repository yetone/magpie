package gui

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// The Subagents list's Remove… takes the subagents picked out of the
// library together (chenxiang on Discord), as Skills', MCP's and Hooks'
// do: one request for all of them, the others kept.
func TestSubagentsRemoveAll(t *testing.T) {
	sandboxHome(t)
	for _, n := range []string{"reviewer", "planner", "tester"} {
		if _, err := library.SaveSubagent("", library.Subagent{Name: n, Description: "Does " + n, Prompt: "Be " + n + "."}); err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/library/subagents/remove-all", strings.NewReader(`{"names":["reviewer","tester"]}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("remove-all: %d %s", rec.Code, rec.Body)
	}
	v, err := library.Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, s := range v.Subagents {
		left = append(left, s.Name)
	}
	if !slices.Equal(left, []string{"planner"}) {
		t.Fatalf("left after removing two: %v", left)
	}
}
