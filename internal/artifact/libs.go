package artifact

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Offline bundled libraries and web fonts served at /a/_libs/{name} so
// artifact pages can render charts, data grids, Mermaid diagrams, Markdown,
// and modern typography with zero external CDN dependency. Large JS/CSS
// bundles are embedded gzip-compressed (*.gz) and transparently decompressed
// (memoized) when served. Users or tools may place overriding files under
// ~/.magpie/artifacts/_libs/.

//go:embed libs/*.gz libs/*.css libs/*.woff2
var bundledLibsFS embed.FS

// markedSafe is added to marked.js as it is served: Marked itself passes raw
// HTML and any link through, and what a page renders is often another
// viewer's or a model's text.
//
//go:embed marked_safe.js
var markedSafe []byte

// jsxRunner is appended to jsx.js (Sucrase) as it is served, giving pages
// window.MagpieJSX, window.LucideReact, and automatic <script type="text/tsx"> execution.
//
//go:embed jsx_runner.js
var jsxRunner []byte

var decompressedLibCache sync.Map // canonical name -> []byte

// LibEntry describes one offline library or font served under /a/_libs/.
type LibEntry struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	Source      string `json:"source"` // "bundled" or "local"
	Version     string `json:"version,omitempty"`
	Global      string `json:"global,omitempty"`
	Description string `json:"description,omitempty"`
}

// The two three.js: a page keeps the one it was made with, since what r188
// draws isn't all what r170 drew. A page made before r188 came names
// three.js, in a tag or by the import map stored in it, so that address stays
// r170; a new page names three-188.js.
const (
	three170 = "three.js"
	three188 = "three-188.js"
)

// newImportMap is the import map a new page takes; importmap.json is asked
// for by older pages too, and gives them r170.
const newImportMap = "importmap-three-188.json"

var bundledLibMeta = map[string]struct{ version, global, desc string }{
	"chart.js":            {"4.5.0", "Chart / MagpieChart", "Full Chart.js 4.5.0 UMD (bar, line, pie, doughnut, radar, polarArea, scatter, bubble)"},
	"d3.js":               {"7.9.0", "d3", "Full D3 7.9.0 data visualization library (scales, shapes, layouts, transitions, SVG)"},
	"grid.js":             {"5.0.2", "gridjs / MagpieGrid", "Full Grid.js 5.0.2 UMD plus MagpieGrid sortable/filterable CSV table wrapper"},
	"grid.css":            {"5.0.2", "", "Grid.js 5.0.2 mermaid theme stylesheet"},
	"jsx.js":              {"3.35.0", "Sucrase / MagpieJSX / LucideReact", "Sucrase 3.35.0 JSX/TSX/TypeScript compiler plus auto-runner for <script type='text/tsx|text/jsx|text/babel'> and LucideReact icon proxy"},
	"katex.js":            {"0.16.21", "katex", "Full KaTeX 0.16.21 LaTeX math renderer"},
	"katex.css":           {"0.16.21", "", "KaTeX 0.16.21 offline stylesheet (zero external font fetches)"},
	"lucide.js":           {"0.469.0", "lucide", "Full Lucide 0.469.0 UMD icon set (1500+ SVG icons)"},
	"lodash.js":           {"4.17.21", "_", "Full Lodash 4.17.21 utility library (collections, objects, debounce, throttle, deep clone)"},
	"mermaid.js":          {"11.17.2", "mermaid / MagpieMermaid", "Full Mermaid 11.17.2 diagram renderer (flowchart, sequence, gantt, class, state, ER, mindmap, timeline)"},
	"pele.js":             {"1.13.0", "pele", "Full Pele 1.13.0, draws Mermaid's diagram text to an SVG string at once: pele.render(text).svg, or pele.mount(element, text)"},
	"marked.js":           {"15.0.12", "marked / MagpieMarked", "Full Marked 15.0.12 GFM Markdown parser, safe for text from others: raw HTML comes out as text (bare tags such as <br> aside), a javascript: link as its text"},
	"papaparse.js":        {"5.5.2", "Papa", "Full PapaParse 5.5.2 RFC 4180 CSV parser & serializer"},
	"react.js":            {"18.3.1", "React", "React 18.3.1 production UMD"},
	"react-dom.js":        {"18.3.1", "ReactDOM", "ReactDOM 18.3.1 production UMD (createRoot / render)"},
	"recharts.js":         {"2.15.1", "Recharts", "Full Recharts 2.15.1 React declarative charts UMD (with bundled PropTypes 15.8.1)"},
	"tailwind.js":         {"1.0.8", "twind", "Twind 1.0.8 live Tailwind CSS v3 utility compiler (zero CDN)"},
	three170:              {"0.170.0", "THREE", "Full Three.js r170 WebGL 3D graphics engine, for the pages made with it"},
	three188:              {"0.188.0", "THREE", "Full Three.js r188 WebGL 3D graphics engine"},
	"fonts.css":           {"1.0", "", "Offline @font-face declarations for Inter, DM Sans, and Space Grotesk"},
	"inter.woff2":         {"4.0", "", "Inter variable webfont (SIL OFL 1.1)"},
	"dm-sans.woff2":       {"4.0", "", "DM Sans variable webfont (SIL OFL 1.1)"},
	"space-grotesk.woff2": {"2.0", "", "Space Grotesk variable webfont (SIL OFL 1.1)"},
}

