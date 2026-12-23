package artifact

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Offline bundled libraries served at /a/_libs/{name} so artifact pages can
// render charts, data grids, diagrams and Markdown with zero external CDN
// dependency. Users or tools may also place additional or overriding files
// under ~/.magpie/artifacts/_libs/.

//go:embed libs/*.js
var bundledLibsFS embed.FS

// LibEntry describes one offline library served under /a/_libs/.
type LibEntry struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
	Source      string `json:"source"` // "bundled" or "local"
	Global      string `json:"global,omitempty"`
	Description string `json:"description,omitempty"`
}

var bundledLibMeta = map[string]struct{ global, desc string }{
	"chart.js":   {"Chart / MagpieChart", "Canvas bar, line, pie, doughnut and scatter charts"},
	"grid.js":    {"MagpieGrid", "Sortable, filterable data table with CSV export"},
	"mermaid.js": {"mermaid / MagpieMermaid", "SVG flowchart, sequence and pie diagram renderer"},
	"marked.js":  {"marked / MagpieMarked", "Safe Markdown to HTML parser"},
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

// LibManifest returns the sorted list of available offline libraries; mine:
// with the user's own, in ~/.magpie/artifacts/_libs/, which take precedence
// over bundled.
func LibManifest(prefix string, mine bool) []LibEntry {
	byName := map[string]LibEntry{}
	if ents, err := bundledLibsFS.ReadDir("libs"); err == nil {
		for _, e := range ents {
			if e.IsDir() {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				continue
			}
			m := bundledLibMeta[e.Name()]
			byName[e.Name()] = LibEntry{
				Name:        e.Name(),
				URL:         prefix + e.Name(),
				ContentType: libContentType(e.Name()),
				Size:        fi.Size(),
				Source:      "bundled",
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
	// Fall back to embedded bundled library.
	b, rerr := bundledLibsFS.ReadFile("libs/" + clean)
	if errors.Is(rerr, fs.ErrNotExist) {
		return nil, "", false, ErrNotFound
	}
	if rerr != nil {
		return nil, "", false, rerr
	}
	return b, libContentType(clean), true, nil
}

// BundledLibNames returns the sorted filenames embedded in libs/.
func BundledLibNames() []string {
	ents, err := bundledLibsFS.ReadDir("libs")
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range ents {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	return names
}
