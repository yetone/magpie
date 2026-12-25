package artifact

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moejs"

	"github.com/yetone/magpie/internal/lazyre"
)

// Server-side JSX/TSX/TypeScript transpilation powered by our embedded MIT
// Sucrase compiler running inside an in-process moejs VM (zero external tools,
// zero CDN). Results are content-hashed and cached in memory.

const (
	jsxCompileTimeout = 8 * time.Second
	jsxCompileHeap    = 64 << 20
	// MaxScriptSource is the most a .jsx, .tsx or .ts file may hold to be
	// compiled.
	MaxScriptSource = 2 << 20
	jsxCacheMax     = 256
	jsxCacheBytes   = 32 << 20
	jsxCacheOne     = 8 << 20
)

// jsxTurns has a place for each compile that runs: one takes a core for up to
// jsxCompileTimeout and jsxCompileHeap of memory, and a page may ask for any
// number of its files at once, and leave before they are done.
var jsxTurns = make(chan struct{}, 2)

// takeJSXTurn waits for one of jsxTurns' places, at most endpointTimeout.
func takeJSXTurn(ctx context.Context) (func(), error) {
	ctx, cancel := context.WithTimeout(ctx, endpointTimeout)
	defer cancel()
	select {
	case jsxTurns <- struct{}{}:
		return func() { <-jsxTurns }, nil
	case <-ctx.Done():
		return nil, errors.New("too many scripts of artifacts are being compiled; try again")
	}
}

// jsxResult is a source's compiled code, or why it doesn't compile: known
// till until when that was the time it took, for good (zero) otherwise.
type jsxResult struct {
	code  string
	err   error
	until time.Time
}

var (
	sucraseOnce   sync.Once
	sucraseProg   *moejs.Script
	sucraseLoadEr error

	jsxCacheMu   sync.Mutex
	jsxCache     = map[string]jsxResult{}
	jsxCacheHeld int // the bytes of jsxCache's code

	jsxOfflineImportRe = lazyre.New(`(?m)^[ \t]*import\s+([\s\S]*?)\s+from\s+["']([^"']+)["']\s*;?[ \t]*$`)
	jsxExportDefaultRe = lazyre.New(`(?m)^[ \t]*export[ \t]+default[ \t]+`)
	jsxNamedExportRe   = lazyre.New(`(?m)^[ \t]*export[ \t]+((?:async[ \t]+)?(?:function|const|let|var|class)\b)`)
	jsxScriptEndRe     = lazyre.New(`(?i)</(script)`)
	jsxAsAliasRe       = lazyre.New(`\b([A-Za-z_$][\w$]*)\s+as\s+([A-Za-z_$][\w$]*)\b`)
)

var offlineImportGlobals = map[string]string{
	"react":            "React",
	"react-dom":        "ReactDOM",
	"react-dom/client": "ReactDOM",
	"lucide-react":     "LucideReact",
	"lucide":           "lucide",
	"recharts":         "Recharts",
	"papaparse":        "Papa",
	"lodash":           "_",
	"d3":               "d3",
	"three":            "THREE",
	"chart.js":         "Chart",
	"chart.js/auto":    "Chart",
	"katex":            "katex",
	"marked":           "marked",
	"mermaid":          "mermaid",
	"pele":             "pele",
}

// offlineImportWord is what declares an offline library's global under the
// name local. pele.js declares its own with a top-level var, which a const
// of the same name in another script can't follow ("already declared").
func offlineImportWord(local, glob string) string {
	if local == glob && glob == "pele" {
		return "var "
	}
	return "const "
}

// IsTranspilableScript reports whether path is a .jsx, .tsx, or .ts script
// (excluding .d.ts type declarations) that Magpie compiles to browser JS.
func IsTranspilableScript(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if strings.HasSuffix(low, ".d.ts") {
		return false
	}
	ext := filepath.Ext(low)
	return ext == ".jsx" || ext == ".tsx" || ext == ".ts"
}