func cleanLibName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 128 || strings.ContainsAny(name, `/\:`+"\x00") || strings.HasPrefix(name, ".") || name == ".." {
		return "", false
	}
	return name, true
}

func libContentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json", ".map":
		return "application/json; charset=utf-8"
	case ".wasm":
		return "application/wasm"
	case ".svg":
		return "image/svg+xml"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	default:
		return "application/octet-stream"
	}
}

func readBundledLibBytes(canonical string) ([]byte, error) {
	if cached, ok := decompressedLibCache.Load(canonical); ok {
		return cached.([]byte), nil
	}
	// Prefer exact uncompressed file (e.g. .woff2, fonts.css), then .gz twin.
	if b, err := bundledLibsFS.ReadFile("libs/" + canonical); err == nil {
		return b, nil
	}
	gz, err := bundledLibsFS.ReadFile("libs/" + canonical + ".gz")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	gr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	raw, err := io.ReadAll(gr)
	if err != nil {
		return nil, err
	}
	if canonical == "marked.js" {
		raw = append(raw, markedSafe...)
	} else if canonical == "jsx.js" {
		raw = append(raw, jsxRunner...)
	}
	decompressedLibCache.Store(canonical, raw)
	return raw, nil
}

// MermaidGz is the bundled mermaid.js, still gzipped, never the user's own
// in ~/.magpie/artifacts/_libs/: the window draws a README's diagrams with it.
func MermaidGz() ([]byte, error) { return bundledLibsFS.ReadFile("libs/mermaid.js.gz") }

