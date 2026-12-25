package gateway

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/MoeForge/moejs"

	"github.com/yetone/magpie/internal/artifact"
)

var (
	threeTagRe    = regexp.MustCompile(`<script src="(/a/_libs/three[^"]*)">`)
	importMapRe   = regexp.MustCompile(`(?s)<script type="importmap">(.*?)</script>`)
	shimScriptRe  = regexp.MustCompile(`await __loadScript\("([^"]+)"\)`)
	threeRevision = "\nTHREE.REVISION"
)

// threeOn is the THREE.REVISION the artifact id's page has as the gateway
// serves it: by its tag, and by an import of "three" through its import map;
// "" for one it doesn't have.
func threeOn(t *testing.T, h http.Handler, id string) (tag, imported string) {
	t.Helper()
	get := func(path string) string {
		w := pageGet(h, path)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	run := func(path string) string {
		prog, err := moejs.CompileScript(path, get(path)+threeRevision)
		if err != nil {
			t.Fatal(err)
		}
		v, err := moejs.NewRuntime(moejs.Options{}).RunScript(prog)
		if err != nil {
			t.Fatal(err)
		}
		return v.String()
	}
	page := get(ArtifactPagePath + id + "/")
	if m := threeTagRe.FindStringSubmatch(page); m != nil {
		tag = run(m[1])
	}
	if m := importMapRe.FindStringSubmatch(page); m != nil {
		var to struct{ Imports map[string]string }
		if err := json.Unmarshal([]byte(m[1]), &to); err != nil {
			t.Fatal(err)
		}
		script := shimScriptRe.FindStringSubmatch(get(to.Imports["three"]))
		imported = run(ArtifactLibsPath + script[1])
	}
	return tag, imported
}

// A page has the three.js it was made with. r188 draws some of what r170 drew
// differently, so a page from before it came keeps r170, by its tag and by
// the import map stored in it, through edits and through its component
// published again, until its author changes the address.
func TestPageKeepsItsThree(t *testing.T) {
	const comp = `import * as THREE from "three";
export default function App() { return <p>{THREE.REVISION}</p>; }
`
	old, err := os.ReadFile(filepath.Join("..", "artifact", "testdata", "three-r170-page.html"))
	if err != nil {
		t.Fatal(err)
	}
	h := artifacts(t)
	publish := func(t *testing.T, args map[string]any) string {
		t.Helper()
		said, isErr := artifactsCall(t, h, artifactPublishTool, args)
		if isErr {
			t.Fatal(said)
		}
		return publishedID(t, said)
	}
	component := func(t *testing.T, src string) string {
		t.Helper()
		f := filepath.Join(t.TempDir(), "App.tsx")
		if err := os.WriteFile(f, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}
	made := func(t *testing.T, page string) string {
		t.Helper()
		a, err := artifact.PublishPage(artifact.Publish{Title: "Three", Page: []byte(page), Files: map[string][]byte{"App.tsx": []byte(comp)}})
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	edit := func(from, to string) map[string]any { return map[string]any{"old_str": from, "new_str": to} }

	for _, c := range []struct {
		name string
		id   func(t *testing.T) string
		want string
	}{
		{"a page of before", func(t *testing.T) string { return made(t, string(old)) }, "170"},
		{"edited", func(t *testing.T) string {
			id := made(t, string(old))
			return publish(t, map[string]any{"id": id, "edits": []any{edit("<title>App</title>", "<title>Edited</title>")}})
		}, "170"},
		{"its component published again", func(t *testing.T) string {
			id := made(t, string(old))
			id = publish(t, map[string]any{"id": id, "file_path": component(t, comp+"// again\n")})
			return publish(t, map[string]any{"id": id, "file_path": component(t, comp+"// and again\n")})
		}, "170"},
		{"its component names r188", func(t *testing.T) string {
			id := made(t, string(old))
			return publish(t, map[string]any{"id": id, "file_path": component(t, "// /a/_libs/three-188.js\n"+comp)})
		}, "188"},
		{"the address changed in the page, then its component published", func(t *testing.T) string {
			id := made(t, string(old))
			id = publish(t, map[string]any{"id": id, "edits": []any{edit("/a/_libs/three.js", "/a/_libs/three-188.js")}})
			return publish(t, map[string]any{"id": id, "file_path": component(t, comp)})
		}, "188"},
		{"a new component", func(t *testing.T) string {
			return publish(t, map[string]any{"title": "New", "file_path": component(t, comp)})
		}, "188"},
		{"one that had no three.js before", func(t *testing.T) string {
			id := made(t, strings.Replace(string(old), `  <script src="/a/_libs/three.js"></script>`+"\n", "", 1))
			return publish(t, map[string]any{"id": id, "file_path": component(t, comp)})
		}, "188"},
		{"a component over a page that imports r170 by its map", func(t *testing.T) string {
			id := made(t, `<!doctype html><script type="importmap">{"imports":{"three":"/a/_libs/esm-three.mjs"}}</script><script type="module">import { Scene } from "three"; new Scene();</script>`)
			return publish(t, map[string]any{"id": id, "file_path": component(t, comp)})
		}, "170"},
		{"a new component that asks for r170", func(t *testing.T) string {
			return publish(t, map[string]any{"title": "New", "file_path": component(t, "// /a/_libs/three.js\n"+comp)})
		}, "170"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if tag, imported := threeOn(t, h, c.id(t)); tag != c.want || imported != c.want {
				t.Errorf("three.js r%s by the tag and r%s by an import, want r%s", tag, imported, c.want)
			}
		})
	}

	// a page may ask for its import map as it runs, so the address older
	// pages have stays r170 too
	for path, want := range map[string]string{"importmap.json": "170", "importmap-three-188.json": "188"} {
		id := made(t, `<!doctype html><script type="importmap">`+pageGet(h, ArtifactLibsPath+path).Body.String()+`</script>`)
		if _, imported := threeOn(t, h, id); imported != want {
			t.Errorf("%s gives three.js r%s, want r%s", path, imported, want)
		}
	}
}

// The user's own three.js in _libs/ takes the place of magpie's on every
// page, a new one's address included, unless they keep a three-188.js too.
func TestOwnThreeIsOnEveryPage(t *testing.T) {
	h := artifacts(t)
	dir := filepath.Join(artifact.Dir(), "_libs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	keep := func(name, rev string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(`var THREE = { REVISION: "`+rev+`" };`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(old, now string) {
		t.Helper()
		for name, want := range map[string]string{"three.js": old, "three-188.js": now} {
			a, err := artifact.PublishPage(artifact.Publish{Title: "Three", Page: []byte(`<!doctype html><script src="/a/_libs/` + name + `"></script>`)})
			if err != nil {
				t.Fatal(err)
			}
			if rev, _ := threeOn(t, h, a.ID); rev != want {
				t.Errorf("%s is %q, want %q", name, rev, want)
			}
			for _, e := range artifact.LibManifest(ArtifactLibsPath, true) {
				if e.Name == name && (e.Source == "local") != strings.HasPrefix(want, "mine") {
					t.Errorf("the list says %s is %s, and it is %q", name, e.Source, want)
				}
			}
		}
	}
	check("170", "188")
	keep("three.js", "mine")
	check("mine", "mine")
	keep("three-188.js", "mine too")
	check("mine", "mine too")
	if err := os.Remove(filepath.Join(dir, "three.js")); err != nil {
		t.Fatal(err)
	}
	check("170", "mine too")
}
