package artifact

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/MoeForge/moejs"
)

// threeSays runs the bundled three.js and says what js is there.
func threeSays(t *testing.T, js string, into any) {
	t.Helper()
	b, _, bundled, err := ReadLib("three.js", "/a/_libs/", false)
	if err != nil || !bundled {
		t.Fatalf("ReadLib(three.js): bundled %v, %v", bundled, err)
	}
	prog, err := moejs.CompileScript("three.js", string(b)+"\nJSON.stringify("+js+")")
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

// import { TorusGeometry } from "three" stopped the page: the shim had 22 of
// the library's names, and a name a module lacks is a syntax error.
func TestThreeModuleHasEveryName(t *testing.T) {
	sandbox(t)
	var names []string
	threeSays(t, "Object.keys(THREE)", &names)
	b, _, _, err := ReadLib("esm-three.mjs", "/a/_libs/", false)
	if err != nil {
		t.Fatal(err)
	}
	var has []string
	for line := range strings.Lines(string(b)) {
		if n, ok := strings.CutPrefix(line, "export const "); ok {
			has = append(has, strings.Fields(n)[0])
		}
	}
	for _, n := range names {
		if !slices.Contains(has, n) {
			t.Errorf("esm-three.mjs doesn't export %s", n)
		}
	}
	for _, n := range has {
		if !slices.Contains(names, n) {
			t.Errorf("esm-three.mjs exports %s, which the library doesn't have", n)
		}
	}
}
