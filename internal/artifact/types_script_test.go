package artifact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/MoeForge/moejs"
)

// A starter's title and description stand in its script too. Whatever they
// say is said there as text: none of it runs, and none of it breaks the page.
func TestTypeStarterTitleIsTextInScripts(t *testing.T) {
	for _, s := range []string{
		"${globalThis.ran = 1}",
		"`+(globalThis.ran = 1)+`",
		`"+(globalThis.ran = 1)+"`,
		`C:\new\`,
		"two\nlines\u2028and more",
		"</script><script>ran = 1</script>",
		"Tom & Jerry's <best> {{DESC}} {{TITLE_JS}}",
	} {
		title, desc := s+"1", s+"2"
		for id, in := range map[string]struct{ from, to, said string }{
			"docs":   {"const DEFAULT_MD = ", "`;\n", `DEFAULT_MD.slice(2).split("\n\n## Overview")[0]`},
			"design": {"let nodes = [", "];\n", `nodes[0].text + "\n\n" + nodes[1].text`},
			"slides": {"const DEFAULT_SLIDES = [", "];\n", `DEFAULT_SLIDES[0].title + "\n\n" + DEFAULT_SLIDES[0].body`},
		} {
			tp, ok := ArtifactTypeByID(id)
			if !ok {
				t.Fatalf("no type %q", id)
			}
			_, js, ok := strings.Cut(string(RenderTypeStarter(tp, title, desc)), in.from)
			if !ok {
				t.Fatalf("%s: no %q in the page", id, in.from)
			}
			js, _, _ = strings.Cut(js, "</script>") // where a browser ends it
			js, _, ok = strings.Cut(js, in.to)
			if !ok {
				t.Errorf("%s: %q ends the page's script early", id, s)
				continue
			}
			prog, err := moejs.CompileScript(id, in.from+js+in.to+
				`JSON.stringify([`+in.said+`, typeof globalThis.ran])`)
			if err != nil {
				t.Errorf("%s: %q breaks the page's script: %v", id, s, err)
				continue
			}
			v, err := moejs.NewRuntime(moejs.Options{}).RunScript(prog)
			if err != nil {
				t.Errorf("%s: %q breaks the page's script: %v", id, s, err)
				continue
			}
			var got [2]string
			if err := json.Unmarshal([]byte(v.String()), &got); err != nil {
				t.Fatal(err)
			}
			if want := title + "\n\n" + desc; got[0] != want {
				t.Errorf("%s: the page's script says %q, not %q", id, got[0], want)
			}
			if got[1] != "undefined" {
				t.Errorf("%s: %q ran", id, s)
			}
		}
	}
}
