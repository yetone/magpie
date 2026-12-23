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
	jsxCacheMax       = 256
)

var (
	sucraseOnce   sync.Once
	sucraseProg   *moejs.Script
	sucraseLoadEr error

	jsxCacheMu sync.Mutex
	jsxCache   = map[string]string{}

	jsxOfflineImportRe = lazyre.New(`(?m)^[ \t]*import\s+([\s\S]*?)\s+from\s+["']([^"']+)["']\s*;?[ \t]*$`)
	jsxExportDefaultRe = lazyre.New(`(?m)^[ \t]*export[ \t]+default[ \t]+`)
	jsxNamedExportRe   = lazyre.New(`(?m)^[ \t]*export[ \t]+((?:async[ \t]+)?(?:function|const|let|var|class)\b)`)
	jsxAsAliasRe       = lazyre.New(`\b([A-Za-z_$][\w$]*)\s+as\s+([A-Za-z_$][\w$]*)\b`)
)

var offlineImportGlobals = map[string]string{
	"react":            "React",
	"react-dom":        "ReactDOM",
	"react-dom/client": "ReactDOM",
	"lucide-react":     "LucideReact",
	"lucide":           "lucide",
	"d3":               "d3",
	"three":            "THREE",
	"chart.js":         "Chart",
	"chart.js/auto":    "Chart",
	"katex":            "katex",
	"marked":           "marked",
	"mermaid":          "mermaid",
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
				return "const " + parts[2] + " = " + expr + ";"
			}
		}
		if brace := strings.IndexByte(clause, '{'); brace >= 0 {
			endBrace := strings.LastIndexByte(clause, '}')
			if endBrace > brace {
				before := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(clause[:brace]), ","))
				inside := strings.TrimSpace(clause[brace+1 : endBrace])
				var out []string
				if before != "" {
					out = append(out, "const "+before+" = "+expr+";")
				}
				if inside != "" {
					mapped := jsxAsAliasRe.ReplaceAllString(inside, "$1: $2")
					out = append(out, "const { "+mapped+" } = "+expr+";")
				}
				return strings.Join(out, " ")
			}
		}
		return "const " + clause + " = " + expr + ";"
	})
}

// TransformJSX compiles a .jsx, .tsx, or .ts source string into standard
// browser JavaScript (React.createElement classic runtime, TypeScript types
// stripped, offline library imports rewritten).
func TransformJSX(filename, src string) (string, error) {
	if len(src) > MaxPage {
		return "", fmt.Errorf("source exceeds %d bytes", MaxPage)
	}
	ext := strings.ToLower(filepath.Ext(filename))
	transforms := []string{"typescript", "jsx"}
	if ext == ".ts" {
		transforms = []string{"typescript"}
	}
	sum := sha256.Sum256([]byte(ext + "\x00" + src))
	key := hex.EncodeToString(sum[:])

	jsxCacheMu.Lock()
	if hit, ok := jsxCache[key]; ok {
		jsxCacheMu.Unlock()
		return hit, nil
	}
	jsxCacheMu.Unlock()

	prog, err := loadSucraseScript()
	if err != nil {
		return "", fmt.Errorf("failed to load embedded Sucrase compiler: %w", err)
	}

	pre := rewriteOfflineModuleImports(src)
	vm := moejs.NewRuntime(moejs.Options{MutableIntrinsics: true, MaxDynamicSource: -1, MemoryLimit: jsxCompileHeap})
	ctx, cancel := context.WithTimeout(context.Background(), jsxCompileTimeout)
	defer cancel()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-done:
		case <-ctx.Done():
			vm.Interrupt(ctx.Err())
		}
	}()

	if _, err := vm.RunScript(prog); err != nil {
		return "", fmt.Errorf("sucrase init error: %w", err)
	}
	srcJSON, _ := json.Marshal(pre)
	trJSON, _ := json.Marshal(transforms)
	callSrc := fmt.Sprintf(`Sucrase.transform(%s, { transforms: %s, jsxRuntime: "classic", production: true }).code`, string(srcJSON), string(trJSON))
	callProg, err := moejs.CompileScript("compile-jsx.js", callSrc)
	if err != nil {
		return "", err
	}
	val, err := vm.RunScript(callProg)
	if err != nil {
		return "", fmt.Errorf("JSX/TSX compile error in %s: %w", filename, err)
	}
	compiled := val.String()
	if compiled == "" && strings.TrimSpace(src) != "" {
		return "", errors.New("JSX/TSX compiler returned empty output")
	}

	jsxCacheMu.Lock()
	if len(jsxCache) >= jsxCacheMax {
		for k := range jsxCache {
			delete(jsxCache, k)
			break
		}
	}
	jsxCache[key] = compiled
	jsxCacheMu.Unlock()
	return compiled, nil
}

// WrapStandaloneJSX compiles a standalone React .jsx or .tsx component into a
// complete offline HTML5 artifact page wired with React 18, ReactDOM, Twind
// (Tailwind CSS), Lucide icons, and any additional offline libs imported by src.
func WrapStandaloneJSX(filename, src, title string) ([]byte, error) {
	// Capture default export into globalThis.__MagpieApp and strip remaining named exports
	// so the compiled component runs cleanly inside a classic <script> with zero CDN.
	adapted := jsxExportDefaultRe.ReplaceAllString(src, "globalThis.__MagpieApp = ")
	adapted = jsxNamedExportRe.ReplaceAllString(adapted, "$1")
	compiled, err := TransformJSX(filename, adapted)
	if err != nil {
		return nil, err
	}
	// Escape </script> inside inline JS safely.
	safeJS := strings.ReplaceAll(compiled, "</script>", `<\/script>`)
	safeJS = strings.ReplaceAll(safeJS, "</SCRIPT>", `<\/SCRIPT>`)

	if strings.TrimSpace(title) == "" {
		title = strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	}
	if title == "" {
		title = "React Artifact"
	}

	var extraHead strings.Builder
	low := strings.ToLower(src)
	if strings.Contains(low, `"d3"`) || strings.Contains(low, `'d3'`) || strings.Contains(src, "d3.") {
		extraHead.WriteString(`  <script src="/a/_libs/d3.js"></script>` + "\n")
	}
	if strings.Contains(low, `"three"`) || strings.Contains(low, `'three'`) || strings.Contains(src, "THREE.") {
		extraHead.WriteString(`  <script src="/a/_libs/three.js"></script>` + "\n")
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

	page := fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>%s</title>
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
`, html.EscapeString(title), extraHead.String(), safeJS)

	return []byte(page), nil
}