// LibManifest returns the sorted list of available offline libraries and fonts;
// mine: with the user's own, in ~/.magpie/artifacts/_libs/, which take
// precedence over bundled.
func LibManifest(prefix string, mine bool) []LibEntry {
	byName := map[string]LibEntry{}
	if ents, err := bundledLibsFS.ReadDir("libs"); err == nil {
		for _, e := range ents {
			if e.IsDir() {
				continue
			}
			rawName := e.Name()
			canon := strings.TrimSuffix(rawName, ".gz")
			var sz int64
			if strings.HasSuffix(rawName, ".gz") {
				if raw, err := readBundledLibBytes(canon); err == nil {
					sz = int64(len(raw))
				}
			} else if fi, err := e.Info(); err == nil {
				sz = fi.Size()
			}
			m := bundledLibMeta[canon]
			byName[canon] = LibEntry{
				Name:        canon,
				URL:         prefix + canon,
				ContentType: libContentType(canon),
				Size:        sz,
				Source:      "bundled",
				Version:     m.version,
				Global:      m.global,
				Description: m.desc,
			}
		}
	}
	var ents []os.DirEntry
	if mine {
		ents, _ = os.ReadDir(filepath.Join(Dir(), "_libs"))
	}
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		name, ok := cleanLibName(e.Name())
		if !ok || name == "manifest.json" {
			continue
		}
		fi, err := e.Info()
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		prev := byName[name]
		byName[name] = LibEntry{
			Name:        name,
			URL:         prefix + name,
			ContentType: libContentType(name),
			Size:        fi.Size(),
			Source:      "local",
			Version:     prev.Version,
			Global:      prev.Global,
			Description: prev.Description,
		}
	}
	if own, e := byName[three170], byName[three188]; own.Source == "local" && e.Source != "local" {
		e.Source, e.Size = own.Source, own.Size // as ReadLib serves it
		byName[three188] = e
	}
	out := make([]LibEntry, 0, len(byName))
	for _, e := range byName {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ReadLib returns the bytes, content-type, and whether the file came from the
// bundled embed (cacheable) for library name under /a/_libs/; mine: the
// manifest lists the user's own files too.
func ReadLib(name, prefix string, mine bool) (data []byte, contentType string, bundled bool, err error) {
	clean, ok := cleanLibName(name)
	if !ok {
		return nil, "", false, ErrNotFound
	}
	if clean == "manifest.json" {
		b, merr := json.MarshalIndent(map[string]any{"libraries": LibManifest(prefix, mine)}, "", "  ")
		return b, "application/json; charset=utf-8", false, merr
	}
	if clean == "importmap.json" {
		return []byte(importMapJSON(prefix, three170)), "application/json; charset=utf-8", true, nil
	}
	if clean == newImportMap {
		return []byte(ImportMapJSON(prefix)), "application/json; charset=utf-8", true, nil
	}
	if esmBytes, ok := readVirtualESMLib(clean); ok {
		return esmBytes, "text/javascript; charset=utf-8", true, nil
	}
	// Check local user overrides in ~/.magpie/artifacts/_libs/<name> first.
	own := []string{clean}
	if clean == three188 {
		own = append(own, three170) // the user's three.js is for new pages too
	}
	for _, name := range own {
		localPath := filepath.Join(Dir(), "_libs", name)
		if fi, serr := os.Stat(localPath); serr == nil && fi.Mode().IsRegular() && fi.Size() <= MaxPage {
			b, rerr := os.ReadFile(localPath)
			if rerr != nil {
				return nil, "", false, rerr
			}
			return b, libContentType(clean), false, nil
		}
	}
	// Fall back to embedded bundled library or font.
	b, rerr := readBundledLibBytes(clean)
	if rerr != nil {
		return nil, "", false, rerr
	}
	return b, libContentType(clean), true, nil
}

// BundledLibNames returns the sorted canonical filenames embedded in libs/.
func BundledLibNames() []string {
	ents, err := bundledLibsFS.ReadDir("libs")
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(ents))
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		names = append(names, strings.TrimSuffix(e.Name(), ".gz"))
	}
	slices.Sort(names)
	return names
}

type esmLibSpec struct {
	esmFile string
	umdFile string
	deps    []string
	global  string
	exports []string
}

var offlineESMLibs = []esmLibSpec{
	{esmFile: "esm-react.mjs", umdFile: "react.js", global: "React", exports: []string{"Component", "PureComponent", "Fragment", "StrictMode", "Suspense", "createElement", "cloneElement", "createContext", "createRef", "forwardRef", "memo", "lazy", "useState", "useEffect", "useLayoutEffect", "useMemo", "useCallback", "useRef", "useContext", "useReducer", "useId", "useTransition", "useDeferredValue"}},
	{esmFile: "esm-react-dom.mjs", umdFile: "react-dom.js", deps: []string{"react.js"}, global: "ReactDOM", exports: []string{"createRoot", "hydrateRoot", "createPortal", "flushSync", "render"}},
	{esmFile: "esm-lucide-react.mjs", umdFile: "jsx.js", deps: []string{"react.js", "lucide.js"}, global: "LucideReact"},
	{esmFile: "esm-recharts.mjs", umdFile: "recharts.js", deps: []string{"react.js"}, global: "Recharts", exports: []string{"ResponsiveContainer", "LineChart", "Line", "BarChart", "Bar", "AreaChart", "Area", "PieChart", "Pie", "Cell", "ScatterChart", "Scatter", "RadarChart", "Radar", "PolarGrid", "PolarAngleAxis", "PolarRadiusAxis", "ComposedChart", "XAxis", "YAxis", "ZAxis", "CartesianGrid", "Tooltip", "Legend", "ReferenceLine", "ReferenceArea", "Brush"}},
	{esmFile: "esm-papaparse.mjs", umdFile: "papaparse.js", global: "Papa", exports: []string{"parse", "unparse"}},
	{esmFile: "esm-lodash.mjs", umdFile: "lodash.js", global: "_", exports: []string{"debounce", "throttle", "groupBy", "sortBy", "orderBy", "cloneDeep", "merge", "uniq", "uniqBy", "chunk", "flatten", "flattenDeep", "sumBy", "meanBy", "minBy", "maxBy", "pick", "omit", "get", "set", "isEqual", "keyBy", "mapValues", "partition", "range", "clamp"}},
	{esmFile: "esm-d3.mjs", umdFile: "d3.js", global: "d3", exports: []string{"select", "selectAll", "scaleLinear", "scaleBand", "scaleOrdinal", "scaleTime", "axisBottom", "axisLeft", "line", "area", "arc", "pie", "extent", "min", "max", "sum", "mean", "group", "rollup", "schemeCategory10", "interpolateBlues", "format", "timeFormat", "csvParse"}},
	{esmFile: "esm-three.mjs", umdFile: three170, global: "THREE", exports: three170Names},
	{esmFile: "esm-three-188.mjs", umdFile: three188, global: "THREE", exports: three188Names},
	{esmFile: "esm-katex.mjs", umdFile: "katex.js", global: "katex", exports: []string{"render", "renderToString"}},
	{esmFile: "esm-chart.mjs", umdFile: "chart.js", global: "Chart", exports: []string{"Chart", "registerables"}},
	{esmFile: "esm-mermaid.mjs", umdFile: "mermaid.js", global: "mermaid", exports: []string{"initialize", "render", "run", "parse"}},
	{esmFile: "esm-pele.mjs", umdFile: "pele.js", global: "pele", exports: []string{"render", "mount", "parse", "detectType", "supports", "enableZoom", "forgetTextWidths", "register", "registered", "PeleError"}},
	{esmFile: "esm-marked.mjs", umdFile: "marked.js", global: "marked", exports: []string{"parse", "parseInline", "marked"}},
}

