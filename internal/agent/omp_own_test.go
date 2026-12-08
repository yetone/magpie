package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"gopkg.in/yaml.v3"
)

// ompOwnOptionsDecoded is ompOwnOptions as it was, decoding models.yml on
// every call: what the kept parse must give.
func ompOwnOptionsDecoded(modelsFile, cur string) []Option {
	var f struct {
		Providers map[string]struct {
			Models []struct {
				ID   string `yaml:"id"`
				Name string `yaml:"name"`
			} `yaml:"models"`
		} `yaml:"providers"`
	}
	if b, err := os.ReadFile(modelsFile); err == nil {
		yaml.Unmarshal(b, &f)
	}
	providers := make([]string, 0, len(f.Providers))
	for p := range f.Providers {
		if p != magpieID {
			providers = append(providers, p)
		}
	}
	sort.Strings(providers)
	var opts []Option
	for _, p := range providers {
		name := catalog.ProviderName(p)
		if name == "" {
			name = p
		}
		for _, m := range f.Providers[p].Models {
			if m.ID != "" {
				opts = append(opts, Option{Value: p + "/" + m.ID, Note: m.Name, Icon: modelIcon(p, m.ID), Group: name, GroupIcon: providerIcon(p), Direct: name})
			}
		}
	}
	at := map[string]int{}
	var out []Option
	for _, o := range append(opts, ownOptionsFrom(ompRegistry, "", cur)...) {
		i, dup := at[o.Value]
		if !dup {
			at[o.Value] = len(out)
			out = append(out, o)
			continue
		}
		if out[i].Note == "" {
			out[i].Note = o.Note
		}
		if out[i].Icon == "" {
			out[i].Icon = o.Icon
		}
		if out[i].GroupIcon == "" {
			out[i].GroupIcon = o.GroupIcon
		}
	}
	first := map[string]int{}
	for i, o := range out {
		if _, ok := first[o.Group]; !ok {
			first[o.Group] = i
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return first[out[i].Group] < first[out[j].Group] })
	return out
}

// ompModelsYAML is a models.yml shaped as a real one: magpie's provider
// with n models of eight members each, cost, input and thinking among
// them, and the user's own providers after it.
func ompModelsYAML(n int, own string) string {
	var b strings.Builder
	b.WriteString("providers:\n  magpie:\n    baseUrl: http://127.0.0.1:3425/v1\n    apiKey: magpie\n    api: openai-completions\n    auth: none\n    discovery: false\n    models:\n")
	for i := range n {
		fmt.Fprintf(&b, "      - id: vendor/model-%d\n        name: Model %d\n        reasoning: true\n        contextWindow: 200000\n        maxTokens: 32000\n        input: [text, image]\n        cost: {input: 1.5, output: 7.5, cacheRead: 0.15, cacheWrite: 1.875}\n        thinking: {minLevel: low, maxLevel: high}\n", i, i)
	}
	b.WriteString(own)
	return b.String()
}

// The options omp's role fields offer from models.yml are what decoding it
// whole each time gave, for files of every shape, and a change to the file
// is read.
func TestOmpOwnOptionsAsDecoded(t *testing.T) {
	dir := t.TempDir()
	own := "  openrouter:\n    models:\n      - id: z/one\n        name: One\n      - name: no id\n      - id: a/two\n  anthropic:\n    models:\n      - id: claude-opus-5\n        name: Opus\n"
	files := []string{
		"",
		"providers: {}\n",
		"not: [yaml\n",
		"providers:\n  x:\n    models: 3\n  y:\n    models:\n      - id: m\n",
		"providers:\n  magpie:\n    models:\n      - id: only-magpie\n",
		ompModelsYAML(5, own),
		ompModelsYAML(5, own) + "  broken: [\n",
	}
	for i, body := range files {
		path := filepath.Join(dir, fmt.Sprintf("models-%d.yml", i))
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, cur := range []string{"", "openrouter/z/one", "anthropic/claude-opus-5"} {
			want := ompOwnOptionsDecoded(path, cur)
			for range 2 { // read, then kept
				if got := ompOwnOptions(path, cur); !reflect.DeepEqual(got, want) {
					t.Fatalf("file %d, %q:\n got %+v\nwant %+v", i, cur, got, want)
				}
			}
		}
	}
	missing := filepath.Join(dir, "none.yml")
	if got, want := ompOwnOptions(missing, ""), ompOwnOptionsDecoded(missing, ""); !reflect.DeepEqual(got, want) {
		t.Fatalf("no file: %+v, want %+v", got, want)
	}
	if got, want := ompOwnOptions("", ""), ompOwnOptionsDecoded("", ""); !reflect.DeepEqual(got, want) {
		t.Fatalf("no path: %+v, want %+v", got, want)
	}

	// a caller's change to what it was given reaches no later call
	path := filepath.Join(dir, "models-5.yml")
	got := ompOwnOptions(path, "")
	for i := range got {
		got[i].Note, got[i].Value = "changed", "changed"
	}
	_ = append(got[:1], Option{Value: "appended"})
	if again, want := ompOwnOptions(path, ""), ompOwnOptionsDecoded(path, ""); !reflect.DeepEqual(again, want) {
		t.Fatalf("after a caller's change: %+v", again)
	}

	// the file changed: read again
	os.WriteFile(path, []byte(ompModelsYAML(5, "  deepseek:\n    models:\n      - id: deepseek-v4\n")), 0o644)
	future := time.Now().Add(time.Hour)
	os.Chtimes(path, future, future)
	if got, want := ompOwnOptions(path, ""), ompOwnOptionsDecoded(path, ""); !reflect.DeepEqual(got, want) || !strings.Contains(fmt.Sprint(got), "deepseek/deepseek-v4") {
		t.Fatalf("after a change: %+v", got)
	}
}

// A read of omp's options from an unchanged models.yml doesn't decode it:
// each of omp's ten role fields decoded a real 164 KB file on every read
// of the Agents page.
func TestOmpOwnOptionsKeptParse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models.yml")
	if err := os.WriteFile(path, []byte(ompModelsYAML(435, "  openrouter:\n    models:\n      - id: z/one\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	os.Chtimes(path, past, past)
	ompOwnOptions(path, "")
	decoded := leastAllocs(3, func() { ompOwnOptionsDecoded(path, "") })
	kept := leastAllocs(3, func() { ompOwnOptions(path, "") })
	if kept*20 > decoded {
		t.Fatalf("a read of the kept file allocates %v times, decoding it %v", kept, decoded)
	}
}

func BenchmarkOmpOwnOptions(b *testing.B) {
	path := filepath.Join(b.TempDir(), "models.yml")
	os.WriteFile(path, []byte(ompModelsYAML(435, "  openrouter:\n    models:\n      - id: z/one\n")), 0o644)
	past := time.Now().Add(-time.Hour)
	os.Chtimes(path, past, past)
	b.Run("decoded", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			ompOwnOptionsDecoded(path, "")
		}
	})
	b.Run("kept", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			ompOwnOptions(path, "")
		}
	})
}
