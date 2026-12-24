package skydive

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
)

// Shape is one drawing on the screen, in points of its display.
type Shape struct {
	ID     string       `json:"id"`
	Kind   string       `json:"kind"` // line, polyline, stroke, circle, arc, rect, platter, text
	Points [][2]float64 `json:"points,omitempty"`
	Radius float64      `json:"radius,omitempty"`
	Start  float64      `json:"start,omitempty"` // of an arc, in degrees
	End    float64      `json:"end,omitempty"`
	Text   string       `json:"text,omitempty"`
	Size   float64      `json:"size,omitempty"`
	Font   string       `json:"font,omitempty"`
	Bold   bool         `json:"bold,omitempty"`
	Bare   bool         `json:"bare,omitempty"` // a label on a platter, or ink: with no ground of its own
	Wrap   float64      `json:"wrap,omitempty"` // how wide a text's lines may be, 420 when 0
	Width  float64      `json:"width,omitempty"`
	Stroke [4]float64   `json:"stroke"`
	Fill   [4]float64   `json:"fill"`
}

// DrawingNames are the drawing commands the engine offers: ink, which the
// vendor's own client draws with too. Its server knows shapes as well (arc,
// box, circle, clear, fill, label, line, platter, polyline, rect), which are
// drawn when they come.
func DrawingNames() []string { return []string{"ink", "annotations.clear"} }

// drawKinds are the commands that draw, by the kind of shape each makes.
var drawKinds = map[string]string{
	"line": "line", "polyline": "polyline", "stroke": "stroke", "pen": "stroke", "circle": "circle", "arc": "arc", "angle": "arc",
	"rect": "rect", "rectangle": "rect", "box": "rect", "fill": "rect", "platter": "platter", "label": "text", "text_label": "text", "annotation": "text", "canvas": "canvas",
}

// drawKind is the shape a command draws, "" for none. "draw" and
// "draw.circle" name the shape in a field of their own or after the dot.
func drawKind(c Command) string {
	k := c.Kind()
	if k == "draw" || k == "drawing" {
		var o struct{ Shape, Kind, Tool string }
		_ = json.Unmarshal(c.Raw, &o)
		for _, s := range []string{o.Shape, o.Kind, o.Tool, c.Name} {
			if s != "" {
				k = s
				break
			}
		}
	}
	for _, p := range []string{"draw.", "drawing.", "canvas.", "annotation."} {
		k = strings.TrimPrefix(k, p)
	}
	return drawKinds[strings.ToLower(k)]
}

// IsDrawing says a command draws on the screen or takes a drawing off it.
func IsDrawing(c Command) bool {
	k := c.Kind()
	return k == "ink" || k == "annotations.clear" || drawKind(c) != "" || k == "eraser" || strings.HasPrefix(k, "draw") || strings.HasPrefix(k, "canvas")
}

// xy reads a point: [x, y], {"x":…,"y":…}, each number a Coord, or "x,y".
type xy struct{ X, Y Coord }

func (p *xy) UnmarshalJSON(b []byte) error {
	var a []Coord
	if json.Unmarshal(b, &a) == nil && len(a) == 2 {
		p.X, p.Y = a[0], a[1]
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) == nil {
		x, y, _ := strings.Cut(s, ",")
		var err, err2 error
		p.X.Value, err = strconv.ParseFloat(strings.TrimSpace(x), 64)
		p.Y.Value, err2 = strconv.ParseFloat(strings.TrimSpace(y), 64)
		return errors.Join(err, err2)
	}
	var o struct{ X, Y Coord }
	if err := json.Unmarshal(b, &o); err != nil {
		return err
	}
	p.X, p.Y = o.X, o.Y
	return nil
}

// drawn is a drawing command's fields: its own, and those of its style.
type drawn struct{ own, style map[string]json.RawMessage }

func readDrawn(raw json.RawMessage) (d drawn, err error) {
	if err = json.Unmarshal(raw, &d.own); err != nil {
		return d, err
	}
	// a style is an object ({"stroke":"red","width":2}), or a text style's name
	if json.Unmarshal(d.own["style"], &d.style) != nil {
		d.style = nil
		if _, ok := d.own["text_style"]; !ok {
			d.own["text_style"] = d.own["style"]
		}
	}
	return d, nil
}

// text is the first of the fields that is a text, the style's before the
// command's own.
func (d drawn) text(names ...string) string {
	for _, n := range names {
		for _, m := range []map[string]json.RawMessage{d.style, d.own} {
			var s string
			if json.Unmarshal(m[n], &s) == nil && s != "" {
				return s
			}
		}
	}
	return ""
}

