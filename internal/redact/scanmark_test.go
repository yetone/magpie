package redact

import (
	"bytes"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hasScanMarkEach is hasScanMark as it was: a pass over the body for
// each mark.
func hasScanMarkEach(body []byte) bool {
	for _, m := range scanMarks {
		if bytes.Contains(body, m) {
			return true
		}
	}
	return false
}

// One pass over the body finds every mark the pass per mark found: each
// mark alone, at the start, the end and in between, in real bodies and
// in random ones made of the marks' own bytes.
func TestScanMarksFoundInOnePass(t *testing.T) {
	check := func(name string, b []byte) {
		t.Helper()
		if got, want := hasScanMark(b), hasScanMarkEach(b); got != want {
			t.Fatalf("%s: %v, a pass per mark says %v: %.120q", name, got, want, b)
		}
	}
	for _, m := range scanMarks {
		for _, b := range [][]byte{m, append([]byte("xx"), m...), append(append([]byte{}, m...), "yy"...), []byte(`{"a":"` + string(m) + `"}`),
			m[:len(m)-1], m[1:]} {
			check(string(m), b)
		}
	}
	check("empty", nil)
	check("quote", []byte(`"`))
	check("quotes", []byte(`""""`))
	check("no mark", []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`))
	files, _ := filepath.Glob("../gateway/testdata/*.json")
	files = append(files, "testdata/codex-0.162.1-request.json")
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		check(f, b)
	}
	// random bodies of the marks' bytes and pieces of them
	var pieces []string
	for _, m := range scanMarks {
		for i := 0; i < len(m); i++ {
			pieces = append(pieces, string(m[:i]), string(m[i:]))
		}
	}
	pieces = append(pieces, `"`, `\`, "u", "x", `\\`, `"type":"image_url"`)
	r := rand.New(rand.NewPCG(1, 2))
	found := 0
	for n := 0; n < 200000; n++ {
		var b strings.Builder
		for k := r.IntN(8); k >= 0; k-- {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		body := []byte(b.String())
		if hasScanMarkEach(body) {
			found++
		}
		check("random", body)
	}
	if found == 0 || found == 200000 {
		t.Fatalf("random bodies all one way (%d with a mark)", found)
	}
}
