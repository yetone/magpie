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

// A repository that only declares magpie.privacyModels (no main, exports or
// index.js) runs its own launcher in magpie (#10170). readTagged classifies it
// as kind "privacy" without looking for an index.js entry file.
func TestTaggedPrivacyModelsAlone(t *testing.T) {
	files := map[string]string{
		"/raw/liuarui/magpie-privacy-cn/main/package.json": `{"name":"magpie-privacy-cn","version":"0.1.4","magpie":{"privacyModels":{"command":"./bin/serve","args":["--stdio"]}}}`,
		"/raw/someone/privacy-with-main/main/package.json": `{"name":"privacy-with-main","version":"0.1.0","main":"index.mjs","magpie":{"privacyModels":{"command":"./bin/serve"}}}`,
		"/raw/someone/privacy-with-main/main/index.mjs":    `export default {}`,
		"/raw/someone/privacy-rules/main/package.json":     `{"name":"privacy-rules","version":"0.2.0","magpie":{"privacyRules":{"command":"./bin/detect","args":["--rules"],"categories":[{"id":"uscc","name":"USCC","label":"USCC"}]}}}`,
	}
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		mu.Lock()
		asked = append(asked, q.URL.Path)
		mu.Unlock()
		body, ok := files[q.URL.Path]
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
		return readTagged(context.Background(), Tagged{Spec: "github:" + repo, Repo: repo}, "main")
	}

	got, keep, known, err := read("liuarui/magpie-privacy-cn")
	if !keep || !known || err != nil || got.Kind != "privacy" || got.Package != "magpie-privacy-cn" || got.Version != "0.1.4" {
		t.Fatalf("privacy models alone: %+v, kept %v, known %v, %v", got, keep, known, err)
	}
	mu.Lock()
	a := slices.Clone(asked)
	mu.Unlock()
	if slices.ContainsFunc(a, func(p string) bool { return strings.HasSuffix(p, "/index.js") }) {
		t.Fatalf("privacy models plugin should not check index.js: asked %v", a)
	}

	got, keep, known, err = read("someone/privacy-with-main")
	if !keep || !known || err != nil || got.Kind != "" {
		t.Fatalf("privacy models with main: %+v, kept %v, known %v, %v", got, keep, known, err)
	}

	got, keep, known, err = read("someone/privacy-rules")
	if !keep || !known || err != nil || got.Kind != "privacy" || got.Package != "privacy-rules" || got.Version != "0.2.0" {
		t.Fatalf("privacy rules alone: %+v, kept %v, known %v, %v", got, keep, known, err)
	}
	mu.Lock()
	a = slices.Clone(asked)
	mu.Unlock()
	if slices.ContainsFunc(a, func(p string) bool { return strings.HasSuffix(p, "/index.js") }) {
		t.Fatalf("privacy rules plugin should not check index.js: asked %v", a)
	}
}
