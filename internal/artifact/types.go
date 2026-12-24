package artifact

import (
	"embed"
	"encoding/json"
	"fmt"
	"html"
	"slices"
	"strings"
)

//go:embed templates/*.html
var typeTemplatesFS embed.FS

// ArtifactType describes one of the built-in Artifact Type manifests matching
// Claude Artifacts' type ecosystem (docs, slides, design, sheets, data,
// whiteboard, 3d), with recommended capabilities, offline libraries & fonts,
// design conventions, and a full interactive offline-capable HTML app template.
type ArtifactType struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	Icon         string         `json:"icon"`
	Kind         string         `json:"kind,omitempty"`
	Capabilities map[string]any `json:"capabilities"`
	OfflineLibs  []string       `json:"offlineLibs,omitempty"`
	DesignNotes  string         `json:"designNotes"`
	TemplateFile string         `json:"-"`
}

var builtInTypes = []ArtifactType{
	{
		ID:          "docs",
		Name:        "Document",
		Description: "Live Markdown document studio with auto outline/TOC, split editor, slash inserts, db persistence, print/PDF, and Markdown export.",
		Icon:        "document",
		Kind:        "live_doc",
		Capabilities: map[string]any{
			"artifact":  map[string]any{"kind": "live_doc"},
			"db":        map[string]any{},
			"comments":  map[string]any{},
			"downloads": map[string]any{},
		},
		OfflineLibs:  []string{"/a/_libs/marked.js", "/a/_libs/fonts.css"},
		DesignNotes:  "Use clean editorial typography (Inter + Space Grotesk via /a/_libs/fonts.css), live TOC outline, data-comment-target on headings, db autosave, and /a/_libs/marked.js (Marked 15).",
		TemplateFile: "templates/docs.html",
	},
	{
		ID:          "slides",
		Name:        "Slides",
		Description: "16:9 interactive presentation studio with slide rail, add/duplicate/layout switching, speaker notes, presenter mode, and print-to-PDF.",
		Icon:        "presentation",
		Capabilities: map[string]any{
			"db":        map[string]any{},
			"comments":  map[string]any{},
			"downloads": map[string]any{},
		},
		OfflineLibs:  []string{"/a/_libs/chart.js", "/a/_libs/mermaid.js", "/a/_libs/fonts.css"},
		DesignNotes:  "Keep each slide crisp in a 16:9 stage with slide rail, layout switching (title/bullets/metrics), speaker notes, P presenter mode, db persistence, and @media print one slide per page.",
		TemplateFile: "templates/slides.html",
	},
	{
		ID:          "motion",
		Name:        "Motion Studio",
		Description: "16:9 interactive keyframe motion graphics studio with timeline scrubbing, easing curves, layer inspector, db persistence, and PNG/WebM export.",
		Icon:        "film",
		Capabilities: map[string]any{
			"db":        map[string]any{},
			"comments":  map[string]any{},
			"downloads": map[string]any{},
		},
		OfflineLibs:  []string{"/a/_libs/fonts.css"},
		DesignNotes:  "Use a 16:9 HTML5 Canvas stage with timeline scrubber, cubic/spring/back easing, editable animated layers, db autosave, and PNG/WebM export via downloads.save().",
		TemplateFile: "templates/motion.html",
	},
	{
		ID:          "design",
		Name:        "Design Canvas",
		Description: "Interactive UI/visual design studio with pan/zoom canvas, draggable layers, property inspector, SVG export, and spatial comments.",
		Icon:        "palette",
		Capabilities: map[string]any{
			"db":        map[string]any{},
			"assets":    map[string]any{},
			"comments":  map[string]any{"customAnchors": true},
			"downloads": map[string]any{},
		},
		OfflineLibs:  []string{"/a/_libs/fonts.css"},
		DesignNotes:  "Render interactive artboards on a pan/zoom dot grid with layer list, property inspector, db autosave, SVG export, and data-comment-target / comments.customAnchors().",
		TemplateFile: "templates/design.html",
	},
	{
		ID:          "sheets",
		Name:        "Spreadsheet",
		Description: "Formula-capable interactive spreadsheet (=SUM, =AVG, =MIN, =MAX, =COUNT, arithmetic) with formula bar, db persistence, and CSV/JSON export.",
		Icon:        "table",
		Capabilities: map[string]any{
			"db":        map[string]any{},
			"downloads": map[string]any{},
		},
		OfflineLibs:  []string{"/a/_libs/grid.js", "/a/_libs/grid.css", "/a/_libs/fonts.css"},
		DesignNotes:  "Provide formula evaluation (=SUM/AVG/MIN/MAX/COUNT and cell arithmetic), formula bar, dynamic row/column addition, db autosave, and CSV/JSON export via downloads.save().",
		TemplateFile: "templates/sheets.html",
	},
	{
		ID:          "data",
		Name:        "Data Dashboard",
		Description: "Interactive analytics dashboard with KPI cards, full Chart.js 4.5 bar/line/doughnut visualizations, sortable Grid table, and CSV export.",
		Icon:        "chart",
		Capabilities: map[string]any{
			"db":        map[string]any{},
			"downloads": map[string]any{},
		},
		OfflineLibs:  []string{"/a/_libs/chart.js", "/a/_libs/grid.js", "/a/_libs/grid.css", "/a/_libs/fonts.css"},
		DesignNotes:  "Combine KPI summary tiles, full Chart.js 4.5 charts (/a/_libs/chart.js), and sortable/filterable grids (/a/_libs/grid.js + /a/_libs/grid.css); load real data from db or artifact_data.",
		TemplateFile: "templates/data.html",
	},
	{
		ID:          "whiteboard",
		Name:        "Whiteboard",
		Description: "Collaborative freehand, shape, arrow, sticky-note, and Mermaid 11 diagram whiteboard with undo/redo, live presence rooms, and PNG export.",
		Icon:        "sparkles",
		Capabilities: map[string]any{
			"db":        map[string]any{},
			"room":      map[string]any{"topics": map[string]any{"stroke": "interact"}, "followView": true},
			"user":      map[string]any{"scopes": []string{"profile"}},
			"comments":  map[string]any{"customAnchors": true},
			"downloads": map[string]any{},
		},
		OfflineLibs:  []string{"/a/_libs/mermaid.js", "/a/_libs/fonts.css"},
		DesignNotes:  "Use HTML5 Canvas with pen/rect/arrow/sticky tools, undo/redo, full Mermaid 11 diagram panel (/a/_libs/mermaid.js), claude.use('room') live broadcast, and claude.use('db') persistence.",
		TemplateFile: "templates/whiteboard.html",
	},
	{
		ID:          "3d",
		Name:        "3D Scene",
		Description: "Interactive shaded 3D studio (Cube, Octahedron, Torus) with orbit/zoom controls, directional lighting, wireframe toggle, and PNG export.",
		Icon:        "cube",
		Capabilities: map[string]any{
			"downloads": map[string]any{},
		},
		OfflineLibs:  []string{"/a/_libs/fonts.css"},
		DesignNotes:  "Use shaded 3D projection/WebGL with zero external CDN dependencies so scenes render offline with pointer orbit/wheel zoom, mesh presets, wireframe toggle, and PNG snapshot export.",
		TemplateFile: "templates/3d.html",
	},
}

