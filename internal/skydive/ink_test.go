package skydive

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
)

// board is a canvas over a display of 400 by 400 points, shown in half as many
// pixels.
type board struct {
	*testing.T
	Canvas
}

var boardFrame = Frame{W: 200, H: 200, Display: Rect{0, 0, 400, 400}}

func (b *board) try(raw string) error {
	b.Helper()
	if strings.HasPrefix(raw, "{") && !strings.Contains(raw, `"type"`) {
		raw = `{"type":"computer.ink",` + raw[1:]
	}
	c, err := ParseCommand(json.RawMessage(raw))
	if err != nil {
		b.Fatal(err)
	}
	if !IsDrawing(c) {
		b.Fatalf("%s isn't a drawing", raw)
	}
	return b.Do(c, boardFrame)
}

func (b *board) do(raws ...string) {
	b.Helper()
	for _, raw := range raws {
		if err := b.try(raw); err != nil {
			b.Fatalf("%s: %v", raw, err)
		}
	}
}

func (b *board) fails(raw, code string) {
	b.Helper()
	if err := b.try(raw); err == nil || !strings.Contains(fmt.Sprintf("%+v %v", err, err), code) {
		b.Errorf("%s: %v, not %s", raw, err, code)
	}
}

// seen is the drawings, one a line: kind, points, width or size.
func (b *board) seen() string {
	var out []string
	for _, s := range b.Shapes() {
		l := s.Kind
		for _, p := range s.Points {
			l += fmt.Sprintf(" %.0f,%.0f", p[0], p[1])
		}
		if s.Kind == "text" {
			l += " " + s.Text
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func (b *board) want(want string) {
	b.Helper()
	if got := b.seen(); got != want {
		b.Errorf("drawn:\n%s\nnot:\n%s", got, want)
	}
}

func TestInkDraws(t *testing.T) {
	b := &board{T: t}
	b.do(`{"tool":"text1","points":["30,28"],"color":"white","size":24.0,"text":"HELLO"}`,
		`{"tool":"pen","points":["25,23","105,23","105,58","25,58","25,23"],"color":"red","size":4}`,
		`{"tool":"pen","points":["30,68","102,68"],"color":"#0000ff"}`,
		`{"tool":"bg","points":["20,20","60,20"],"color":"yellow","size":10}`)
	b.want("stroke 40,40 120,40\ntext 60,56 HELLO\nstroke 50,46 210,46 210,116 50,116 50,46\nstroke 60,136 204,136")
	s := b.Shapes()
	white, _ := Colour("white")
	red, _ := Colour("red")
	if m := s[0]; m.Width != 20 || m.Stroke[3] != .5 {
		t.Errorf("a marker's isn't seen through: %+v", m)
	}
	if m := s[1]; !m.Bare || m.Size != 48 || m.Stroke != white {
		t.Errorf("the text: %+v", m)
	}
	if m := s[2]; m.Width != 8 || m.Stroke != red || m.Fill[3] != 0 {
		t.Errorf("the box: %+v", m)
	}
	// a pen stays as large as it was
	if m := s[3]; m.Width != 8 || m.Stroke != [4]float64{0, 0, 1, 1} {
		t.Errorf("the line under it: %+v", m)
	}
	b.do(`{"type":"computer.annotations.clear"}`)
	b.want("")
	b.do(`{"tool":"pen","points":["1,1","2,2"]}`)
	if m := b.Shapes()[0]; m.Stroke != [4]float64{0, 0, 1, 1} {
		t.Errorf("the pen forgot its colour: %+v", m)
	}
}

func TestInkGround(t *testing.T) {
	b := &board{T: t}
	b.Measure = func(Shape) (w, h float64) { return 50, 20 }
	b.do(`{"tool":"bg","gesture":"on","color":"yellow"}`,
		`{"tool":"text1","points":["10,10"],"text":"one"}`,
		`{"tool":"bg","gesture":"off"}`,
		`{"tool":"text1","points":["10,50"],"text":"two"}`)
	b.want("rect 16,19 74,41\ntext 20,20 one\ntext 20,100 two")
	yellow, _ := Colour("yellow")
	s := b.Shapes()
	if s[0].Fill != yellow || s[0].Stroke[3] != 0 {
		t.Errorf("the ground: %+v", s[0])
	}
	if s[1].Stroke != [4]float64{0, 0, 0, 1} || s[2].Stroke != [4]float64{1, 1, 1, 1} {
		t.Errorf("no colour was named: %v on yellow, %v on the screen", s[1].Stroke, s[2].Stroke)
	}
	// words don't run off the display
	b.Clear()
	b.do(`{"tool":"text1","points":["190,10"],"text":"far"}`)
	if m := b.Shapes()[0]; m.Points[0] != [2]float64{346, 20} || m.Wrap != 160 {
		t.Errorf("at the edge: %+v", m)
	}
}

func TestInkGestures(t *testing.T) {
	b := &board{T: t}
	b.fails(`{"tool":"pen","gesture":"down"}`, "invalid_command")
	b.do(`{"tool":"bg","gesture":"move","points":["30,9"]}`)
	b.want("")
	b.do(`{"tool":"bg","gesture":"down","points":[],"color":"#a8e6a3","size":24}`)
	b.want("stroke 60,18")
	b.do(`{"tool":"bg","gesture":"move","points":["50,9"]}`, `{"tool":"bg","gesture":"hold"}`, `{"tool":"bg","gesture":"lift"}`)
	b.want("stroke 60,18 100,18")
	b.do(`{"tool":"bg","gesture":"move","points":["70,9"]}`)
	b.want("stroke 60,18 100,18")
	// the hand takes another tool: the first stroke is over
	b.do(`{"tool":"pen1","gesture":"down","points":["1,1"]}`, `{"tool":"pen2","gesture":"move","points":["9,9"]}`, `{"tool":"pen1","gesture":"move","points":["5,5"]}`)
	b.want("stroke 60,18 100,18\nstroke 2,2")
}

func TestInkErases(t *testing.T) {
	b := &board{T: t}
	b.do(`{"tool":"pen","points":["10,50","110,50"],"size":2}`, `{"tool":"eraser","points":["50,40","50,60"],"size":10}`)
	// 40 to 60 of the rubber's 20 points, and the round ends of what is left
	b.want("stroke 20,100 88,100\nstroke 112,100 220,100")
	b.do(`{"tool":"eraser","points":["10,50","44,50"]}`)
	b.want("stroke 112,100 220,100")
	b.do(`{"tool":"eraser","points":["10,70","110,70"]}`)
	b.want("stroke 112,100 220,100")
	b.do(`{"tool":"eraser","points":["50,50","110,50"]}`)
	b.want("")
	b.do(`{"tool":"pen","points":["9,9"]}`, `{"tool":"eraser","points":["9,9"]}`)
	b.want("")
	// across it twice, the far end first; and over a part that is gone already
	b.do(`{"tool":"pen","points":["10,50","110,50"]}`, `{"tool":"eraser","points":["90,30","90,70","30,70","30,30"]}`)
	b.want("stroke 20,100 48,100\nstroke 72,100 168,100\nstroke 192,100 220,100")
	b.Clear()
	b.do(`{"tool":"pen","points":["10,50","110,50"]}`, `{"tool":"eraser","points":["80,50","20,50","20,30","50,30","50,50"]}`)
	b.want("stroke 20,100 28,100\nstroke 172,100 220,100")
	b.Clear()

	// over all between where it was and where it is now
	b.do(`{"tool":"pen","points":["50,20","50,80"]}`, `{"tool":"eraser","gesture":"down","points":["20,50"]}`, `{"tool":"eraser","gesture":"move","points":["80,50"]}`)
	b.want("stroke 100,40 100,88\nstroke 100,112 100,160")
	b.Clear()

	// a text goes with the half of it, in one go or two; a shape stays
	b.Measure = func(Shape) (w, h float64) { return 160, 20 }
	b.do(`{"type":"computer.line","from":[1,1],"to":[199,199]}`, `{"tool":"text1","points":["10,50"],"text":"words"}`)
	line := "line 2,2 398,398"
	b.do(`{"tool":"eraser","points":["10,55","30,55"],"size":12}`)
	b.want(line + "\ntext 20,100 words")
	b.do(`{"tool":"eraser","points":["10,55","30,55"]}`)
	b.want(line + "\ntext 20,100 words")
	b.do(`{"tool":"eraser","gesture":"down","points":["85,55"]}`, `{"tool":"eraser","gesture":"move","points":["88,55"]}`, `{"tool":"eraser","gesture":"lift"}`)
	b.want(line + "\ntext 20,100 words")
	b.do(`{"tool":"eraser","points":["70,55","60,55"]}`)
	b.want(line)
}

func TestInkSelects(t *testing.T) {
	b := &board{T: t}
	b.fails(`{"tool":"selection","points":["1,1","9,9"]}`, "nothing is selected")
	b.fails(`{"tool":"selection","gesture":"copy"}`, "nothing is selected")
	b.fails(`{"tool":"selection","gesture":"paste","points":["1,1"]}`, "nothing was copied")
	b.do(`{"tool":"pen","points":["10,10","20,10"]}`, `{"tool":"pen","points":["10,90","20,90"]}`)
	b.fails(`{"tool":"selection","points":["100,100","120,100","120,120","100,120"]}`, "nothing is drawn there")
	b.do(`{"tool":"selection","points":["5,5","25,5","25,15","5,15","5,5"]}`, `{"tool":"selection","points":["50,50","60,70"]}`)
	b.want("stroke 40,60 60,60\nstroke 20,180 40,180")
	b.do(`{"tool":"selection","gesture":"copy","points":[]}`, `{"tool":"selection","gesture":"paste","points":["100,100"]}`)
	b.want("stroke 40,60 60,60\nstroke 20,180 40,180\nstroke 190,200 210,200")
	// what was pasted is what is picked now
	b.do(`{"tool":"selection","gesture":"down","points":["100,100"]}`, `{"tool":"selection","gesture":"move","points":["100,105"]}`, `{"tool":"selection","gesture":"lift","points":["100,110"]}`)
	b.want("stroke 40,60 60,60\nstroke 20,180 40,180\nstroke 190,220 210,220")
	b.do(`{"tool":"selection","gesture":"cut"}`)
	b.want("stroke 40,60 60,60\nstroke 20,180 40,180")
	b.do(`{"type":"computer.annotations.clear"}`, `{"tool":"selection","gesture":"paste","points":["10,10"]}`, `{"tool":"selection","gesture":"paste"}`)
	b.want("stroke 10,20 30,20\nstroke 26,36 46,36")
	// and again beside that one, wherever it was moved to
	b.do(`{"tool":"selection","points":["10,10","50,50"]}`, `{"tool":"selection","gesture":"paste"}`)
	b.want("stroke 10,20 30,20\nstroke 106,116 126,116\nstroke 122,132 142,132")
}

func TestLassoPicks(t *testing.T) {
	b := &board{T: t}
	b.do(`{"type":"computer.line","from":[10,10],"to":[20,10]}`, `{"tool":"pen","points":["10,10","20,10"]}`, `{"tool":"pen","points":["10,30","20,30"]}`)
	// a third of one isn't it
	b.fails(`{"tool":"selection","points":["5,5","13,5","13,15","5,15"]}`, "nothing is drawn there")
	// most of one is; the shape there was drawn by another hand
	b.do(`{"tool":"selection","points":["5,5","17,5","17,15","5,15"]}`, `{"tool":"selection","points":["10,10","110,10"]}`)
	b.want("line 20,20 40,20\nstroke 220,20 240,20\nstroke 20,60 40,60")
	// the next is picked alone, by an outline that goes round twice too
	b.do(`{"tool":"selection","points":["5,25","25,25","25,35","5,35","5,25","25,25","25,35","5,35"]}`, `{"tool":"selection","points":["10,30","10,80"]}`)
	b.want("line 20,20 40,20\nstroke 220,20 240,20\nstroke 20,160 40,160")
}

func TestInkRefuses(t *testing.T) {
	b := &board{T: t}
	b.fails(`{"tool":"spray","points":["1,1"]}`, "no such ink tool")
	b.fails(`{"tool":"pen","gesture":"wave","points":["1,1"]}`, "no such ink gesture")
	b.fails(`{"tool":"pen","points":["1e999,1"]}`, "invalid_command")
	b.fails(`{"tool":"pen","points":["NaN,1"]}`, "invalid_command")
	b.fails(`{"tool":"pen","points":["here"]}`, "invalid_command")
	b.fails(`{"tool":"pen","points":[]}`, "invalid_command")
	b.fails(`{"tool":"text1","points":["1,1"],"text":" "}`, "invalid_command")
	b.want("")
	long := strings.TrimSuffix(strings.Repeat(`"1,1",`, maxPoints), ",")
	b.do(`{"tool":"pen","gesture":"down","points":[` + long + `]}`)
	b.fails(`{"tool":"pen","gesture":"move","points":["2,2"]}`, "too long a stroke")
	for range maxShapes - 1 {
		b.do(`{"tool":"pen","points":["1,1"]}`)
	}
	b.fails(`{"tool":"pen","points":["1,1"]}`, "too many drawings")
	b.fails(`{"type":"computer.line","from":[1,1],"to":[9,9]}`, "too many drawings")
}

// Shapes and ink are drawn on one canvas, which is one display's.
func TestCanvasKeeps(t *testing.T) {
	b := &board{T: t}
	b.do(`{"type":"computer.line","id":"a","from":[1,1],"to":[9,9]}`, `{"type":"computer.line","id":"a","from":[1,1],"to":[5,5]}`)
	b.want("line 2,2 10,10")
	b.do(`{"type":"computer.polyline","id":"a","points":[[9,9],[{"relative":5},9],[{"relative":0},{"relative":5}],[{"relative":-5},{"relative":-5}]]}`)
	b.want("polyline 18,18 28,18 28,28 18,18")
	b.do(`{"type":"computer.eraser"}`)
	b.want("")
	b.do(`{"tool":"pen","points":["1,1"]}`)
	c, _ := ParseCommand(json.RawMessage(`{"type":"computer.ink","tool":"pen","points":["3,3"]}`))
	if err := b.Do(c, Frame{W: 200, H: 200, Display: Rect{400, 0, 400, 400}}); err != nil {
		t.Fatal(err)
	}
	b.want("stroke 6,6")
}

// What the rubber goes over is what is near its path, tried point by point.
func TestCrossed(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	at := func() [2]float64 { return [2]float64{float64(r.Intn(41)), float64(r.Intn(41))} }
	met := 0
	for range 4000 {
		a, b, c, d, w := at(), at(), at(), at(), 1+9*r.Float64()
		lo, hi, ok := crossed(a, b, c, d, w)
		for i := range 101 {
			k := float64(i) / 100
			far := distance([2]float64{a[0] + k*(b[0]-a[0]), a[1] + k*(b[1]-a[1])}, [][2]float64{c, d}) - w
			in := ok && k >= lo && k <= hi
			if math.Abs(far) > 1e-6 && in != (far < 0) {
				t.Fatalf("%v–%v by %v–%v, %.2f wide: %v to %v (%v), but at %v it is %.3f off", a, b, c, d, w, lo, hi, ok, k, far)
			}
			if in {
				met++
			}
		}
	}
	if met == 0 {
		t.Error("none met")
	}
}
