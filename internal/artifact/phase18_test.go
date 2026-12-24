package artifact

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestPhase18ShareBundlesOfflineLibsTransitivelyAndTranspilesJSX(t *testing.T) {
	sandbox(t)
	site := newFakeSite(t)
	page := `<!doctype html><html><head>
<link rel="stylesheet" href="/a/_libs/fonts.css">
<script src="/a/_libs/react.js"></script>
<script src="/a/_libs/react-dom.js"></script>
</head><body><div id="root"></div><script src="./app.tsx"></script></body></html>`
	appTSX := `const greeting: string = "Hello Shared TSX";
const App = () => <div className="hi">{greeting}</div>;
window.__App = App;`

	a, err := PublishPage(Publish{
		Title: "Shared TSX App",
		Page:  []byte(page),
		Files: map[string][]byte{
			"app.tsx":     []byte(appTSX),
			"sub/util.js": []byte(`const url = "/a/_libs/react.js";`),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ShareLatest(context.Background(), a.ID); err != nil {
		t.Fatal(err)
	}
	_, got := site.only(t)

	// 1. Offline libraries and transitive woff2 fonts from fonts.css must be bundled.
	for _, wantFile := range []string{
		"_libs/react.js",
		"_libs/react-dom.js",
		"_libs/fonts.css",
		"_libs/inter.woff2",
		"_libs/dm-sans.woff2",
		"_libs/space-grotesk.woff2",
	} {
		if len(got.files[wantFile]) == 0 {
			t.Fatalf("expected bundled file %q in share upload, got files: %v", wantFile, phase18MapKeys(got.files))
		}
	}

	// 2. HTML, nested JS, and _libs/fonts.css must rewrite /a/_libs/ to relative paths.
	idxHTML := string(got.files[Page])
	if strings.Contains(idxHTML, "/a/_libs/react.js") || !strings.Contains(idxHTML, "./_libs/react.js") {
		t.Fatalf("index.html did not rewrite /a/_libs/react.js -> ./_libs/react.js:\n%s", idxHTML)
	}
	if strings.Contains(idxHTML, "/a/_libs/fonts.css") || !strings.Contains(idxHTML, "./_libs/fonts.css") {
		t.Fatalf("index.html did not rewrite /a/_libs/fonts.css -> ./_libs/fonts.css:\n%s", idxHTML)
	}
	fontsCSS := string(got.files["_libs/fonts.css"])
	if strings.Contains(fontsCSS, "/a/_libs/inter.woff2") || !strings.Contains(fontsCSS, "./inter.woff2") {
		t.Fatalf("_libs/fonts.css did not rewrite font url -> ./inter.woff2:\n%s", fontsCSS)
	}
	subJS := string(got.files["sub/util.js"])
	if !strings.Contains(subJS, "../_libs/react.js") {
		t.Fatalf("nested sub/util.js did not rewrite /a/_libs/react.js -> ../_libs/react.js: %s", subJS)
	}

	// 3. Supporting .tsx file must be pre-transpiled to browser-runnable JS.
	compiledTSX := string(got.files["app.tsx"])
	if strings.Contains(compiledTSX, ": string") || strings.Contains(compiledTSX, "<div") {
		t.Fatalf("app.tsx was not transpiled before sharing:\n%s", compiledTSX)
	}
	if !strings.Contains(compiledTSX, "createElement") || !strings.Contains(compiledTSX, "Hello Shared TSX") {
		t.Fatalf("transpiled app.tsx missing expected React.createElement output:\n%s", compiledTSX)
	}
}

func TestPhase18SharedRuntimeReadsAndOptInSample(t *testing.T) {
	vDefault := &Version{
		Capabilities: Capabilities{
			"db":     json.RawMessage(`{}`),
			"sample": json.RawMessage(`{}`),
			"reads":  json.RawMessage(`{"sources":{"local":"abcdefghijklmnopqrstuvwxyz"}}`),
		},
	}
	rtDef := SharedRuntime(vDefault)
	if rtDef.Caps["sample"] != nil {
		t.Fatalf("default sample must not be forwarded to shared runtime: %v", rtDef.Caps)
	}
	if rtDef.Caps["reads"] != nil {
		t.Fatalf("local 26-char artifact id must not be leaked in shared reads: %v", rtDef.Caps)
	}

	vShared := &Version{
		Capabilities: Capabilities{
			"sample": json.RawMessage(`{"shared":true}`),
			"reads":  json.RawMessage(`{"sources":{"catalog":"https://magpieusercontent.com/a/abcdefghijklmnop","secretLocal":"abcdefghijklmnopqrstuvwxyz"}}`),
		},
	}
	rtSh := SharedRuntime(vShared)
	if rtSh.Caps["sample"] == nil {
		t.Fatalf("opt-in shared sample should be forwarded: %v", rtSh.Caps)
	}
	readsCap, ok := rtSh.Caps["reads"].(map[string]any)
	if !ok {
		t.Fatalf("expected sanitized reads capability, got %#v", rtSh.Caps["reads"])
	}
	sources, ok := readsCap["sources"].(map[string]string)
	if !ok || sources["catalog"] != "abcdefghijklmnop" || sources["secretLocal"] != "" || len(sources) != 1 {
		t.Fatalf("expected only public 16-char share ID in reads.sources, got %#v", readsCap["sources"])
	}
}

func phase18MapKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