// ArtifactTypes returns a copy of all built-in artifact type manifests.
func ArtifactTypes() []ArtifactType {
	return slices.Clone(builtInTypes)
}

// ArtifactTypeByID looks up a built-in artifact type by id (case-insensitive).
func ArtifactTypeByID(id string) (ArtifactType, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	for _, t := range builtInTypes {
		if t.ID == id {
			return t, true
		}
	}
	return ArtifactType{}, false
}

// RenderTypeStarter renders the interactive starter HTML for type t, its title
// and description as text wherever they stand: {{TITLE}} in the markup,
// {{TITLE_JS}} in a script.
func RenderTypeStarter(t ArtifactType, title, desc string) []byte {
	if strings.TrimSpace(title) == "" {
		title = t.Name
	}
	if strings.TrimSpace(desc) == "" {
		desc = t.Description
	}
	raw, err := typeTemplatesFS.ReadFile(t.TemplateFile)
	if err != nil {
		return []byte("<!doctype html><title>" + html.EscapeString(title) + "</title><p>" + html.EscapeString(desc) + "</p>")
	}
	// one pass: a title that spells a placeholder is a title
	return []byte(strings.NewReplacer(
		"{{TITLE}}", html.EscapeString(title), "{{DESC}}", html.EscapeString(desc),
		"{{TITLE_JS}}", scriptString(title), "{{DESC_JS}}", scriptString(desc),
	).Replace(string(raw)))
}