func loadSucraseScript() (*moejs.Script, error) {
	sucraseOnce.Do(func() {
		gz, err := bundledLibsFS.ReadFile("libs/jsx.js.gz")
		if err != nil {
			sucraseLoadEr = err
			return
		}
		gr, err := gzip.NewReader(bytes.NewReader(gz))
		if err != nil {
			sucraseLoadEr = err
			return
		}
		defer gr.Close()
		raw, err := io.ReadAll(gr)
		if err != nil {
			sucraseLoadEr = err
			return
		}
		sucraseProg, sucraseLoadEr = moejs.CompileScript("sucrase.min.js", string(raw))
	})
	return sucraseProg, sucraseLoadEr
}

// rewriteOfflineModuleImports turns bare imports of Magpie's offline bundled
// libraries ("react", "lucide-react", "d3", "three", etc.) into globalThis
// destructuring so Claude-style React/TSX files work with zero bundler or CDN.
func rewriteOfflineModuleImports(code string) string {
	return jsxOfflineImportRe.ReplaceAllStringFunc(code, func(match string) string {
		sub := jsxOfflineImportRe.FindStringSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		clause, spec := strings.TrimSpace(sub[1]), strings.TrimSpace(sub[2])
		glob, ok := offlineImportGlobals[spec]
		if !ok {
			return match
		}
		expr := "(globalThis." + glob + " || {})"
		if strings.HasPrefix(clause, "*") {
			parts := strings.Fields(clause)
			if len(parts) == 3 && parts[1] == "as" {
				return offlineImportWord(parts[2], glob) + parts[2] + " = " + expr + ";"
			}
		}
		if brace := strings.IndexByte(clause, '{'); brace >= 0 {
			endBrace := strings.LastIndexByte(clause, '}')
			if endBrace > brace {
				before := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(clause[:brace]), ","))
				inside := strings.TrimSpace(clause[brace+1 : endBrace])
				var out []string
				if before != "" {
					out = append(out, offlineImportWord(before, glob)+before+" = "+expr+";")
				}
				if inside != "" {
					mapped := jsxAsAliasRe.ReplaceAllString(inside, "$1: $2")
					out = append(out, "const { "+mapped+" } = "+expr+";")
				}
				return strings.Join(out, " ")
			}
		}
		return offlineImportWord(clause, glob) + clause + " = " + expr + ";"
	})
}

func jsxCached(key string) (jsxResult, bool) {
	jsxCacheMu.Lock()
	defer jsxCacheMu.Unlock()
	hit, ok := jsxCache[key]
	if ok && !hit.until.IsZero() && time.Now().After(hit.until) {
		return jsxResult{}, false
	}
	return hit, ok
}

func jsxKeep(key string, res jsxResult) {
	if len(res.code) > jsxCacheOne {
		return
	}
	jsxCacheMu.Lock()
	defer jsxCacheMu.Unlock()
	drop := func(k string) {
		jsxCacheHeld -= len(jsxCache[k].code)
		delete(jsxCache, k)
	}
	drop(key)
	for k := range jsxCache {
		if len(jsxCache) < jsxCacheMax && jsxCacheHeld+len(res.code) <= jsxCacheBytes {
			break
		}
		drop(k)
	}
	jsxCache[key] = res
	jsxCacheHeld += len(res.code)
}

// TransformJSX compiles a .jsx, .tsx, or .ts source string into standard
// browser JavaScript (React.createElement classic runtime, TypeScript types
// stripped, offline library imports rewritten). It stops when ctx ends.
func TransformJSX(ctx context.Context, filename, src string) (string, error) {
	if len(src) > MaxScriptSource {
		return "", fmt.Errorf("a script to compile is at most %d MiB", MaxScriptSource>>20)
	}
	ext := strings.ToLower(filepath.Ext(filename))
	transforms := []string{"typescript", "jsx"}
	if ext == ".ts" {
		transforms = []string{"typescript"}
	}
	sum := sha256.Sum256([]byte(ext + "\x00" + src))
	key := hex.EncodeToString(sum[:])
	if hit, ok := jsxCached(key); ok {
		return hit.code, hit.err
	}
	done, err := takeJSXTurn(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	// another request may have compiled it while this one waited
	if hit, ok := jsxCached(key); ok {
		return hit.code, hit.err
	}
	cctx, cancel := context.WithTimeout(ctx, jsxCompileTimeout)
	defer cancel()
	code, refused, err := compileJSX(cctx, filename, src, transforms)
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err() // whoever asked left: nothing learned
	case err == nil, refused && cctx.Err() == nil:
		jsxKeep(key, jsxResult{code: code, err: err})
	case refused:
		jsxKeep(key, jsxResult{err: err, until: time.Now().Add(time.Minute)})
	}
	return code, err
}

