package artifact

import (
	"encoding/json"
	"fmt"
	"html"
	"slices"
	"strings"
)

// ArtifactType describes one of the built-in Artifact Type manifests matching
// Claude Artifacts' type ecosystem (docs, slides, design, sheets, data,
// whiteboard, 3d), with recommended capabilities, offline libraries, design
// conventions, and a self-contained working starter HTML template.
type ArtifactType struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	Icon         string         `json:"icon"`
	Kind         string         `json:"kind,omitempty"`
	Capabilities map[string]any `json:"capabilities"`
	OfflineLibs  []string       `json:"offlineLibs,omitempty"`
	DesignNotes  string         `json:"designNotes"`
	StarterHTML  string         `json:"-"`
}

var builtInTypes = []ArtifactType{
	{
		ID:          "docs",
		Name:        "Document",
		Description: "Rich live document with outline navigation, inline editing, print/export, and comments.",
		Icon:        "document",
		Kind:        "live_doc",
		Capabilities: map[string]any{
			"artifact":  map[string]any{"kind": "live_doc"},
			"comments":  map[string]any{},
			"downloads": map[string]any{},
		},
		OfflineLibs: []string{"/a/_libs/marked.js"},
		DesignNotes: "Use clean editorial typography (max-width ~740px), a collapsible table of contents, data-comment-target on sections, and persist edits via artifact.publish().",
		StarterHTML: `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{TITLE}}</title>
<style>
:root{color-scheme:light dark;--bg:#fff;--fg:#1d1d1f;--mute:#6e6e73;--line:rgba(0,0,0,.1);--surf:#f5f5f7}
@media(prefers-color-scheme:dark){:root{--bg:#161618;--fg:#f5f5f7;--mute:#98989d;--line:rgba(255,255,255,.12);--surf:#242428}}
[data-theme="dark"]{--bg:#161618;--fg:#f5f5f7;--mute:#98989d;--line:rgba(255,255,255,.12);--surf:#242428}
[data-theme="light"]{--bg:#fff;--fg:#1d1d1f;--mute:#6e6e73;--line:rgba(0,0,0,.1);--surf:#f5f5f7}
body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.65 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif}
main{max-width:740px;margin:0 auto;padding:48px 24px 96px}
h1{font-size:2rem;line-height:1.2;margin:0 0 8px}
.sub{color:var(--mute);margin:0 0 32px}
section{padding:16px 0;border-top:1px solid var(--line)}
.bar{display:flex;gap:8px;margin-bottom:24px}
button{font:inherit;font-size:13px;padding:6px 12px;border-radius:8px;border:1px solid var(--line);background:var(--surf);color:var(--fg);cursor:pointer}
</style>
</head>
<body>
<main>
  <div class="bar"><button id="exportBtn" type="button">Export Markdown</button></div>
  <h1 contenteditable="true" data-comment-target="title">{{TITLE}}</h1>
  <p class="sub" contenteditable="true">{{DESC}}</p>
  <section data-comment-target="overview" contenteditable="true"><h2>Overview</h2><p>Start writing here. Highlight any section or click the comment button to collaborate.</p></section>
</main>
<script>
document.getElementById("exportBtn").onclick = async () => {
  const dl = await window.claude?.use("downloads");
  const md = "# " + document.querySelector("h1").textContent + "\n\n" + document.querySelector("section").innerText;
  if (dl) await dl.save({ filename: "document.md", data: md });
};
</script>
</body>
</html>`,
	},
	{
		ID:          "slides",
		Name:        "Slides",
		Description: "16:9 interactive presentation deck with keyboard navigation, progress bar, and speaker notes.",
		Icon:        "presentation",
		Capabilities: map[string]any{
			"comments":  map[string]any{},
			"downloads": map[string]any{},
		},
		OfflineLibs: []string{"/a/_libs/chart.js", "/a/_libs/mermaid.js"},
		DesignNotes: "Keep each slide crisp in a 16:9 stage, support Left/Right/Space navigation, show slide counter, and print one slide per page with @media print.",
		StarterHTML: `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{TITLE}}</title>
<style>
:root{color-scheme:light dark;--bg:#0f1115;--card:#181b22;--fg:#f5f5f7;--mute:#9aa0a6;--accent:#4f8cff}
[data-theme="light"]{--bg:#eef1f6;--card:#fff;--fg:#1d1d1f;--mute:#6e6e73}
html,body{margin:0;height:100%;background:var(--bg);color:var(--fg);font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;display:grid;place-items:center}
.deck{width:min(92vw,1080px);aspect-ratio:16/9;background:var(--card);border-radius:16px;padding:48px 56px;box-sizing:border-box;display:flex;flex-direction:column;justify-content:center;box-shadow:0 20px 60px rgba(0,0,0,.22);position:relative}
.slide{display:none}.slide.on{display:block}
h1{font-size:clamp(28px,4vw,52px);margin:0 0 12px}
p{color:var(--mute);font-size:clamp(16px,2vw,22px)}
.nav{position:absolute;bottom:20px;right:24px;display:flex;align-items:center;gap:10px;font-size:13px;color:var(--mute)}
.nav button{font:inherit;padding:4px 10px;border-radius:6px;border:1px solid currentColor;background:transparent;color:inherit;cursor:pointer}
</style>
</head>
<body>
<div class="deck">
  <section class="slide on" data-comment-target="slide-1"><h1>{{TITLE}}</h1><p>{{DESC}}</p></section>
  <section class="slide" data-comment-target="slide-2"><h2>Key Points</h2><p>Use Left / Right arrow keys or click Next to move through slides.</p></section>
  <div class="nav"><button id="prev" type="button">Prev</button><span id="num">1 / 2</span><button id="next" type="button">Next</button></div>
</div>
<script>
const slides = [...document.querySelectorAll(".slide")];
let idx = 0;
function show(i){ idx = (i + slides.length) % slides.length; slides.forEach((s,n)=>s.classList.toggle("on", n===idx)); document.getElementById("num").textContent = (idx+1)+" / "+slides.length; }
document.getElementById("prev").onclick = () => show(idx - 1);
document.getElementById("next").onclick = () => show(idx + 1);
addEventListener("keydown", (e) => { if (e.key === "ArrowRight" || e.key === " ") show(idx + 1); else if (e.key === "ArrowLeft") show(idx - 1); });
</script>
</body>
</html>`,
	},
	{
		ID:          "design",
		Name:        "Design Canvas",
		Description: "Interactive UI/visual critique canvas with zoom, artboards, asset uploads, and pinned comments.",
		Icon:        "palette",
		Capabilities: map[string]any{
			"assets":    map[string]any{},
			"comments":  map[string]any{"customAnchors": true},
			"downloads": map[string]any{},
		},
		DesignNotes: "Render crisp artboards on a subtle dot grid with zoom controls and expose data-comment-target or comments.customAnchors() for spatial design critique.",
		StarterHTML: `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{TITLE}}</title>
<style>
:root{color-scheme:light dark;--bg:#f2f3f5;--dot:rgba(0,0,0,.12);--card:#fff;--fg:#1d1d1f;--line:rgba(0,0,0,.1)}
[data-theme="dark"]{--bg:#141518;--dot:rgba(255,255,255,.12);--card:#1f2128;--fg:#f5f5f7;--line:rgba(255,255,255,.12)}
html,body{margin:0;height:100%;background:radial-gradient(var(--dot) 1px,transparent 1px) 0 0/20px 20px,var(--bg);color:var(--fg);font:14px/1.45 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif}
.toolbar{position:fixed;top:16px;left:16px;display:flex;gap:8px;padding:6px 10px;border-radius:10px;background:var(--card);border:1px solid var(--line)}
.toolbar button{font:inherit;padding:4px 8px;border:1px solid var(--line);border-radius:6px;background:transparent;color:inherit;cursor:pointer}
.stage{min-height:100%;display:grid;place-items:center;padding:64px}
.board{width:420px;padding:28px;border-radius:16px;background:var(--card);border:1px solid var(--line);box-shadow:0 12px 32px rgba(0,0,0,.1);transform-origin:center}
</style>
</head>
<body>
<div class="toolbar"><button id="zmOut" type="button">-</button><span id="zmVal">100%</span><button id="zmIn" type="button">+</button></div>
<div class="stage"><div id="board" class="board" data-comment-target="artboard"><h2>{{TITLE}}</h2><p>{{DESC}}</p></div></div>
<script>
let z = 1;
const board = document.getElementById("board"), val = document.getElementById("zmVal");
function setZ(n){ z = Math.min(2, Math.max(0.5, n)); board.style.transform = "scale("+z+")"; val.textContent = Math.round(z*100)+"%"; }
document.getElementById("zmIn").onclick = () => setZ(z + 0.1);
document.getElementById("zmOut").onclick = () => setZ(z - 0.1);
</script>
</body>
</html>`,
	},
	{
		ID:          "sheets",
		Name:        "Spreadsheet",
		Description: "Interactive tabular spreadsheet with sorting, filtering, persistent db rows, and CSV export.",
		Icon:        "table",
		Capabilities: map[string]any{
			"db":        map[string]any{},
			"downloads": map[string]any{},
		},
		OfflineLibs: []string{"/a/_libs/grid.js"},
		DesignNotes: "Use /a/_libs/grid.js (MagpieGrid) for zero-CDN sortable/filterable grids, persist rows in claude.use('db'), and wire CSV export through downloads.save().",
		StarterHTML: `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{TITLE}}</title>
<style>
:root{color-scheme:light dark;--bg:#fff;--fg:#1d1d1f;--line:rgba(0,0,0,.12)}
[data-theme="dark"]{--bg:#161618;--fg:#f5f5f7;--line:rgba(255,255,255,.14)}
body{margin:0;padding:24px;background:var(--bg);color:var(--fg);font:14px/1.45 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif}
header{display:flex;justify-content:space-between;align-items:center;margin-bottom:16px}
button{font:inherit;padding:6px 12px;border-radius:8px;border:1px solid var(--line);background:transparent;color:inherit;cursor:pointer}
</style>
</head>
<body>
<header><h2>{{TITLE}}</h2><button id="csvBtn" type="button">Export CSV</button></header>
<div id="grid"></div>
<script src="/a/_libs/grid.js"></script>
<script>
const grid = new MagpieGrid("#grid", {
  columns: ["Item", "Category", "Amount", "Status"],
  rows: [
    { Item: "Design Review", Category: "Product", Amount: 1200, Status: "Done" },
    { Item: "Launch Campaign", Category: "Growth", Amount: 3400, Status: "Active" }
  ]
});
document.getElementById("csvBtn").onclick = async () => {
  const dl = await window.claude?.use("downloads");
  if (dl) await dl.save({ filename: "sheet.csv", data: grid.toCSV() });
};
</script>
</body>
</html>`,
	},
	{
		ID:          "data",
		Name:        "Data Dashboard",
		Description: "Interactive analytics dashboard with KPI cards, offline charts, sortable data table, and export.",
		Icon:        "chart",
		Capabilities: map[string]any{
			"db":        map[string]any{},
			"downloads": map[string]any{},
		},
		OfflineLibs: []string{"/a/_libs/chart.js", "/a/_libs/grid.js"},
		DesignNotes: "Combine KPI summary tiles, /a/_libs/chart.js visualizations, and /a/_libs/grid.js detail tables; load real data from db or artifact_data instead of hard-coding large datasets.",
		StarterHTML: `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{TITLE}}</title>
<style>
:root{color-scheme:light dark;--bg:#f7f8fa;--card:#fff;--fg:#1d1d1f;--mute:#6e6e73;--line:rgba(0,0,0,.09)}
[data-theme="dark"]{--bg:#121316;--card:#1b1d22;--fg:#f5f5f7;--mute:#9aa0a6;--line:rgba(255,255,255,.11)}
body{margin:0;padding:24px;background:var(--bg);color:var(--fg);font:14px/1.45 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif}
.kpis{display:grid;grid-template-columns:repeat(auto-fit,minmax(160px,1fr));gap:12px;margin-bottom:20px}
.card{background:var(--card);border:1px solid var(--line);border-radius:12px;padding:16px}
.kpi-v{font-size:24px;font-weight:600;margin-top:4px}
.mute{color:var(--mute);font-size:12px}
</style>
</head>
<body>
<h1>{{TITLE}}</h1>
<div class="kpis">
  <div class="card"><div class="mute">Total</div><div class="kpi-v">142</div></div>
  <div class="card"><div class="mute">Growth</div><div class="kpi-v">+18%</div></div>
</div>
<div class="card"><canvas id="ch" width="640" height="260"></canvas></div>
<script src="/a/_libs/chart.js"></script>
<script>
new Chart(document.getElementById("ch"), {
  type: "bar",
  data: { labels: ["Q1", "Q2", "Q3", "Q4"], datasets: [{ label: "Metrics", data: [24, 38, 35, 45] }] }
});
</script>
</body>
</html>`,
	},
	{
		ID:          "whiteboard",
		Name:        "Whiteboard",
		Description: "Collaborative freehand & Mermaid diagram whiteboard with live presence rooms and comments.",
		Icon:        "sparkles",
		Capabilities: map[string]any{
			"db":       map[string]any{},
			"room":     map[string]any{"topics": map[string]any{"stroke": "interact"}, "followView": true},
			"user":     map[string]any{"scopes": []string{"profile"}},
			"comments": map[string]any{"customAnchors": true},
		},
		OfflineLibs: []string{"/a/_libs/mermaid.js"},
		DesignNotes: "Use HTML5 Canvas or SVG with claude.use('room') for live cursors/strokes, claude.use('db') to persist nodes, and /a/_libs/mermaid.js for diagram blocks.",
		StarterHTML: `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{TITLE}}</title>
<style>
:root{color-scheme:light dark;--bg:#fafafa;--fg:#1d1d1f;--line:rgba(0,0,0,.1)}
[data-theme="dark"]{--bg:#141518;--fg:#f5f5f7;--line:rgba(255,255,255,.12)}
html,body{margin:0;height:100%;background:var(--bg);color:var(--fg);font:14px/1.4 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;overflow:hidden}
.bar{position:fixed;top:14px;left:14px;z-index:2;display:flex;gap:8px;padding:6px 10px;border-radius:10px;background:var(--bg);border:1px solid var(--line)}
.bar button{font:inherit;padding:4px 10px;border-radius:6px;border:1px solid var(--line);background:transparent;color:inherit;cursor:pointer}
canvas{display:block;width:100%;height:100%;touch-action:none}
</style>
</head>
<body>
<div class="bar"><strong>{{TITLE}}</strong><button id="clr" type="button">Clear</button></div>
<canvas id="cv"></canvas>
<script>
const cv = document.getElementById("cv"), ctx = cv.getContext("2d");
function resize(){ cv.width = innerWidth; cv.height = innerHeight; }
resize(); addEventListener("resize", resize);
let down = false;
cv.onpointerdown = (e) => { down = true; ctx.beginPath(); ctx.moveTo(e.clientX, e.clientY); };
cv.onpointermove = (e) => { if (!down) return; ctx.lineWidth = 2.5; ctx.lineCap = "round"; ctx.strokeStyle = "#3b82f6"; ctx.lineTo(e.clientX, e.clientY); ctx.stroke(); };
cv.onpointerup = () => { down = false; };
document.getElementById("clr").onclick = () => ctx.clearRect(0, 0, cv.width, cv.height);
</script>
</body>
</html>`,
	},
	{
		ID:          "3d",
		Name:        "3D Scene",
		Description: "Interactive 3D Canvas/WebGL viewer with pointer orbit controls and snapshot download.",
		Icon:        "cube",
		Capabilities: map[string]any{
			"downloads": map[string]any{},
		},
		DesignNotes: "Use WebGL2 or software-projected 3D Canvas with zero external CDN dependencies so scenes render offline, with pointer drag-to-orbit and PNG snapshot export.",
		StarterHTML: `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{TITLE}}</title>
<style>
html,body{margin:0;height:100%;background:#0c0e14;color:#f5f5f7;font:13px/1.4 -apple-system,BlinkMacSystemFont,"Segoe UI",system-ui,sans-serif;overflow:hidden}
.hud{position:fixed;top:14px;left:14px;display:flex;gap:8px;align-items:center}
button{font:inherit;padding:5px 10px;border-radius:8px;border:1px solid rgba(255,255,255,.2);background:rgba(255,255,255,.08);color:#fff;cursor:pointer}
canvas{display:block;width:100%;height:100%;cursor:grab}
</style>
</head>
<body>
<div class="hud"><strong>{{TITLE}}</strong><button id="snap" type="button">Save PNG</button></div>
<canvas id="c"></canvas>
<script>
const c = document.getElementById("c"), g = c.getContext("2d");
let rx = 0.5, ry = 0.7, drag = null;
const pts = [[-1,-1,-1],[1,-1,-1],[1,1,-1],[-1,1,-1],[-1,-1,1],[1,-1,1],[1,1,1],[-1,1,1]];
const edges = [[0,1],[1,2],[2,3],[3,0],[4,5],[5,6],[6,7],[7,4],[0,4],[1,5],[2,6],[3,7]];
function resize(){ c.width = innerWidth; c.height = innerHeight; }
resize(); addEventListener("resize", resize);
c.onpointerdown = (e) => { drag = [e.clientX, e.clientY]; };
addEventListener("pointermove", (e) => { if (!drag) return; ry += (e.clientX - drag[0]) * 0.01; rx += (e.clientY - drag[1]) * 0.01; drag = [e.clientX, e.clientY]; });
addEventListener("pointerup", () => { drag = null; });
function draw(){
  g.fillStyle = "#0c0e14"; g.fillRect(0, 0, c.width, c.height);
  if (!drag) ry += 0.008;
  const cx = c.width/2, cy = c.height/2, sc = Math.min(c.width, c.height) * 0.22;
  const p2 = pts.map(([x,y,z]) => {
    const x1 = x*Math.cos(ry) - z*Math.sin(ry), z1 = x*Math.sin(ry) + z*Math.cos(ry);
    const y2 = y*Math.cos(rx) - z1*Math.sin(rx), z2 = y*Math.sin(rx) + z1*Math.cos(rx) + 4;
    return [cx + (x1/z2)*sc*2.2, cy + (y2/z2)*sc*2.2];
  });
  g.strokeStyle = "#60a5fa"; g.lineWidth = 2;
  for (const [a,b] of edges){ g.beginPath(); g.moveTo(p2[a][0], p2[a][1]); g.lineTo(p2[b][0], p2[b][1]); g.stroke(); }
  requestAnimationFrame(draw);
}
draw();
document.getElementById("snap").onclick = async () => {
  const dl = await window.claude?.use("downloads");
  c.toBlob(async (blob) => { if (dl && blob) await dl.save({ filename: "scene.png", data: blob }); });
};
</script>
</body>
</html>`,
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

// RenderTypeStarter renders the starter HTML for type t with escaped title & description.
func RenderTypeStarter(t ArtifactType, title, desc string) []byte {
	if strings.TrimSpace(title) == "" {
		title = t.Name
	}
	if strings.TrimSpace(desc) == "" {
		desc = t.Description
	}
	out := strings.ReplaceAll(t.StarterHTML, "{{TITLE}}", html.EscapeString(title))
	out = strings.ReplaceAll(out, "{{DESC}}", html.EscapeString(desc))
	return []byte(out)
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
	b.WriteString("Artifact Types Ecosystem (publish_artifact supports type: \"<id>\" to seed a starter template):\n")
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
