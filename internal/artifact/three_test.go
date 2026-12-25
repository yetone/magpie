package artifact

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/MoeForge/moejs"
)

// Every three.js magpie has: its file, its shim, its version.
var threes = []struct{ file, shim, rev string }{
	{"three.js", "esm-three.mjs", "170"},
	{"three-188.js", "esm-three-188.mjs", "188"},
}

// threeSays runs lib, a three.js, and says what js is there.
func threeSays(t *testing.T, lib []byte, js string, into any) {
	t.Helper()
	prog, err := moejs.CompileScript("three.js", string(lib)+"\nJSON.stringify("+js+")")
	if err != nil {
		t.Fatal(err)
	}
	v, err := moejs.NewRuntime(moejs.Options{}).RunScript(prog)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(v.String()), into); err != nil {
		t.Fatal(err)
	}
}

func threeLib(t *testing.T, name string) []byte {
	t.Helper()
	b, _, bundled, err := ReadLib(name, "/a/_libs/", false)
	if err != nil || !bundled {
		t.Fatalf("ReadLib(%s): bundled %v, %v", name, bundled, err)
	}
	return b
}

// The version the list of libraries, the licences and the guide give is the
// one a page reads from THREE.REVISION.
func TestThreeIsTheVersionItIsSaidToBe(t *testing.T) {
	sandbox(t)
	licences, err := os.ReadFile(filepath.Join("libs", "THIRD_PARTY_LICENSES.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, three := range threes {
		var rev string
		threeSays(t, threeLib(t, three.file), "THREE.REVISION", &rev)
		if rev != three.rev {
			t.Errorf("%s is r%s, want r%s", three.file, rev, three.rev)
		}
		var said bool
		for _, e := range LibManifest("/a/_libs/", false) {
			said = said || e.Name == three.file && e.Version == "0."+rev+".0" && strings.Contains(e.Description, "Three.js r"+rev+" ")
		}
		if !said {
			t.Errorf("the list of libraries doesn't say %s is r%s", three.file, rev)
		}
		if !strings.Contains(string(licences), "Three.js r"+rev+" ("+three.file+")") {
			t.Errorf("the licences don't say %s is r%s", three.file, rev)
		}
	}
	// the one for new pages, and what became of the other
	for _, want := range []string{"/a/_libs/three-188.js (Three.js r188)", "/a/_libs/importmap-three-188.json", "premultipliedAlpha: true", "LightProbe", "A page made with r170 has it at /a/_libs/three.js"} {
		if !strings.Contains(guideIntro, want) {
			t.Errorf("the guide doesn't say %q", want)
		}
	}
}

// import { TorusGeometry } from "three" stopped the page: the shim had 22 of
// the library's names, and a name a module lacks is a syntax error.
func TestThreeModuleHasEveryName(t *testing.T) {
	sandbox(t)
	for _, three := range threes {
		var names []string
		threeSays(t, threeLib(t, three.file), "Object.keys(THREE)", &names)
		shim := string(threeLib(t, three.shim))
		if !strings.Contains(shim, `__loadScript("`+three.file+`")`) {
			t.Errorf("%s doesn't load %s", three.shim, three.file)
		}
		var has []string
		for line := range strings.Lines(shim) {
			if n, ok := strings.CutPrefix(line, "export const "); ok {
				has = append(has, strings.Fields(n)[0])
			}
		}
		for _, n := range names {
			if !slices.Contains(has, n) {
				t.Errorf("%s doesn't export %s", three.shim, n)
			}
		}
		for _, n := range has {
			if !slices.Contains(names, n) {
				t.Errorf("%s exports %s, which the library doesn't have", three.shim, n)
			}
		}
	}
}

// A shared page has the three.js it has here: r170 for one made before r188
// came, whose tag or stored import map says so.
func TestSharedPageCarriesItsThree(t *testing.T) {
	old, err := os.ReadFile(filepath.Join("testdata", "three-r170-page.html"))
	if err != nil {
		t.Fatal(err)
	}
	const comp = `import * as THREE from "three"; export default function App() { return <p>{THREE.REVISION}</p>; }`
	wrap := func(before []byte) []byte {
		sandbox(t)
		page, err := WrapStandaloneJSX(t.Context(), "App.tsx", comp, "App", before)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	const module = `<script type="module">import { Scene } from "three"; new Scene();</script>`
	for _, c := range []struct {
		name string
		page []byte
		rev  string
	}{
		{"a component's page of before", old, "170"},
		{"it, published again", wrap(old), "170"},
		{"a new component", wrap(nil), "188"},
		{"an import by a map of before", []byte(`<!doctype html><script type="importmap">{"imports":{"three":"/a/_libs/esm-three.mjs"}}</script>` + module), "170"},
		{"an import by the map of now", []byte(`<!doctype html><script type="importmap">` + ImportMapJSON("") + `</script>` + module), "188"},
	} {
		t.Run(c.name, func(t *testing.T) {
			sandbox(t)
			site := newFakeSite(t)
			a, err := PublishPage(Publish{Title: "Three", Page: c.page})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ShareLatest(t.Context(), a.ID); err != nil {
				t.Fatal(err)
			}
			_, got := site.only(t)
			var revs []string
			for name, body := range got.files {
				if strings.HasPrefix(name, "_libs/three") {
					var rev string
					threeSays(t, []byte(body), "THREE.REVISION", &rev)
					revs = append(revs, rev)
				}
			}
			if !slices.Equal(revs, []string{c.rev}) {
				t.Errorf("shared with three.js %q, want r%s alone", revs, c.rev)
			}
			if p := string(got.files[Page]); strings.Contains(p, "/a/_libs/three") {
				t.Errorf("the shared page asks this computer for three.js:\n%s", p)
			}
		})
	}
}
