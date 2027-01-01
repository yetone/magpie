package edit

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// ompModels is a models.yml like omp's with magpie's entry: a live one
// was 164 KB with 437 models.
func ompModels(n int) string {
	var b strings.Builder
	b.WriteString("# omp models\nproviders:\n  magpie:\n    baseUrl: http://127.0.0.1:3425/v1\n    api: openai-responses\n    apiKey: magpie\n    models:\n")
	for i := range n {
		fmt.Fprintf(&b, "      - id: vendor-%d/some-model-name-%d\n        name: Some Model Name %d\n        api: openai-completions\n        reasoning: true\n        thinking:\n          levels: [low, medium, high]\n        contextWindow: 200000\n        maxTokens: 64000\n        input: [text, image]\n        cost: {input: 3, output: 15, cacheRead: 0.3, cacheWrite: 3.75}\n", i, i, i)
	}
	b.WriteString("  other:\n    baseUrl: https://example.invalid\n    list: [a, b]\n")
	return b.String()
}

// HasYAML answers as GetYAMLText's ok does, for every kind of path and
// file, and writes nothing out to answer.
func TestHasYAMLAsGetYAMLText(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"omp":     ompModels(437),
		"empty":   "",
		"list":    "- a\n- b\n",
		"broken":  "a: [\n",
		"scalars": "a: 1\nb: ~\nc: \"\"\nd: {}\ne: []\n",
	}
	paths := []string{"providers", "providers.magpie", "providers.magpie.models", "providers.magpie.api",
		"providers.magpie.nope", "providers.other.list", "providers.nope", "nope", "", "a", "b", "c", "d", "e",
		"a.x", "providers.magpie.models.0", "providers..magpie"}
	for name, text := range files {
		p := filepath.Join(dir, name+".yml")
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, k := range paths {
			_, want := GetYAMLText(p, k)
			if got := HasYAML(p, k); got != want {
				t.Errorf("%s: HasYAML(%q) = %v, GetYAMLText's ok %v", name, k, got, want)
			}
		}
	}
	for _, k := range paths {
		missing := filepath.Join(dir, "missing.yml")
		if _, want := GetYAMLText(missing, k); HasYAML(missing, k) != want {
			t.Errorf("missing file: HasYAML(%q) != GetYAMLText's ok", k)
		}
	}
	p := filepath.Join(dir, "omp.yml")
	if !HasYAML(p, "providers.magpie") || HasYAML(p, "providers.magpi") {
		t.Fatal("magpie's entry not told apart")
	}
	text, _ := GetYAMLText(p, "providers.magpie")
	allocs := testenv.AllocsPerRun(20, func() { HasYAML(p, "providers.magpie") })
	got := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			HasYAML(p, "providers.magpie")
		}
	})
	t.Logf("magpie's entry is %d B as YAML; HasYAML: %.0f allocations, %d B", len(text), allocs, got.AllocedBytesPerOp())
	// the key path's split and the file's look, never the entry written out
	if got.AllocedBytesPerOp() > 4<<10 {
		t.Errorf("HasYAML allocated %d B for an entry of %d B: written out", got.AllocedBytesPerOp(), len(text))
	}
}

// HasYAML reads the tree GetYAML keeps for the file: omp's look at
// models.yml asks GetYAML for magpie's api and HasYAML for its entry, and
// HasYAML parsed and kept a second, whole yaml.Node tree beside it (3.5 MB
// of a live heap).
func TestHasYAMLSharesTheLooksTree(t *testing.T) {
	text := ompModels(437)
	// TotalAlloc counts every goroutine, so the least of the rounds is
	// the call's own cost. Each round looks at a file of its own: a
	// second tree is parsed on a file's first HasYAML and kept, so a
	// round on a file already asked would cost nothing either way.
	var got uint64
	for i := range 5 {
		p := filepath.Join(t.TempDir(), "models.yml")
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		// settled, so a look trusts its stat rather than reading it again
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
		if v, ok := GetYAML(p, "providers.magpie.api"); !ok || v != "openai-responses" {
			t.Fatalf("api: %q %v", v, ok)
		}
		var m0, m1 runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m0)
		has := HasYAML(p, "providers.magpie")
		runtime.ReadMemStats(&m1)
		if !has {
			t.Fatal("magpie's entry not found")
		}
		if d := m1.TotalAlloc - m0.TotalAlloc; i == 0 || d < got {
			got = d
		}
	}
	t.Logf("%d KB file: HasYAML after GetYAML allocated %d B", len(text)>>10, got)
	if got > 16<<10 {
		t.Errorf("HasYAML after GetYAML allocated %d KB for a %d KB file: it parsed the file again", got>>10, len(text)>>10)
	}
}
