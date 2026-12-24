package artifact

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// A shim (esm-lodash.mjs) loads its library's script (lodash.js) by a name of
// its own, so a shared page that imported a library had the shim there and
// got a 404 for the script. What is packed is what the page imports: its
// import map may name every library there is.
func TestShareCarriesWhatImportedLibrariesLoad(t *testing.T) {
	everyLib := `<script type="importmap">` + ImportMapJSON("") + `</script>`
	for _, c := range []struct {
		name  string
		page  string
		files map[string][]byte
		want  []string
	}{
		{name: "an import in the page", page: everyLib + `<script type="module">import { chunk } from "lodash"; chunk([1], 1);</script>`,
			want: []string{"lodash.js"}},
		{name: "with what it needs itself", page: everyLib + "<script type=\"module\">\nimport {\n  LineChart,\n  Line\n} from 'recharts';\n</script>",
			want: []string{"react.js", "recharts.js"}},
		{name: "minified, and only when asked for", page: everyLib + `<script type="module">import{parse}from"papaparse";const m=await import("katex");</script>`,
			want: []string{"katex.js", "papaparse.js"}},
		{name: "in a script beside the page", page: everyLib + `<script type="module" src="./js/app.js"></script>`,
			files: map[string][]byte{"js/app.js": []byte(`import * as d3 from "d3"; d3.select("p");`)},
			want:  []string{"d3.js"}},
		{name: "by a name of the page's own", page: `<script type="importmap">{"imports":{"low":"/a/_libs/esm-lodash.mjs","d3":"/a/_libs/esm-d3.mjs"}}</script><script type="module">import _ from "low";</script>`,
			want: []string{"lodash.js"}},
		{name: "by its path", page: `<script type="module">import mermaid from "/a/_libs/esm-mermaid.mjs";</script>`,
			want: []string{"mermaid.js"}},
		{name: "none imported", page: everyLib + `<p>lodash, "d3" and three</p><script type="module">import "./own.js";</script>`,
			files: map[string][]byte{"own.js": []byte("1")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			sandbox(t)
			site := newFakeSite(t)
			a, err := PublishPage(Publish{Title: "Imports", Page: []byte("<!doctype html><html><head></head><body>" + c.page + "</body></html>"), Files: c.files})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ShareLatest(context.Background(), a.ID); err != nil {
				t.Fatal(err)
			}
			_, got := site.only(t)
			var scripts []string
			for name, body := range got.files {
				if lib, ok := strings.CutPrefix(name, "_libs/"); ok && strings.HasSuffix(lib, ".js") {
					scripts = append(scripts, lib)
					if len(body) == 0 {
						t.Errorf("%s is empty", name)
					}
				}
			}
			slices.Sort(scripts)
			if !slices.Equal(scripts, c.want) {
				t.Errorf("shared with %q, want %q", scripts, c.want)
			}
		})
	}
}
