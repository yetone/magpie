package skydive

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
)

// maxShapes is the most drawings kept on the screen, maxPoints the most points
// of one.
const (
	maxShapes = 256
	maxPoints = 4096
)

// Canvas is what the model has drawn over a display. It is drawn on in either
// of two ways, by which the session was offered: shapes, one a command
// (drawing.go), or ink (computer.ink), a hand's tools: pens, a marker, a
// rubber, a lasso and a text.
//
// Nothing here draws on the screen or is safe to use from two goroutines.
type Canvas struct {
	// Measure says how large a text is written, in points; by the number of
	// its letters when nil.
	Measure func(s Shape) (w, h float64)

	view  Rect // the display the drawings are over
	marks []*mark
	clip  []*mark // cut or copied

	at     [2]float64 // where the hand is
	held   bool       // it has been somewhere
	open   *stroke    // being drawn, the tool still down
	ground [4]float64 // what the next texts stand on, none when clear
	nibs   map[string]nib
}

// mark is one drawing.
type mark struct {
	Shape
	ink    bool
	under  bool       // a marker's, below all the others
	ground [4]float64 // of a text
	picked bool       // by the lasso
	rubbed []bool     // the parts of a text the rubber went over
}

// nib is how a tool draws until it is told otherwise.
type nib struct {
	colour [4]float64
	size   float64 // in points
}

// stroke is one that isn't finished.
type stroke struct {
	tool string
	path [][2]float64
	mark *mark // of a tool that leaves one
}

// inked is a computer.ink command.
type inked struct {
	Tool    string  `json:"tool"`
	Gesture string  `json:"gesture"`
	Color   string  `json:"color"`
	Text    string  `json:"text"`
	Size    float64 `json:"size"`
	Points  []xy    `json:"points"`
}

// Do draws what c says, whose points are those of the picture f.
func (v *Canvas) Do(c Command, f Frame) error {
	if v.view != f.Display {
		v.Clear() // they were over another
		v.view = f.Display
	}
	switch c.Kind() {
	case "ink":
		return v.ink(c, f)
	case "eraser", "annotations.clear":
		v.Clear()
		return nil
	}
	s, err := ShapeOf(c, f)
	if err != nil {
		return err
	}
	for _, m := range v.marks {
		s.Bare = s.Bare || s.Kind == "text" && m.On(s.Points[0])
	}
	for _, m := range v.marks {
		if s.ID != "" && m.ID == s.ID {
			m.Shape = s
			return nil
		}
	}
	return v.add(&mark{Shape: s})
}

// Clear takes everything off. What was copied can still be pasted, and the
// tools stay as they are.
func (v *Canvas) Clear() { v.marks, v.open = nil, nil }

// Shapes are the drawings, the lowest first: what a marker drew and what texts
// stand on is below the rest.
func (v *Canvas) Shapes() []Shape {
	out := make([]Shape, 0, len(v.marks))
	for _, m := range v.marks {
		if m.under {
			out = append(out, m.Shape)
		}
	}
	for _, m := range v.marks {
		if m.ground[3] > 0 {
			a, b := v.box(m)
			out = append(out, Shape{Kind: "rect", Points: [][2]float64{{a[0] - 4, a[1] - 1}, {b[0] + 4, b[1] + 1}}, Radius: 3, Fill: m.ground})
		}
	}
	for _, m := range v.marks {
		if !m.under {
			out = append(out, m.Shape)
		}
	}
	return out
}

func (v *Canvas) add(ms ...*mark) error {
	if len(v.marks)+len(ms) > maxShapes {
		return fails("execution_failed", "too many drawings")
	}
	v.marks = append(v.marks, ms...)
	return nil
}

func (v *Canvas) ink(c Command, f Frame) error {
	var o inked
	if err := json.Unmarshal(c.Raw, &o); err != nil {
		return fails("invalid_command", err.Error())
	}
	pts, err := placed(o.Points, f)
	if err != nil {
		return err
	}
	tool, does := strings.ToLower(o.Tool), strings.ToLower(o.Gesture)
	if v.open != nil && v.open.tool != tool {
		v.open = nil // the hand took another tool
	}
	sx, _ := f.Scale()
	n := v.nib(tool, o, sx)
	switch {
	case strings.HasPrefix(tool, "text"):
		return v.write(o.Text, pts, n)
	case tool == "bg" && does == "on":
		v.ground = n.colour
		return nil
	case tool == "bg" && does == "off":
		v.ground = [4]float64{}
		return nil
	case tool == "selection" && (does == "copy" || does == "cut" || does == "paste"):
		return v.clipboard(does, pts)
	case strings.HasPrefix(tool, "pen"), tool == "bg", tool == "eraser", tool == "selection":
		return v.hand(tool, does, pts, n)
	}
	return fails("unsupported_command", "no such ink tool: "+o.Tool)
}