// scriptString is s as a string of a page's script, with its quotes. Marshal
// writes <, > and & as escapes, so none ends the script.
func scriptString(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return `""`
	}
	return string(b)
}

// TypeCapabilities parses the recommended capabilities of type t.
func TypeCapabilities(t ArtifactType) Capabilities {
	if len(t.Capabilities) == 0 {
		return nil
	}
	b, err := json.Marshal(t.Capabilities)
	if err != nil {
		return nil
	}
	c, err := ParseCapabilities(b)
	if err != nil {
		return nil
	}
	return c
}

// CreateFromType creates a new artifact pre-populated from built-in typeID.
func CreateFromType(typeID, title, desc, agent string) (*Artifact, error) {
	t, ok := ArtifactTypeByID(typeID)
	if !ok {
		return nil, fmt.Errorf("unknown artifact type %q (available: %s)", typeID, strings.Join(ArtifactTypeIDs(), ", "))
	}
	if strings.TrimSpace(title) == "" {
		title = t.Name
	}
	if strings.TrimSpace(desc) == "" {
		desc = t.Description
	}
	icon := t.Icon
	return PublishPage(Publish{
		Title:        title,
		Description:  desc,
		Agent:        agent,
		Page:         RenderTypeStarter(t, title, desc),
		Capabilities: TypeCapabilities(t),
		Icon:         &icon,
	})
}

// ArtifactTypeIDs returns the ordered list of built-in type IDs.
func ArtifactTypeIDs() []string {
	out := make([]string, 0, len(builtInTypes))
	for _, t := range builtInTypes {
		out = append(out, t.ID)
	}
	return out
}

// FormatTypesGuide formats one type (or all types when typeID == "" or "all")
// for artifact_guide.
func FormatTypesGuide(typeID string) (string, error) {
	id := strings.ToLower(strings.TrimSpace(typeID))
	var list []ArtifactType
	if id == "" || id == "all" {
		list = builtInTypes
	} else {
		t, ok := ArtifactTypeByID(id)
		if !ok {
			return "", fmt.Errorf("unknown artifact type %q; available types are %s", typeID, strings.Join(ArtifactTypeIDs(), ", "))
		}
		list = []ArtifactType{t}
	}
	var b strings.Builder
	b.WriteString("Artifact Types Ecosystem (publish_artifact supports type: \"<id>\" to seed an interactive offline app; offline libs & OFL fonts live under /a/_libs/):\n")
	for _, t := range list {
		capsJSON, _ := json.Marshal(t.Capabilities)
		fmt.Fprintf(&b, "\n- %s (%s): %s\n  icon: %s | capabilities: %s", t.ID, t.Name, t.Description, t.Icon, string(capsJSON))
		if len(t.OfflineLibs) > 0 {
			fmt.Fprintf(&b, "\n  offline libs: %s", strings.Join(t.OfflineLibs, ", "))
		}
		fmt.Fprintf(&b, "\n  conventions: %s\n", t.DesignNotes)
	}
	return b.String(), nil
}