func numberIn(m map[string]json.RawMessage, names ...string) (float64, bool) {
	for _, n := range names {
		var v *float64
		if json.Unmarshal(m[n], &v) == nil && v != nil {
			return *v, true
		}
	}
	return 0, false
}

func (d drawn) number(names ...string) (float64, bool) {
	if v, ok := numberIn(d.style, names...); ok {
		return v, true
	}
	return numberIn(d.own, names...)
}

func (d drawn) point(names ...string) (xy, bool) {
	for _, n := range names {
		var p *xy
		if json.Unmarshal(d.own[n], &p) == nil && p != nil {
			return *p, true
		}
	}
	return xy{}, false
}

// places are the points a drawing goes by, in the picture's pixels and as
// the command has them.
func (d drawn) places(c Command) []xy {
	pair := func(v []Coord) []xy { return []xy{{v[0], v[1]}, {v[2], v[3]}} }
	if v := make([]Coord, 4); func() bool {
		for i, n := range []string{"x1", "y1", "x2", "y2"} {
			if d.own[n] == nil || json.Unmarshal(d.own[n], &v[i]) != nil {
				return false
			}
		}
		return true
	}() {
		return pair(v)
	}
	for _, n := range [][2]string{{"from", "to"}, {"start", "end"}, {"top_left", "bottom_right"}, {"min", "max"}} {
		p, ok := d.point(n[0])
		q, ok2 := d.point(n[1])
		if ok && ok2 {
			return []xy{p, q}
		}
	}
	for _, n := range []string{"rect", "box", "bounds", "frame", "corners", "line", "points"} {
		var v []Coord
		if json.Unmarshal(d.own[n], &v) == nil && len(v) == 4 {
			return pair(v)
		}
		var ps []xy
		if json.Unmarshal(d.own[n], &ps) == nil && len(ps) > 0 {
			if o, ok := d.point("origin"); ok {
				for i := range ps { // the first counts from there, the others from the one before
					if i == 0 && ps[i].X.Relative {
						ps[i].X = Coord{Value: ps[i].X.Value + o.X.Value}
					}
					if i == 0 && ps[i].Y.Relative {
						ps[i].Y = Coord{Value: ps[i].Y.Value + o.Y.Value}
					}
				}
			}
			return ps
		}
	}
	if p, ok := d.point("center", "at", "origin", "position"); ok {
		return []xy{p}
	}
	if c.X != nil && c.Y != nil {
		return []xy{{*c.X, *c.Y}}
	}
	return nil
}

// ShapeOf reads a drawing command. The picture's pixels become points of
// the display it shows; one whose fields don't say where to draw fails.
func ShapeOf(c Command, f Frame) (Shape, error) {
	kind := drawKind(c)
	d, err := readDrawn(c.Raw)
	if err != nil {
		return Shape{}, fails("invalid_command", err.Error())
	}
	if kind == "" || kind == "canvas" {
		return Shape{}, fails("unsupported_command", c.Type)
	}
	sx, sy := f.Scale()
	s := Shape{ID: d.text("drawing_id", "id", "label_id"), Kind: kind, Text: d.text("text", "title")}
	if s.Points, err = placed(d.places(c), f); err != nil {
		return Shape{}, err
	}
	if len(s.Points) == 0 {
		return Shape{}, fails("invalid_command", "a drawing without a place")
	}
	// a rectangle's own width is how wide it is, a style's how thick its line
	line, hasLine := numberIn(d.style, "width", "line_width")
	if !hasLine {
		line, hasLine = numberIn(d.own, "line_width")
	}
	own, hasOwn := numberIn(d.own, "width")
	corners := kind == "rect" || kind == "platter"
	if corners && len(s.Points) == 1 {
		h, ok := numberIn(d.own, "height")
		if size, is := d.point("size"); is && !ok {
			own, h, hasOwn, ok = size.X.Value, size.Y.Value, true, true
		}
		if !hasOwn || !ok {
			return Shape{}, fails("invalid_command", "a rectangle without a size")
		}
		s.Points = append(s.Points, [2]float64{s.Points[0][0] + own*sx, s.Points[0][1] + h*sy})
		hasOwn = false
	}
	if !hasLine && hasOwn {
		line, hasLine = own, true
	}
	s.Width = 4
	if hasLine {
		s.Width = line * sx
	}
	s.Width = math.Max(1, math.Min(s.Width, 200))
	radius, hasRadius := d.number("radius", "corner_radius")
	switch kind {
	case "circle", "arc":
		if radius <= 0 {
			return Shape{}, fails("invalid_command", "a circle without a radius")
		}
		s.Radius = radius * sx
		s.End = 360
		if kind == "arc" {
			s.Start, _ = d.number("start_degrees", "start")
			if v, ok := d.number("end_degrees", "end"); ok {
				s.End = v
			} else if v, ok := d.number("degrees"); ok {
				s.End = s.Start + v
			}
		}
	case "rect", "platter":
		if kind == "platter" && !hasRadius {
			radius = 12
		}
		s.Radius = math.Max(0, radius*sx)
	case "text":
		if s.Text == "" {
			return Shape{}, fails("invalid_command", "a label without text")
		}
		s.Size = textSize(d.text("text_style"))
		if v, ok := d.number("size"); ok && v > 0 {
			s.Size = math.Max(8, math.Min(v*sy, 200))
		}
		s.Font = d.text("font")
		for _, m := range []map[string]json.RawMessage{d.style, d.own} {
			if string(m["emphasized"]) == "true" {
				s.Bold = true
			}
		}
	}
	if (kind == "line" || kind == "polyline" || corners) && len(s.Points) < 2 {
		return Shape{}, fails("invalid_command", "a "+kind+" needs two points")
	}
	s.look(d, strings.HasSuffix(strings.ToLower(c.Kind()), "fill"))
	return s, nil
}

