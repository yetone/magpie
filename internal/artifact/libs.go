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

var bundledLibMeta = map[string]struct{ version, global, desc string }{
	"chart.js":            {"4.5.0", "Chart / MagpieChart", "Full Chart.js 4.5.0 UMD (bar, line, pie, doughnut, radar, polarArea, scatter, bubble)"},
	"d3.js":               {"7.9.0", "d3", "Full D3 7.9.0 data visualization library (scales, shapes, layouts, transitions, SVG)"},
	"grid.js":             {"5.0.2", "gridjs / MagpieGrid", "Full Grid.js 5.0.2 UMD plus MagpieGrid sortable/filterable CSV table wrapper"},
	"grid.css":            {"5.0.2", "", "Grid.js 5.0.2 mermaid theme stylesheet"},
	"jsx.js":              {"3.35.0", "Sucrase / MagpieJSX / LucideReact", "Sucrase 3.35.0 JSX/TSX/TypeScript compiler plus auto-runner for <script type='text/tsx|text/jsx|text/babel'> and LucideReact icon proxy"},
	"katex.js":            {"0.16.21", "katex", "Full KaTeX 0.16.21 LaTeX math renderer"},
	"katex.css":           {"0.16.21", "", "KaTeX 0.16.21 offline stylesheet (zero external font fetches)"},
	"lucide.js":           {"0.469.0", "lucide", "Full Lucide 0.469.0 UMD icon set (1500+ SVG icons)"},
	"mermaid.js":          {"11.17.2", "mermaid / MagpieMermaid", "Full Mermaid 11.17.2 diagram renderer (flowchart, sequence, gantt, class, state, ER, mindmap, timeline)"},
	"marked.js":           {"15.0.12", "marked / MagpieMarked", "Full Marked 15.0.12 GFM Markdown parser, safe for text from others: raw HTML comes out as text (bare tags such as <br> aside), a javascript: link as its text"},
	"react.js":            {"18.3.1", "React", "React 18.3.1 production UMD"},
	"react-dom.js":        {"18.3.1", "ReactDOM", "ReactDOM 18.3.1 production UMD (createRoot / render)"},
	"tailwind.js":         {"1.0.8", "twind", "Twind 1.0.8 live Tailwind CSS v3 utility compiler (zero CDN)"},
	"three.js":            {"0.170.0", "THREE", "Full Three.js r170 WebGL 3D graphics engine"},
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
	// Check local user overrides in ~/.magpie/artifacts/_libs/<name> first.
	localPath := filepath.Join(Dir(), "_libs", clean)
	if fi, serr := os.Stat(localPath); serr == nil && fi.Mode().IsRegular() && fi.Size() <= MaxPage {
		b, rerr := os.ReadFile(localPath)
		if rerr != nil {
			return nil, "", false, rerr
		}
		return b, libContentType(clean), false, nil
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
