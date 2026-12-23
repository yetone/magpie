package skydive

import (
	"encoding/json"
	"testing"
)

func TestShapes(t *testing.T) {
	f := Frame{W: 100, H: 100, Display: Rect{0, 0, 200, 200}}
	for _, c := range []struct {
		raw  string
		kind string
		n    int
		ok   bool
	}{
		{`{"type":"line","x1":1,"y1":2,"x2":3,"y2":4,"color":"blue"}`, "line", 2, true},
		{`{"type":"polyline","points":[[1,2],[3,4],{"x":5,"y":6}],"width":3}`, "polyline", 3, true},
		{`{"type":"circle","center":[50,50],"radius":10,"stroke":"#00ff0080"}`, "circle", 1, true},
		{`{"type":"arc","center":{"x":1,"y":2},"radius":4,"start_degrees":0,"end_degrees":90}`, "arc", 1, true},
		{`{"type":"platter","x":10,"y":10,"width":20,"height":5}`, "platter", 2, true},
		{`{"type":"computer.rect","rect":[10,10,30,20],"style":{"stroke":"red","width":2}}`, "rect", 2, true},
		{`{"type":"computer.box","from":[10,10],"to":[30,20]}`, "rect", 2, true},
		// the server's own, 2026-12-23
		{`{"style":{"stroke":"red","width":3.0},"type":"computer.rect","from":[82,35],"to":[92,43]}`, "rect", 2, true},
		{`{"style":{"stroke":"green","width":3.0},"type":"computer.line","from":[10,39],"to":[17,39]}`, "line", 2, true},
		{`{"type":"computer.platter","from":[52,20],"to":[76,30],"radius":20.0}`, "platter", 2, true},
		{`{"type":"computer.line","points":[10,10,30,20]}`, "line", 2, true},
		{`{"type":"computer.rect","origin":[10,10],"size":[20,10]}`, "rect", 2, true},
		{`{"type":"label","x":1,"y":1,"text":"Here","text_style":"title1"}`, "text", 1, true},
		{`{"type":"draw","shape":"circle","x":1,"y":1,"radius":2}`, "circle", 1, true},
		{`{"type":"circle","center":[1,1]}`, "", 0, false},
		{`{"type":"line","points":[[1,1]]}`, "", 0, false},
		{`{"type":"label","x":1,"y":1}`, "", 0, false},
		{`{"type":"polyline"}`, "", 0, false},
		{`{"type":"canvas"}`, "", 0, false},
	} {
		cmd, err := ParseCommand(json.RawMessage(c.raw))
		if err != nil {
			t.Fatal(err)
		}
		if !IsDrawing(cmd) {
			t.Errorf("%s isn't a drawing", c.raw)
		}
		s, err := ShapeOf(cmd, f)
		if (err == nil) != c.ok || s.Kind != c.kind || len(s.Points) != c.n {
			t.Errorf("%s: %+v %v", c.raw, s, err)
		}
		if c.ok && s.Points[0][0] < 2 {
			t.Errorf("%s: the picture's pixels weren't made points: %v", c.raw, s.Points)
		}
	}
	for s, want := range map[string]bool{"red": true, "#FF0000": true, "#ff000080": true, "#ff00": false, "#gg0000": false, "": false} {
		if _, ok := Colour(s); ok != want {
			t.Errorf("Colour(%q) = %v", s, ok)
		}
	}
	if c, _ := ParseCommand(json.RawMessage(`{"type":"click"}`)); IsDrawing(c) {
		t.Error("a click is a drawing")
	}
}