// nib is the tool's, with what the command says of it. A tool keeps its colour
// and size: the moves of a stroke name neither.
func (v *Canvas) nib(tool string, o inked, scale float64) nib {
	n, ok := v.nibs[tool]
	if !ok {
		n = nib{[4]float64{1, .23, .19, 1}, 4}
		switch {
		case strings.HasPrefix(tool, "text"):
			n = nib{size: 16}
		case tool == "bg":
			n = nib{[4]float64{1, .8, 0, 1}, 20}
		case tool == "eraser":
			n.size = 16
		}
	}
	if c, ok := Colour(o.Color); ok {
		n.colour = c
	}
	if o.Size > 0 {
		n.size = max(1, min(o.Size*scale, 200))
	}
	if v.nibs == nil {
		v.nibs = map[string]nib{}
	}
	v.nibs[tool] = n
	return n
}

// write puts a text's upper left corner at the point.
func (v *Canvas) write(text string, pts [][2]float64, n nib) error {
	if strings.TrimSpace(text) == "" || len(pts) == 0 {
		return fails("invalid_command", "a text without words or a place")
	}
	p := pts[0]
	m := &mark{ink: true, ground: v.ground, Shape: Shape{Kind: "text", Text: text, Size: max(8, n.size), Bare: true, Stroke: n.colour}}
	if n.colour[3] == 0 { // none was named: one that is read on its ground
		m.Stroke = [4]float64{1, 1, 1, 1}
		if g := v.ground; g[3] > 0 && .3*g[0]+.59*g[1]+.11*g[2] > .5 {
			m.Stroke = [4]float64{0, 0, 0, 1}
		}
	}
	// one that would run off the display goes on in a line below, or begins
	// further left
	m.Wrap = max(v.view.W-p[0]-8, 160)
	w, _ := v.measure(m.Shape)
	m.Points = [][2]float64{{max(0, min(p[0], v.view.W-w-4)), p[1]}}
	v.at, v.held = p, true
	return v.add(m)
}

func (v *Canvas) measure(s Shape) (w, h float64) {
	if v.Measure != nil {
		return v.Measure(s)
	}
	lines := 0
	for _, l := range strings.Split(s.Text, "\n") {
		n := 0.0
		for _, r := range l {
			if n += .58 * s.Size; r >= 0x2e80 {
				n += .42 * s.Size
			}
		}
		lines++
		if s.Wrap > 0 && n > s.Wrap {
			lines += int(n / s.Wrap)
			n = s.Wrap
		}
		w = max(w, n)
	}
	return w, 1.2 * s.Size * float64(lines)
}

// hand moves a tool: a whole stroke in one command, or down, over and up.
func (v *Canvas) hand(tool, does string, pts [][2]float64, n nib) error {
	defer func() {
		if len(pts) > 0 {
			v.at, v.held = pts[len(pts)-1], true
		}
	}()
	switch does {
	case "", "stroke":
		v.open = nil
		if len(pts) == 0 {
			return fails("invalid_command", "a stroke without points")
		}
		if tool == "selection" {
			return v.lasso(pts)
		}
		return v.draw(&stroke{tool: tool}, pts, n)
	case "down":
		if len(pts) == 0 {
			if !v.held {
				return fails("invalid_command", "the tool goes down nowhere")
			}
			pts = [][2]float64{v.at}
		}
		s := &stroke{tool: tool}
		if err := v.draw(s, pts, n); err != nil {
			return err
		}
		v.open = s
		return nil
	case "move", "hold", "lift":
		s := v.open
		if does == "lift" {
			v.open = nil
		}
		if s == nil {
			return nil // over the screen, the tool up
		}
		if err := v.draw(s, pts, n); err != nil {
			return err
		}
		if does != "lift" || tool != "selection" {
			return nil
		}
		if a, b, ok := v.picked(); ok && within(s.path[0], a, b, 8) {
			v.shift(s.path[0], s.path[len(s.path)-1])
			return nil
		}
		if len(s.path) < 3 {
			return fails("invalid_command", "a selection needs an outline")
		}
		return v.lasso(s.path)
	}
	return fails("unsupported_command", "no such ink gesture: "+does)
}

