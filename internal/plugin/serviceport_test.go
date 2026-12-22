package plugin

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// servicePlugin is a plugin with a host part and a page whose service
// names port, through the option "port" when option is set.
func servicePlugin(t *testing.T, name string, port int, option bool) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	sv := `{"port": ` + strconv.Itoa(port)
	if option {
		sv += `, "option": "port"`
	}
	sv += "}"
	pkg := `{"name": "` + name + `", "main": "index.js", "magpie": {"page": {"title": "` + name + `", "file": "page.html", "service": ` + sv + `}}}`
	for f, b := range map[string]string{"package.json": pkg, "index.js": "export default {}\n", "page.html": "<p>hi</p>\n"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// page-contributors and magpie-model-pulse both name 3498: the
// contributors wall's tab showed ModelPulse, whose host had the port. The
// later of two on one port runs on a free one of its own, the same each
// time it is asked; one the user put on a port, one that can't move and
// one off keep theirs.
func TestServicesOnOnePortMoveApart(t *testing.T) {
	t.Cleanup(func() { movedPorts.Lock(); movedPorts.by = nil; movedPorts.Unlock() })
	pulse := servicePlugin(t, "pulse", 3498, true)
	wall := servicePlugin(t, "wall", 3498, true)

	l := List{Plugins: []Entry{{Spec: pulse}, {Spec: wall, Options: map[string]any{"siteUrl": "x"}}}}
	m := MovedServices(l)
	if m[pulse] != nil {
		t.Errorf("the first on 3498 was moved: %+v", m[pulse])
	}
	w := m[wall]
	if w == nil || w.Option != "port" || w.Port == 3498 || w.Port <= 0 {
		t.Fatalf("the second on 3498: %+v, want a port of its own", w)
	}
	if again := MovedServices(l)[wall]; again == nil || again.Port != w.Port {
		t.Errorf("asked again, the second runs on %+v, want %d", again, w.Port)
	}
	got := w.Apply(l.Plugins[1].Options)
	if got["port"] != float64(w.Port) || got["siteUrl"] != "x" || l.Plugins[1].Options["port"] != nil {
		t.Errorf("Apply = %v (own options now %v)", got, l.Plugins[1].Options)
	}
	if got := hostOptions(wall, l.Plugins[1].Options, w); got["port"] != float64(w.Port) {
		t.Errorf("the host is handed %v, want port %d", got, w.Port)
	}

	// the order of plugins.json decides which keeps it
	if m := MovedServices(List{Plugins: []Entry{{Spec: wall}, {Spec: pulse}}}); m[wall] != nil || m[pulse] == nil {
		t.Errorf("wall first: %+v, want pulse moved", m)
	}
	// the first off: the second keeps its own
	if m := MovedServices(List{Plugins: []Entry{{Spec: pulse, Off: true}, {Spec: wall}}}); len(m) != 0 {
		t.Errorf("with the first off: %+v, want none moved", m)
	}
	// the package's own port written as an option is not the user's choice
	if m := MovedServices(List{Plugins: []Entry{{Spec: pulse}, {Spec: wall, Options: map[string]any{"port": float64(3498)}}}}); m[wall] == nil {
		t.Error("the second with port 3498 written out stayed on the first's port")
	}
	if m := MovedServices(List{Plugins: []Entry{{Spec: pulse}, {Spec: wall, Options: map[string]any{"port": "3498"}}}}); m[wall] == nil {
		t.Error("the second with port \"3498\" written out stayed on the first's port")
	}
	// a port the user chose stays theirs; one another's names moves off
	// it if it can
	chose := MovedServices(List{Plugins: []Entry{{Spec: pulse}, {Spec: wall, Options: map[string]any{"port": float64(4000)}}}})
	if len(chose) != 0 {
		t.Errorf("the second on a port the user set: %+v, want none moved", chose)
	}
	fixed := servicePlugin(t, "fixed", 3498, false)
	m = MovedServices(List{Plugins: []Entry{{Spec: pulse}, {Spec: fixed}}})
	if m[fixed] != nil || m[pulse] == nil {
		t.Errorf("one no option moves, after one that can move: %+v, want the movable one moved", m)
	}
}