// The commands are what ChatGPT's server sent on 2026-12-23.
func TestShapesOfTheServer(t *testing.T) {
	f := Frame{W: 100, H: 100, Display: Rect{0, 0, 200, 200}}
	shape := func(raw string) Shape {
		t.Helper()
		cmd, err := ParseCommand(json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		s, err := ShapeOf(cmd, f)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		return s
	}
	red, _ := Colour("red")
	circle := shape(`{"style":{"stroke":"red","width":2.0},"type":"computer.circle","center":[82,22],"radius":25}`)
	if circle.Points[0] != [2]float64{164, 44} || circle.Radius != 50 || circle.Width != 4 || circle.Stroke != red || circle.Fill[3] != 0 {
		t.Errorf("circle: %+v", circle)
	}
	arc := shape(`{"style":{"stroke":"red","width":2.0},"type":"computer.arc","center":[82,22],"radius":25,"start_degrees":0,"end_degrees":360}`)
	if arc.Kind != "arc" || arc.Start != 0 || arc.End != 360 || arc.Radius != 50 {
		t.Errorf("arc: %+v", arc)
	}
	line := shape(`{"style":{"stroke":"red","width":2.0},"type":"computer.polyline","points":[[84,22],[84,23],[80,30]]}`)
	if len(line.Points) != 3 || line.Points[2] != [2]float64{160, 60} || line.Width != 4 {
		t.Errorf("polyline: %+v", line)
	}
	label := shape(`{"at":[85,21],"style":{"color":"red","text_style":"body"},"type":"computer.label","text":"here"}`)
	if label.Kind != "text" || label.Text != "here" || label.Points[0] != [2]float64{170, 42} || label.Size != 13 || label.Stroke != red {
		t.Errorf("label: %+v", label)
	}
}

func TestShapesLook(t *testing.T) {
	f := Frame{W: 100, H: 100, Display: Rect{0, 0, 200, 200}}
	shape := func(raw string) Shape {
		t.Helper()
		cmd, err := ParseCommand(json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		s, err := ShapeOf(cmd, f)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		return s
	}
	blue, _ := Colour("blue")
	none := [4]float64{}
	if s := shape(`{"type":"computer.fill","rect":[1,1,9,9],"style":{"color":"blue"}}`); s.Kind != "rect" || s.Fill != blue || s.Stroke != none {
		t.Errorf("a filled one: %+v", s)
	}
	// how wide a rectangle is and how thick its line
	if s := shape(`{"type":"computer.rect","x":10,"y":10,"width":20,"height":5,"style":{"stroke":"blue","width":3}}`); s.Width != 6 || s.Points[1] != [2]float64{60, 30} || s.Stroke != blue || s.Fill != none {
		t.Errorf("a rectangle's two widths: %+v", s)
	}
	if s := shape(`{"type":"computer.circle","center":[5,5],"radius":2,"style":{"fill":"blue"}}`); s.Fill != blue || s.Stroke != none {
		t.Errorf("a circle filled only: %+v", s)
	}
	pane := shape(`{"type":"computer.platter","rect":[10,10,50,40],"style":{"tint":"blue","radius":6}}`)
	if pane.Kind != "platter" || pane.Radius != 12 || pane.Fill[3] == 0 || pane.Fill[2] <= pane.Fill[0] {
		t.Errorf("platter: %+v", pane)
	}
	if !pane.On([2]float64{40, 40}) || pane.On([2]float64{140, 40}) || circleOn(shape) {
		t.Error("which labels stand on a platter")
	}
	big := shape(`{"type":"computer.label","at":[1,1],"text":"Hi","style":{"size":20,"font":"Menlo","emphasized":true,"color":"secondary"}}`)
	if big.Size != 40 || big.Font != "Menlo" || !big.Bold {
		t.Errorf("label: %+v", big)
	}
}

func circleOn(shape func(string) Shape) bool {
	return shape(`{"type":"computer.circle","center":[5,5],"radius":9}`).On([2]float64{10, 10})
}

// The names are the server's own list, each of them drawn or known.
func TestDrawingNames(t *testing.T) {
	for _, n := range DrawingNames() {
		c, err := ParseCommand(json.RawMessage(`{"type":"computer.` + n + `"}`))
		if err != nil {
			t.Fatal(err)
		}
		if n != "clear" && !IsDrawing(c) {
			t.Errorf("%s is offered and not drawn", n)
		}
	}
	if _, ok := hotkeyChord("spotlight", nil); !ok {
		t.Error("the server's shortcut isn't known")
	}
	for _, k := range []string{"backspace", "cmd", "ctrl", "delete", "down", "end", "enter", "escape", "fn", "home", "left", "option", "pagedown", "pageup", "right", "shift", "space", "tab", "up"} {
		_, key := KeyNamed(k, func(rune) (uint16, bool, bool) { return 0, false, false })
		_, mod := modAliases[k]
		if !key && !mod {
			t.Errorf("the server's key %q isn't known", k)
		}
	}
}