// draw goes on with s over pts.
func (v *Canvas) draw(s *stroke, pts [][2]float64, n nib) error {
	if len(pts) == 0 {
		return nil
	}
	if len(s.path)+len(pts) > maxPoints {
		return fails("execution_failed", "too long a stroke")
	}
	from := max(0, len(s.path)-1) // what is new of it begins where it was
	s.path = append(s.path, pts...)
	switch s.tool {
	case "selection":
	case "eraser":
		v.rub(s.path[from:], n.size/2)
	default:
		if s.mark == nil {
			m := &mark{ink: true, Shape: Shape{Kind: "stroke", Width: n.size, Stroke: n.colour}}
			if s.tool == "bg" {
				if m.under = true; m.Stroke[3] == 1 {
					m.Stroke[3] = .5 // what is marked is still read
				}
			}
			if err := v.add(m); err != nil {
				return err
			}
			s.mark = m
		}
		s.mark.Points = slices.Clone(s.path)
	}
	return nil
}

// rub takes off what a rubber of radius r goes over: that part of a stroke,
// and a text once half of it is gone.
func (v *Canvas) rub(path [][2]float64, r float64) {
	var left []*mark
	for _, m := range v.marks {
		switch {
		case m.ink && m.Kind == "stroke":
			left = append(left, m.without(path, r)...)
			continue
		case m.ink && m.Kind == "text":
			ps := v.samples(m)
			if len(m.rubbed) != len(ps) {
				m.rubbed = make([]bool, len(ps))
			}
			gone := 0
			for i, p := range ps {
				if m.rubbed[i] = m.rubbed[i] || distance(p, path) <= r; m.rubbed[i] {
					gone++
				}
			}
			if gone*2 >= len(ps) {
				continue
			}
		}
		left = append(left, m)
	}
	v.marks = left
}

// without is what is left of a stroke. The ends of a line are round, so each
// is cut half its width further.
func (m *mark) without(path [][2]float64, r float64) []*mark {
	if len(m.Points) == 1 {
		if distance(m.Points[0], path) <= r {
			return nil
		}
		return []*mark{m}
	}
	// the parts under the rubber, by how far along the stroke they are
	var cuts [][2]float64
	along := 0.0
	for i := 1; i < len(m.Points); i++ {
		a, b := m.Points[i-1], m.Points[i]
		n := math.Hypot(b[0]-a[0], b[1]-a[1])
		for j := range path {
			if lo, hi, ok := crossed(a, b, path[max(0, j-1)], path[j], r); ok {
				cuts = append(cuts, [2]float64{along + lo*n - m.Width/2, along + hi*n + m.Width/2})
			}
		}
		along += n
	}
	if len(cuts) == 0 {
		return []*mark{m}
	}
	slices.SortFunc(cuts, func(a, b [2]float64) int {
		if a[0] < b[0] {
			return -1
		}
		return 1
	})
	var out []*mark
	keep := func(from, to float64) {
		if to-from < 1 {
			return
		}
		p := *m
		p.Points = part(m.Points, from, to)
		out = append(out, &p)
	}
	from := 0.0
	for _, c := range cuts {
		keep(from, c[0])
		from = max(from, c[1])
	}
	keep(from, along)
	return out
}

// lasso picks what is drawn inside the outline, or moves what is picked when
// it is but a line.
func (v *Canvas) lasso(pts [][2]float64) error {
	if len(pts) < 3 {
		if _, _, ok := v.picked(); !ok || len(pts) < 2 {
			return fails("execution_failed", "nothing is selected")
		}
		v.shift(pts[0], pts[1])
		return nil
	}
	any := false
	for _, m := range v.marks {
		if !m.ink {
			continue
		}
		in, ps := 0, v.samples(m)
		for _, p := range ps {
			if inside(p, pts) {
				in++
			}
		}
		m.picked = in*2 >= len(ps)
		any = any || m.picked
	}
	if !any {
		return fails("execution_failed", "nothing is drawn there")
	}
	return nil
}

// picked is the corners of all that is picked.
func (v *Canvas) picked() (a, b [2]float64, ok bool) {
	var ms []*mark
	for _, m := range v.marks {
		if m.picked {
			ms = append(ms, m)
		}
	}
	a, b = v.around(ms)
	return a, b, len(ms) > 0
}