// look gives a shape its colours: red where the command names none or one
// that isn't known. A filled one has a line only when it names the line's.
func (s *Shape) look(d drawn, filled bool) {
	fill, hasFill := Colour(d.text("fill"))
	stroke, hasStroke := Colour(d.text("stroke"))
	plain, hasPlain := Colour(d.text("color", "tint"))
	if !hasPlain {
		plain = [4]float64{1, .23, .19, 1}
	}
	switch {
	case s.Kind == "platter":
		// a dark pane that labels are read on, tinted when it is asked for
		s.Fill = [4]float64{.11, .11, .12, .86}
		if hasFill && !hasPlain {
			plain, hasPlain = fill, true
		}
		if hasPlain {
			for i := range 3 {
				s.Fill[i] = s.Fill[i]*.6 + plain[i]*.4
			}
		}
		s.Stroke, s.Width = [4]float64{1, 1, 1, .18}, 1
		return
	case filled:
		s.Fill, s.Stroke = plain, stroke
		if hasFill {
			s.Fill = fill
		} else if hasStroke && !hasPlain {
			s.Fill = stroke
		}
		return
	}
	s.Stroke, s.Fill = plain, fill
	if hasStroke {
		s.Stroke = stroke
	} else if hasFill && !hasPlain {
		s.Stroke = [4]float64{}
	}
}

// On says a label at p stands on the platter s, whose pane it is read on.
func (s Shape) On(p [2]float64) bool {
	if s.Kind != "platter" || len(s.Points) < 2 {
		return false
	}
	a, b := s.Points[0], s.Points[1]
	return p[0] >= min(a[0], b[0]) && p[0] <= max(a[0], b[0]) && p[1] >= min(a[1], b[1]) && p[1] <= max(a[1], b[1])
}

func first(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// textSize is a text style's size in points, as macOS sets them.
func textSize(style string) float64 {
	switch strings.ToLower(style) {
	case "largetitle":
		return 26
	case "title1", "title":
		return 22
	case "title2":
		return 17
	case "title3":
		return 15
	case "callout":
		return 12
	case "subheadline":
		return 11
	case "footnote", "caption1", "caption2", "caption":
		return 10
	case "body", "headline":
		return 13
	}
	return 16
}

var colours = map[string][3]float64{
	"red": {1, .23, .19}, "orange": {1, .58, 0}, "yellow": {1, .8, 0}, "green": {.2, .78, .35}, "mint": {0, .78, .75},
	"teal": {.19, .69, .78}, "cyan": {.2, .68, .9}, "blue": {0, .48, 1}, "indigo": {.35, .34, .84}, "purple": {.69, .32, .87},
	"pink": {1, .18, .33}, "brown": {.64, .52, .37}, "white": {1, 1, 1}, "black": {0, 0, 0}, "gray": {.56, .56, .58}, "grey": {.56, .56, .58},
	"primary": {1, 1, 1}, "secondary": {.78, .78, .8}, // of a text, which stands on a dark ground
}

// Colour reads a colour's name, #RRGGBB or #RRGGBBAA.
func Colour(s string) ([4]float64, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if c, ok := colours[s]; ok {
		return [4]float64{c[0], c[1], c[2], 1}, true
	}
	h, ok := strings.CutPrefix(s, "#")
	if !ok || len(h) != 6 && len(h) != 8 {
		return [4]float64{}, false
	}
	out := [4]float64{3: 1}
	for i := 0; i*2 < len(h); i++ {
		n, err := strconv.ParseUint(h[i*2:i*2+2], 16, 8)
		if err != nil {
			return [4]float64{}, false
		}
		out[i] = float64(n) / 255
	}
	return out, true
}
