package artifact

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPhase8UpstreamOfflineLibsAndFonts(t *testing.T) {
	dir := t.TempDir()
	orig := Dir
	Dir = func() string { return dir }
	t.Cleanup(func() { Dir = orig })

	manifest := LibManifest("/a/_libs/", true)
	byName := map[string]LibEntry{}
	for _, m := range manifest {
		byName[m.Name] = m
	}

	checks := []struct {
		name     string
		minBytes int
		ctPrefix string
		mustHave string
		version  string
	}{
		{"chart.js", 150_000, "text/javascript", "Chart.js v4.5.0", "4.5.0"},
		{"grid.js", 50_000, "text/javascript", "MagpieGrid", "5.0.2"},
		{"grid.css", 5_000, "text/css", "gridjs", "5.0.2"},
		{"mermaid.js", 1_000_000, "text/javascript", "MagpieMermaid", "11.17.2"},
		{"pele.js", 500_000, "text/javascript", "var pele=", "1.13.0"},
		{"marked.js", 25_000, "text/javascript", "MagpieMarked", "15.0.12"},
		// below these, data a page is given can empty Object.prototype
		// (_.unset, _.omit) or hold the tab for minutes (Papa.parse)
		{"lodash.js", 60_000, "text/javascript", `="4.18.1"`, "4.18.1"},
		{"papaparse.js", 15_000, "text/javascript", "Papa Parse\nv5.7.2", "5.7.2"},
		{"fonts.css", 200, "text/css", "@font-face", "1.0"},
		{"inter.woff2", 100_000, "font/woff2", "wOF2", "4.0"},
		{"dm-sans.woff2", 30_000, "font/woff2", "wOF2", "4.0"},
		{"space-grotesk.woff2", 30_000, "font/woff2", "wOF2", "2.0"},
	}

	for _, c := range checks {
		entry, ok := byName[c.name]
		if !ok {
			t.Fatalf("manifest missing %q", c.name)
		}
		if entry.Version != c.version {
			t.Errorf("%s version = %q, want %q", c.name, entry.Version, c.version)
		}
		if int(entry.Size) < c.minBytes {
			t.Errorf("%s manifest size = %d, want >= %d", c.name, entry.Size, c.minBytes)
		}
		data, ct, bundled, err := ReadLib(c.name, "/a/_libs/", true)
		if err != nil {
			t.Fatalf("ReadLib(%q): %v", c.name, err)
		}
		if !bundled {
			t.Errorf("ReadLib(%q) bundled=false, want true", c.name)
		}
		if !strings.HasPrefix(ct, c.ctPrefix) {
			t.Errorf("ReadLib(%q) ct=%q, want prefix %q", c.name, ct, c.ctPrefix)
		}
		if len(data) != int(entry.Size) {
			t.Errorf("ReadLib(%q) len=%d != manifest Size=%d", c.name, len(data), entry.Size)
		}
		if !strings.Contains(string(data), c.mustHave) {
			t.Errorf("ReadLib(%q) missing marker %q", c.name, c.mustHave)
		}
	}

	// marked.js comes with the guard that keeps others' Markdown from running;
	// what the guard does is internal/gui/tests/artifact-marked-safe.test.cjs.
	if data, _, _, err := ReadLib("marked.js", "/a/_libs/", true); err != nil || len(markedSafe) == 0 || !strings.HasSuffix(string(data), string(markedSafe)) {
		t.Errorf("marked.js is served without marked_safe.js (err=%v)", err)
	}

	// Ensure bundled license notice exists alongside redistributed libraries.
	if b, err := os.ReadFile(filepath.Join("libs", "THIRD_PARTY_LICENSES.txt")); err != nil || !strings.Contains(string(b), "Chart.js v4.5.0") || !strings.Contains(string(b), "SIL OFL") {
		t.Fatalf("THIRD_PARTY_LICENSES.txt missing or incomplete: err=%v", err)
	}
}

func TestPhase8RichBuiltInTypesTemplates(t *testing.T) {
	dir := t.TempDir()
	orig := Dir
	Dir = func() string { return dir }
	t.Cleanup(func() {
		CloseDBs()
		Dir = orig
	})

	types := ArtifactTypes()
	if len(types) != 8 {
		t.Fatalf("expected 8 built-in types, got %d", len(types))
	}
	avail := map[string]bool{}
	for _, n := range BundledLibNames() {
		avail["/a/_libs/"+n] = true
	}

	for _, tp := range types {
		for _, lib := range tp.OfflineLibs {
			if !avail[lib] {
				t.Errorf("type %q references unknown offline lib %q", tp.ID, lib)
			}
		}
		rendered := string(RenderTypeStarter(tp, `My <script>Title</script>`, `Desc & "more"`))
		if len(rendered) < 2500 {
			t.Errorf("type %q template unexpectedly tiny (%d bytes)", tp.ID, len(rendered))
		}
		if strings.Contains(rendered, "{{TITLE}}") || strings.Contains(rendered, "{{DESC}}") {
			t.Errorf("type %q left unexpanded template placeholder", tp.ID)
		}
		if strings.Contains(rendered, "<script>Title</script>") {
			t.Errorf("type %q failed to HTML-escape title", tp.ID)
		}
		if !strings.Contains(rendered, "/a/_libs/fonts.css") {
			t.Errorf("type %q does not load offline /a/_libs/fonts.css", tp.ID)
		}
		a, err := CreateFromType(tp.ID, "Demo "+tp.Name, "Test description", "test-agent")
		if err != nil {
			t.Fatalf("CreateFromType(%q): %v", tp.ID, err)
		}
		if a.Latest() == nil || a.Latest().Size < 2500 {
			t.Fatalf("CreateFromType(%q) published empty version", tp.ID)
		}
	}
}