func (v *Canvas) shift(from, to [2]float64) {
	for _, m := range v.marks {
		if m.picked {
			m.Points = moved(m.Points, to[0]-from[0], to[1]-from[1])
		}
	}
}

func (v *Canvas) clipboard(does string, pts [][2]float64) error {
	if does == "paste" {
		if len(v.clip) == 0 {
			return fails("execution_failed", "nothing was copied")
		}
		dx, dy := 16.0, 16.0 // beside what it was copied from, or last pasted
		if len(pts) > 0 {
			a, b := v.around(v.clip)
			dx, dy = pts[0][0]-(a[0]+b[0])/2, pts[0][1]-(a[1]+b[1])/2
		}
		ms := make([]*mark, len(v.clip))
		for i, m := range v.clip {
			c := *m
			c.Points, c.rubbed, c.picked = moved(m.Points, dx, dy), slices.Clone(m.rubbed), true
			ms[i] = &c
		}
		old := v.marks
		if err := v.add(ms...); err != nil {
			return err
		}
		for _, m := range old {
			m.picked = false
		}
		v.clip = ms
		return nil
	}
	if _, _, ok := v.picked(); !ok {
		return fails("execution_failed", "nothing is selected")
	}
	v.clip = nil
	var left []*mark
	for _, m := range v.marks {
		if m.picked {
			c := *m
			v.clip = append(v.clip, &c)
			if does == "cut" {
				continue
			}
		}
		left = append(left, m)
	}
	v.marks = left
	return nil
}

// box is a mark's upper left and lower right corners.
func (v *Canvas) box(m *mark) (a, b [2]float64) {
	a, b = m.Points[0], m.Points[0]
	if m.Kind == "text" {
		w, h := v.measure(m.Shape)
		return a, [2]float64{a[0] + w, a[1] + h}
	}
	for _, p := range m.Points {
		a = [2]float64{min(a[0], p[0]), min(a[1], p[1])}
		b = [2]float64{max(b[0], p[0]), max(b[1], p[1])}
	}
	return a, b
}

func (v *Canvas) around(ms []*mark) (a, b [2]float64) {
	for i, m := range ms {
		p, q := v.box(m)
		if i == 0 {
			a, b = p, q
		}
		a = [2]float64{min(a[0], p[0]), min(a[1], p[1])}
		b = [2]float64{max(b[0], q[0]), max(b[1], q[1])}
	}
	return a, b
}

// samples are points spread evenly over a mark.
func (v *Canvas) samples(m *mark) [][2]float64 {
	var out [][2]float64
	if m.Kind == "text" {
		a, b := v.box(m)
		for y := range 3 {
			for x := range 16 {
				out = append(out, [2]float64{a[0] + (b[0]-a[0])*(float64(x)+.5)/16, a[1] + (b[1]-a[1])*(float64(y)+.5)/3})
			}
		}
		return out
	}
	n := length(m.Points)
	for i := range 33 {
		out = append(out, part(m.Points, n*float64(i)/32, n)[0])
	}
	return out
}

// placed makes the picture's pixels points of the display it shows. One that
// is relative counts from the one before.
func placed(ps []xy, f Frame) ([][2]float64, error) {
	sx, sy := f.Scale()
	out := make([][2]float64, 0, len(ps))
	var cx, cy float64
	for _, p := range ps {
		x, y := p.X.Value, p.Y.Value
		if p.X.Relative {
			x += cx
		}
		if p.Y.Relative {
			y += cy
		}
		if cx, cy = x, y; math.IsNaN(x-x) || math.IsNaN(y-y) { // no number, or without end
			return nil, fails("invalid_command", "a point that is no number")
		}
		out = append(out, [2]float64{x * sx, y * sy})
	}
	return out, nil
}

func moved(ps [][2]float64, dx, dy float64) [][2]float64 {
	out := make([][2]float64, len(ps))
	for i, p := range ps {
		out[i] = [2]float64{p[0] + dx, p[1] + dy}
	}
	return out
}

func within(p, a, b [2]float64, more float64) bool {
	return p[0] >= a[0]-more && p[0] <= b[0]+more && p[1] >= a[1]-more && p[1] <= b[1]+more
}

func length(ps [][2]float64) float64 {
	n := 0.0
	for i := 1; i < len(ps); i++ {
		n += math.Hypot(ps[i][0]-ps[i-1][0], ps[i][1]-ps[i-1][1])
	}
	return n
}