// compileJSX runs Sucrase over src. refused: the source is why it failed.
func compileJSX(ctx context.Context, filename, src string, transforms []string) (code string, refused bool, err error) {
	prog, err := loadSucraseScript()
	if err != nil {
		return "", false, fmt.Errorf("failed to load embedded Sucrase compiler: %w", err)
	}
	pre := rewriteOfflineModuleImports(src)
	vm := moejs.NewRuntime(moejs.Options{MutableIntrinsics: true, MaxDynamicSource: -1, MemoryLimit: jsxCompileHeap})
	stop := context.AfterFunc(ctx, func() { vm.Interrupt(ctx.Err()) })
	defer stop()

	if _, err := vm.RunScript(prog); err != nil {
		return "", false, fmt.Errorf("sucrase init error: %w", err)
	}
	srcJSON, _ := json.Marshal(pre)
	trJSON, _ := json.Marshal(transforms)
	callSrc := fmt.Sprintf(`Sucrase.transform(%s, { transforms: %s, jsxRuntime: "classic", production: true }).code`, string(srcJSON), string(trJSON))
	callProg, err := moejs.CompileScript("compile-jsx.js", callSrc)
	if err != nil {
		return "", true, err
	}
	val, err := vm.RunScript(callProg)
	if err != nil {
		return "", true, fmt.Errorf("JSX/TSX compile error in %s: %w", filename, err)
	}
	compiled := val.String()
	if compiled == "" && strings.TrimSpace(src) != "" {
		return "", true, errors.New("JSX/TSX compiler returned empty output")
	}
	return compiled, false, nil
}

// loadsThree170 reports whether page has three.js r170, by a tag or by an
// import: a component's page has the shim in its import map with no three.js.
func loadsThree170(page []byte) bool {
	return bytes.Contains(page, []byte("/a/_libs/"+three170)) || slices.Contains(sharedShimScripts([][]byte{page}), three170)
}