// ImportMapJSON returns a standard browser <script type="importmap"> JSON
// document mapping bare module specifiers (react, recharts, papaparse, lodash,
// d3, three, katex, etc.) to Magpie's offline ESM shims under prefix.
func ImportMapJSON(prefix string) string { return importMapJSON(prefix, three188) }

// importMapJSON is ImportMapJSON with three170 or three188 as "three".
func importMapJSON(prefix, three string) string {
	if prefix == "" {
		prefix = "/a/_libs/"
	}
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	imports := map[string]string{
		"react":            prefix + "esm-react.mjs",
		"react-dom":        prefix + "esm-react-dom.mjs",
		"react-dom/client": prefix + "esm-react-dom.mjs",
		"lucide-react":     prefix + "esm-lucide-react.mjs",
		"recharts":         prefix + "esm-recharts.mjs",
		"papaparse":        prefix + "esm-papaparse.mjs",
		"lodash":           prefix + "esm-lodash.mjs",
		"d3":               prefix + "esm-d3.mjs",
		"three":            prefix + "esm-" + strings.TrimSuffix(three, ".js") + ".mjs",
		"katex":            prefix + "esm-katex.mjs",
		"chart.js":         prefix + "esm-chart.mjs",
		"chart.js/auto":    prefix + "esm-chart.mjs",
		"mermaid":          prefix + "esm-mermaid.mjs",
		"pele":             prefix + "esm-pele.mjs",
		"marked":           prefix + "esm-marked.mjs",
	}
	b, _ := json.MarshalIndent(map[string]any{"imports": imports}, "", "  ")
	return string(b)
}

func readVirtualESMLib(clean string) ([]byte, bool) {
	for _, spec := range offlineESMLibs {
		if spec.esmFile != clean {
			continue
		}
		var b strings.Builder
		b.WriteString("function __loadScript(file) {\n")
		b.WriteString("  return new Promise(function (resolve, reject) {\n")
		b.WriteString("    var u = new URL('./' + file, import.meta.url).href;\n")
		b.WriteString("    var el = document.createElement('script');\n")
		b.WriteString("    el.src = u; el.onload = resolve; el.onerror = function () { reject(new Error('failed to load ' + file)); };\n")
		b.WriteString("    document.head.appendChild(el);\n")
		b.WriteString("  });\n")
		b.WriteString("}\n")
		b.WriteString("if (!globalThis." + spec.global + ") {\n")
		for _, dep := range spec.deps {
			b.WriteString("  await __loadScript(" + esmJSONQuote(dep) + ");\n")
		}
		b.WriteString("  await __loadScript(" + esmJSONQuote(spec.umdFile) + ");\n")
		b.WriteString("}\n")
		b.WriteString("const __mod = globalThis." + spec.global + " || {};\n")
		b.WriteString("export default __mod;\n")
		for _, name := range spec.exports {
			b.WriteString("export const " + name + " = __mod." + name + ";\n")
		}
		return []byte(b.String()), true
	}
	return nil, false
}

func esmJSONQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