// part is the line from one length along it to another.
func part(ps [][2]float64, from, to float64) [][2]float64 {
	var out [][2]float64
	along := 0.0
	for i := 1; i < len(ps); i++ {
		a, b := ps[i-1], ps[i]
		n := math.Hypot(b[0]-a[0], b[1]-a[1])
		at := func(l float64) [2]float64 {
			k := (l - along) / n
			return [2]float64{a[0] + k*(b[0]-a[0]), a[1] + k*(b[1]-a[1])}
		}
		if n > 0 && along+n >= from && along <= to {
			if len(out) == 0 {
				out = append(out, at(max(from, along)))
			}
			if to <= along+n {
				return append(out, at(to))
			}
			out = append(out, b)
		}
		along += n
	}
	if len(out) == 0 {
		return ps[len(ps)-1:]
	}
	return out
}

// distance is how far p is from the path.
func distance(p [2]float64, path [][2]float64) float64 {
	d := math.Inf(1)
	for i := range path {
		a, b := path[max(0, i-1)], path[i]
		dx, dy := b[0]-a[0], b[1]-a[1]
		k := 0.0
		if n := dx*dx + dy*dy; n > 0 {
			k = max(0, min(1, ((p[0]-a[0])*dx+(p[1]-a[1])*dy)/n))
		}
		d = min(d, math.Hypot(p[0]-a[0]-k*dx, p[1]-a[1]-k*dy))
	}
	return d
}

// crossed is the part of the line a–b, each end from 0 to 1, that is no
// further than r from the line c–d. That is all of one piece: what is near a
// line has no dents.
func crossed(a, b, c, d [2]float64, r float64) (lo, hi float64, ok bool) {
	lo, hi = math.Inf(1), math.Inf(-1)
	take := func(l, h float64) {
		if l, h = max(l, 0), min(h, 1); l <= h {
			lo, hi, ok = min(lo, l), max(hi, h), true
		}
	}
	dx, dy := b[0]-a[0], b[1]-a[1]
	for _, e := range [][2]float64{c, d} { // the round ends
		ex, ey := a[0]-e[0], a[1]-e[1]
		p, q, s := dx*dx+dy*dy, ex*dx+ey*dy, ex*ex+ey*ey-r*r
		if p == 0 {
			if s <= 0 {
				take(0, 1)
			}
		} else if k := q*q - p*s; k >= 0 {
			take((-q-math.Sqrt(k))/p, (-q+math.Sqrt(k))/p)
		}
	}
	n := math.Hypot(d[0]-c[0], d[1]-c[1])
	if n == 0 {
		return lo, hi, ok
	}
	// what is between them: how far along c–d and how far beside it
	ux, uy := (d[0]-c[0])/n, (d[1]-c[1])/n
	l, h := 0.0, 1.0
	for _, x := range [][4]float64{
		{(a[0]-c[0])*ux + (a[1]-c[1])*uy, dx*ux + dy*uy, 0, n},
		{(a[1]-c[1])*ux - (a[0]-c[0])*uy, dy*ux - dx*uy, -r, r},
	} {
		if x[1] == 0 {
			if x[0] < x[2] || x[0] > x[3] {
				return lo, hi, ok
			}
			continue
		}
		s, t := (x[2]-x[0])/x[1], (x[3]-x[0])/x[1]
		l, h = max(l, min(s, t)), min(h, max(s, t))
	}
	take(l, h)
	return lo, hi, ok
}

// inside says p is in the outline, a part it goes round twice too.
func inside(p [2]float64, outline [][2]float64) bool {
	turns := 0
	for i, b := range outline {
		a := outline[(i+len(outline)-1)%len(outline)]
		side := (b[0]-a[0])*(p[1]-a[1]) - (p[0]-a[0])*(b[1]-a[1])
		if a[1] <= p[1] && b[1] > p[1] && side > 0 {
			turns++
		} else if a[1] > p[1] && b[1] <= p[1] && side < 0 {
			turns--
		}
	}
	return turns != 0
}

// shows says whether drawings are on the screen once c is done, when that is
// known by c alone.
func shows(c Command) (on, known bool) {
	switch c.Kind() {
	case "clear", "eraser", "annotations.clear":
		return false, true
	case "ink":
		var o inked
		_ = json.Unmarshal(c.Raw, &o)
		switch o.Gesture {
		case "", "stroke", "down", "paste":
			return true, o.Tool != "eraser" && (o.Tool != "selection" || o.Gesture == "paste")
		}
		return false, false
	}
	return true, IsDrawing(c)
}