// WrapStandaloneJSX compiles a standalone React .jsx or .tsx component into a
// complete offline HTML5 artifact page wired with React 18, ReactDOM, Twind
// (Tailwind CSS), Lucide icons, and any additional offline libs imported by src.
// before is the page it takes the place of, nil for a new artifact: one that
// loads three.js r170 keeps it.
func WrapStandaloneJSX(ctx context.Context, filename, src, title string, before []byte) ([]byte, error) {
	// Capture default export into globalThis.__MagpieApp and strip remaining named exports
	// so the compiled component runs cleanly inside a classic <script> with zero CDN.
	adapted := jsxExportDefaultRe.ReplaceAllString(src, "globalThis.__MagpieApp = ")
	adapted = jsxNamedExportRe.ReplaceAllString(adapted, "$1")
	compiled, err := TransformJSX(ctx, filename, adapted)
	if err != nil {
		return nil, err
	}
	// Text in the component never ends the script it is in: a browser takes
	// </script in any case, with anything after it, and reads on past the
	// script's end after <!--.
	safeJS := jsxScriptEndRe.ReplaceAllString(compiled, `<\/$1`)
	safeJS = strings.ReplaceAll(safeJS, "<!--", `\x3c!--`)

	if strings.TrimSpace(title) == "" {
		title = strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	}
	if title == "" {
		title = "React Artifact"
	}

	// the address in the component is its author's word; without one, the
	// page's stays
	three := three188
	if !strings.Contains(src, "/a/_libs/"+three188) && (strings.Contains(src, "/a/_libs/"+three170) || loadsThree170(before)) {
		three = three170
	}

	var extraHead strings.Builder
	low := strings.ToLower(src)
	if strings.Contains(low, `"d3"`) || strings.Contains(low, `'d3'`) || strings.Contains(src, "d3.") {
		extraHead.WriteString(`  <script src="/a/_libs/d3.js"></script>` + "\n")
	}
	if strings.Contains(low, `"three"`) || strings.Contains(low, `'three'`) || strings.Contains(src, "THREE.") {
		extraHead.WriteString(`  <script src="/a/_libs/` + three + `"></script>` + "\n")
	}
	if strings.Contains(low, `"chart.js`) || strings.Contains(low, `'chart.js`) || strings.Contains(src, "new Chart(") {
		extraHead.WriteString(`  <script src="/a/_libs/chart.js"></script>` + "\n")
	}
	if strings.Contains(low, `"katex"`) || strings.Contains(low, `'katex'`) || strings.Contains(src, "katex.") {
		extraHead.WriteString(`  <link rel="stylesheet" href="/a/_libs/katex.css">` + "\n")
		extraHead.WriteString(`  <script src="/a/_libs/katex.js"></script>` + "\n")
	}
	if strings.Contains(low, `"marked"`) || strings.Contains(low, `'marked'`) {
		extraHead.WriteString(`  <script src="/a/_libs/marked.js"></script>` + "\n")
	}
	if strings.Contains(low, `"mermaid"`) || strings.Contains(low, `'mermaid'`) {
		extraHead.WriteString(`  <script src="/a/_libs/mermaid.js"></script>` + "\n")
	}
	if strings.Contains(low, `"pele"`) || strings.Contains(low, `'pele'`) {
		extraHead.WriteString(`  <script src="/a/_libs/pele.js"></script>` + "\n")
	}
	if strings.Contains(low, `"recharts"`) || strings.Contains(low, `'recharts'`) || strings.Contains(src, "Recharts.") {
		extraHead.WriteString(`  <script src="/a/_libs/recharts.js"></script>` + "\n")
	}
	if strings.Contains(low, `"papaparse"`) || strings.Contains(low, `'papaparse'`) || strings.Contains(src, "Papa.") {
		extraHead.WriteString(`  <script src="/a/_libs/papaparse.js"></script>` + "\n")
	}
	if strings.Contains(low, `"lodash"`) || strings.Contains(low, `'lodash'`) {
		extraHead.WriteString(`  <script src="/a/_libs/lodash.js"></script>` + "\n")
	}

	page := fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>%s</title>
  <script type="importmap">%s</script>
  <link rel="stylesheet" href="/a/_libs/fonts.css">
  <script src="/a/_libs/tailwind.js"></script>
  <script src="/a/_libs/react.js"></script>
  <script src="/a/_libs/react-dom.js"></script>
  <script src="/a/_libs/lucide.js"></script>
  <script src="/a/_libs/jsx.js"></script>
%s  <style>
    html, body { margin: 0; padding: 0; font-family: 'Inter', system-ui, -apple-system, sans-serif; }
    [data-theme="dark"] body { background: #0f172a; color: #f1f5f9; }
  </style>
</head>
<body>
  <div id="root"></div>
  <script>
  ;(function () {
%s
  })();
  ;(function () {
    var R = window.React, RD = window.ReactDOM;
    var App = window.__MagpieApp || (typeof App !== "undefined" ? App : null);
    var rootEl = document.getElementById("root");
    if (!R || !RD || !rootEl) return;
    if (!App) {
      rootEl.innerHTML = '<pre style="padding:16px;color:#b91c1c">No default React component exported.</pre>';
      return;
    }
    class ErrorBoundary extends R.Component {
      constructor(p) { super(p); this.state = { err: null }; }
      static getDerivedStateFromError(err) { return { err: err }; }
      render() {
        if (this.state.err) {
          return R.createElement("pre", { style: { padding: "16px", color: "#b91c1c", whiteSpace: "pre-wrap" } }, String(this.state.err && this.state.err.stack || this.state.err));
        }
        return this.props.children;
      }
    }
    var root = RD.createRoot ? RD.createRoot(rootEl) : null;
    var el = R.createElement(ErrorBoundary, null, R.createElement(App, null));
    if (root) root.render(el);
    else if (RD.render) RD.render(el, rootEl);
  })();
  </script>
</body>
</html>
`, html.EscapeString(title), importMapJSON("/a/_libs/", three), extraHead.String(), safeJS)

	return []byte(page), nil
}
