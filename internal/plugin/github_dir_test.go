package plugin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// A repository that keeps its plugin in a folder, beside other packages,
// names the folder in magpie-plugin.json at its root, and the package.json
// there is the plugin's (plugins#2727: box-plugin/magpie, deja-vu's
// extensions/magpie, OpenViking's examples/magpie-memory-plugin). It is
// listed only when npm has it from that repository: bun can't install a
// folder of a repository.
func TestTaggedPluginInAFolder(t *testing.T) {
	const npmSaid = `{"name":"@vshulcz/magpie-deja","version":"0.3.1","main":"index.js","repository":{"type":"git","url":"git+https://github.com/vshulcz/deja-vu.git","directory":"extensions/magpie"}}`
	files := map[string]string{
		// the root's package.json is another package's: never read as the plugin
		"/raw/vshulcz/deja-vu/main/package.json":                   `{"name":"dsh-deja","version":"9.9.9","main":"index.js"}`,
		"/raw/vshulcz/deja-vu/main/magpie-plugin.json":             `{"path":"extensions/magpie"}`,
		"/raw/vshulcz/deja-vu/main/extensions/magpie/package.json": `{"name":"@vshulcz/magpie-deja","version":"0.3.0","main":"index.js","magpie":{"name":"Deja"}}`,
		"/npm/@vshulcz%2fmagpie-deja/latest":                       npmSaid,
		"/npm/@vshulcz/magpie-deja/latest":                         npmSaid,
		"/raw/volc/viking/main/magpie-plugin.json":                 `{"path":"./examples/memory/package.json"}`,
		"/raw/volc/viking/main/examples/memory/package.json":       `{"name":"viking-memory","version":"1.0.0","main":"dist/index.js"}`,
		"/raw/someone/not-on-npm/main/magpie-plugin.json":          `{"path":"magpie"}`,
		"/raw/someone/not-on-npm/main/magpie/package.json":         `{"name":"not-on-npm-plugin","version":"0.1.0","main":"index.js"}`,
		"/raw/someone/not-on-npm/main/magpie/index.js":             `export default {}`,
		"/raw/someone/at-root/main/magpie-plugin.json":             `{"path":"."}`,
		"/raw/someone/at-root/main/package.json":                   `{"name":"at-root","version":"0.1.0","main":"index.js"}`,
		"/raw/someone/at-root/main/index.js":                       `export default {}`,
		"/raw/someone/plain/main/package.json":                     `{"name":"plain","version":"0.1.0","main":"index.js"}`,
		"/raw/someone/plain/main/index.js":                         `export default {}`,
		"/raw/someone/outside/main/magpie-plugin.json":             `{"path":"../other/package.json"}`,
		"/raw/someone/outside/main/package.json":                   `{"name":"outside","version":"0.1.0","main":"index.js"}`,
		"/raw/someone/outside/main/index.js":                       `export default {}`,
		"/raw/someone/broken/main/magpie-plugin.json":              `{"path":`,
		"/raw/someone/broken/main/package.json":                    `{"name":"broken","version":"0.1.0","main":"index.js"}`,
		"/raw/someone/broken/main/index.js":                        `export default {}`,
	}
	for _, v := range []string{"/npm/viking-memory/latest"} {
		files[v] = `{"name":"viking-memory","version":"1.0.2","main":"dist/index.js","repository":"github:volc/viking"}`
	}
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		mu.Lock()
		asked = append(asked, q.URL.EscapedPath())
		mu.Unlock()
		body, ok := files[q.URL.EscapedPath()]
		if !ok {
			body, ok = files[q.URL.Path]
		}
		if !ok {
			http.Error(w, `"Not Found"`, 404)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	api, raw, reg := githubAPI, githubRaw, npmRegistry
	githubAPI, githubRaw, npmRegistry = srv.URL, srv.URL+"/raw", srv.URL+"/npm"
	t.Cleanup(func() { githubAPI, githubRaw, npmRegistry = api, raw, reg })

	read := func(repo string) (Tagged, bool, bool, error) {
		mu.Lock()
		asked = nil
		mu.Unlock()
		return readTagged(context.Background(), Tagged{Spec: "github:" + repo, Repo: repo, URL: "https://github.com/" + repo}, "main")
	}

	got, keep, known, err := read("vshulcz/deja-vu")
	if !keep || !known || err != nil || got.Package != "@vshulcz/magpie-deja" || got.Spec != "@vshulcz/magpie-deja" || got.Version != "0.3.1" || got.Dir != "extensions/magpie" || got.Name != "Deja" {
		t.Fatalf("a plugin in a folder: %+v, kept %v, known %v, %v", got, keep, known, err)
	}
	if got.URL != "https://github.com/vshulcz/deja-vu/tree/main/extensions/magpie" {
		t.Fatalf("its page is the folder's: %q", got.URL)
	}

	// the folder named by its package.json, with ./ before it
	got, keep, known, err = read("volc/viking")
	if !keep || !known || err != nil || got.Spec != "viking-memory" || got.Dir != "examples/memory" {
		t.Fatalf("a folder named by its package.json: %+v, kept %v, known %v, %v", got, keep, known, err)
	}
	mu.Lock()
	a := slices.Clone(asked)
	mu.Unlock()
	if slices.Contains(a, "/raw/volc/viking/main/package.json") {
		t.Fatalf("the root's package.json was read: %v", a)
	}

	// not on npm: bun can't install a folder of a repository
	if got, keep, known, err = read("someone/not-on-npm"); keep || !known || err != nil {
		t.Fatalf("a folder npm doesn't have: %+v, kept %v, known %v, %v", got, keep, known, err)
	}

	// "." is the root, as with no file at all
	for _, repo := range []string{"someone/at-root", "someone/plain"} {
		got, keep, known, err = read(repo)
		if !keep || !known || err != nil || got.Dir != "" || got.Spec != "github:"+repo || got.URL != "https://github.com/"+repo {
			t.Fatalf("%s: %+v, kept %v, known %v, %v", repo, got, keep, known, err)
		}
	}

	// a file that names no folder inside the repository is no plugin
	// magpie can read, and the root's package.json isn't read in its place
	for _, repo := range []string{"someone/outside", "someone/broken"} {
		got, keep, known, err = read(repo)
		if keep || !known || err != nil {
			t.Fatalf("%s: %+v, kept %v, known %v, %v", repo, got, keep, known, err)
		}
		mu.Lock()
		a = slices.Clone(asked)
		mu.Unlock()
		if slices.ContainsFunc(a, func(p string) bool { return strings.HasSuffix(p, "/package.json") }) {
			t.Fatalf("%s: a package.json was read: %v", repo, a)
		}
	}
}

func TestPluginDir(t *testing.T) {
	for in, want := range map[string]string{
		`{"path":"extensions/magpie"}`:              "extensions/magpie",
		`{"path":"extensions/magpie/"}`:             "extensions/magpie",
		`{"path":"extensions/magpie/package.json"}`: "extensions/magpie",
		`{"path":" ./a/./b "}`:                      "a/b",
		`{"path":"a/../b"}`:                         "b",
		`{"path":"@scope/pkg+x_y-z.1"}`:             "@scope/pkg+x_y-z.1",
		`{"path":"."}`:                              "",
		`{"path":"package.json"}`:                   "",
	} {
		if got, ok := pluginDir([]byte(in)); !ok || got != want {
			t.Errorf("%s: %q %v, want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{
		`{"path":""}`, `{}`, `{"path":1}`, `[]`, `{"path":`, `{"path":"/etc"}`,
		`{"path":".."}`, `{"path":"../x"}`, `{"path":"a/../../x"}`, `{"path":"a b"}`,
		`{"path":"a\\b"}`, `{"path":"a?b"}`, `{"path":"a#b"}`, `{"path":"a%2fb"}`,
		`{"path":"` + strings.Repeat("a", 201) + `"}`,
	} {
		if got, ok := pluginDir([]byte(in)); ok {
			t.Errorf("%s: %q, want none", in, got)
		}
	}
}
