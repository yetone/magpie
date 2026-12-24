package skydive

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	builtIn = Display{ID: 1, Name: "Built-in", Main: true, Rect: Rect{0, 0, 1920, 1080}}
	beside  = Display{ID: 2, Name: "Side", Rect: Rect{1920, 0, 1000, 2000}}
	left    = Display{ID: 3, Name: "Left", Rect: Rect{-1440, -300, 1440, 900}}
)

func TestShotOf(t *testing.T) {
	two := []Display{beside, builtIn}
	for name, c := range map[string]struct {
		ds       []Display
		want, on uint32
		shown    uint32 // 0 for none
		strip    bool
	}{
		"the main one first":  {two, 0, 0, 1, true},
		"as it was":           {two, 0, 2, 2, true},
		"what it was is gone": {two, 0, 3, 1, true},
		"the one chosen":      {two, 2, 1, 2, false},
		"that one is gone":    {two, 3, 2, 1, false},
		"one display":         {[]Display{beside}, 0, 0, 2, false},
		"none":                {nil, 0, 1, 0, false},
	} {
		s, ok := shotOf(c.ds, c.want, c.on)
		if s.ID != c.shown || ok != (c.shown != 0) || (s.all != nil) != c.strip || (s.frame.Side > 0) != c.strip {
			t.Errorf("%s: %+v, %v", name, s, ok)
		}
		if ok && s.frame.Display != s.Rect {
			t.Errorf("%s: a picture of %v", name, s.frame.Display)
		}
	}
	a, _ := shotOf(two, 0, 1)
	for name, b := range map[string]shot{
		"another shown": func() shot { s, _ := shotOf(two, 0, 2); return s }(),
		"no strip":      func() shot { s, _ := shotOf(two, 1, 1); return s }(),
		"one moved": func() shot {
			o := beside
			o.Y++
			s, _ := shotOf([]Display{o, builtIn}, 0, 1)
			return s
		}(),
		"one more": func() shot { s, _ := shotOf([]Display{beside, builtIn, left}, 0, 1); return s }(),
	} {
		if a.same(b) || !b.same(b) {
			t.Errorf("%s: taken for the same", name)
		}
	}
}

// The picture with the strip is no larger than one without, and what it shows
// of the display has its shape, where a point is a point.
func TestFrameBeside(t *testing.T) {
	for _, d := range []Rect{{0, 0, 1920, 1080}, {0, 0, 1512, 982}, {-1080, 0, 1080, 1920}, {0, 0, 3840, 1080}, {0, 0, 800, 600}} {
		f := FrameBeside(d)
		if f.Side != 128 || f.W%16 != 0 || f.H%16 != 0 || f.W > maxSide || f.H > maxSide {
			t.Errorf("%v is sent as %+v", d, f)
		}
		if off := math.Abs(float64(f.W-f.Side)/float64(f.H)/(d.W/d.H) - 1); off > .035 {
			t.Errorf("%v as %+v is out of shape by %.3f", d, f, off)
		}
	}
	f := FrameBeside(Rect{-1920, 100, 1920, 1080})
	if f.W != 1280 || f.H != 656 {
		t.Fatalf("%+v", f)
	}
	for _, p := range [][4]float64{{0, 0, -1920, 100}, {576, 328, -960, 640}, {1152, 656, -1, 1179}} {
		x, y, ok := f.ToDesktop(p[0], p[1])
		if !ok || x != p[2] || y != p[3] || f.InStrip(p[0], p[1]) {
			t.Errorf("%v is %v,%v, %v", p, x, y, ok)
		}
	}
	if x, y := f.ToPicture(-960, 640); x != 576 || y != 328 {
		t.Errorf("the middle is at %v,%v", x, y)
	}
	if sx, sy := f.Scale(); sx != 1920.0/1152 || sy != 1080.0/656 {
		t.Errorf("a pixel spans %v,%v", sx, sy)
	}
	if _, _, ok := f.ToDesktop(1153, 5); ok || !f.InStrip(1153, 5) || !f.InStrip(1280, 656) || f.InStrip(1281, 5) || f.InStrip(1200, -1) || f.InStrip(1200, 657) {
		t.Error("what is in the strip isn't told from what isn't")
	}
	if FrameFor(f.Display).InStrip(1279, 5) {
		t.Error("a strip where there is none")
	}
}

func TestThumbs(t *testing.T) {
	s, _ := shotOf([]Display{builtIn, beside}, 0, 2)
	if got, want := (shot{Display: s.Display, all: s.all}).thumbs(FrameBeside(builtIn.Rect)), []Thumb{{1, 1160, 8, 112, 62, false}, {2, 1188, 78, 56, 112, true}}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	many := []Display{builtIn, left}
	for i := range 12 {
		many = append(many, Display{ID: uint32(10 + i), Rect: Rect{float64(2000 * i), 3000, 1080, 1920}})
	}
	for _, ds := range [][]Display{{builtIn, beside}, {left, builtIn, beside}, many} {
		for _, d := range ds {
			s, _ := shotOf(ds, 0, d.ID)
			for _, f := range []Frame{s.frame, {W: 2240, H: 1148, Side: 224, Display: d.Rect}} {
				end, on := 0, 0
				for i, b := range s.thumbs(f) {
					if b.X%2+b.Y%2+b.W%2+b.H%2 != 0 || b.W < 2 || b.H < 2 || b.X <= f.W-f.Side || b.X+b.W >= f.W || b.Y <= end || b.Y+b.H >= f.H || b.ID != ds[i].ID {
						t.Errorf("%d of %d in %+v: %+v, after %d", i, len(ds), f, b, end)
					}
					if end = b.Y + b.H; b.On {
						on++
						if b.ID != d.ID {
							t.Errorf("%d is marked, not %d", b.ID, d.ID)
						}
					}
					if id, ok := s.thumbAt(f, float64(b.Y+b.H/2)); id != b.ID || !ok {
						t.Errorf("the middle of %d is of %d", b.ID, id)
					}
				}
				if on != 1 {
					t.Errorf("%d are marked", on)
				}
			}
		}
	}
	f := s.frame
	if _, ok := s.thumbAt(f, float64(f.H)-1); ok {
		t.Error("a display below the last one")
	}
	if s, _ := shotOf([]Display{builtIn, beside}, 1, 0); s.thumbs(s.frame) != nil {
		t.Error("a strip for the one display chosen")
	}
}

func TestDisplayList(t *testing.T) {
	s, _ := shotOf([]Display{builtIn, beside, left}, 0, 1)
	want := `Coordinates are pixels in the image.
Display IDs in thumbnail order (left,top,right,bottom in desktop points):
1=(0,0,1920,1080) SIZE=12.0
2=(1920,0,2920,2000) SIZE=12.8
3=(-1440,-300,0,600) SIZE=16.0
`
	if got := contextText(Config{Model: ModelDefault}, s, time.Now()); !strings.Contains(got, want) {
		t.Errorf("told %q", got)
	}
	if got := contextText(Config{Model: "claude/some-model"}, s, time.Now()); !strings.Contains(got, "several displays") || strings.Contains(got, "SIZE") {
		t.Errorf("one that is given stills is told %q", got)
	}
	s, _ = shotOf([]Display{builtIn, beside}, 2, 1)
	if got := contextText(Config{Model: "claude/some-model"}, s, time.Now()); strings.Contains(got, "displays") {
		t.Errorf("one shown a single display is told %q", got)
	}
}

func TestSview(t *testing.T) {
	s, _ := shotOf([]Display{builtIn, beside, left}, 0, 2)
	for _, c := range []struct {
		x, y float64
		want []byte
	}{
		{100, 200.7, []byte{2, 1, 0, 0, 0, 100, 0, 0, 0, 200}},
		{1920, 1999, []byte{2, 2, 0, 0, 7, 128, 0, 0, 7, 207}},
		{-1.5, -300, []byte{2, 3, 255, 255, 255, 254, 255, 255, 254, 212}},
		{-9000, 5, []byte{2, 2, 255, 255, 220, 216, 0, 0, 0, 5}}, // on none
	} {
		kinds, said := units(t, s.sview(c.x, c.y))
		if !bytes.Equal(kinds, []byte{6}) || len(said) != 1 {
			t.Fatalf("units % x", kinds)
		}
		if want := append(slices.Clone(sviewID[:]), c.want...); !bytes.Equal(said[0], want) {
			t.Errorf("at %v,%v it says % x, want % x", c.x, c.y, said[0], want)
		}
	}
	if s, _ := shotOf([]Display{builtIn, beside}, 2, 2); s.sview(1, 1) != nil {
		t.Error("told of the displays when it is shown the one chosen")
	}
}

// By the small pictures only the display shown changes: nothing is done on
// the desktop, where what is under the pointer isn't what the model sees.
func TestSmallPictureCommands(t *testing.T) {
	s, _ := shotOf([]Display{builtIn, beside}, 0, 1)
	const second = `"x":1200,"y":120`
	for _, c := range []struct {
		name  string
		raw   []string
		turns []uint32
		did   string
		code  string // of the last
	}{
		{"a click", []string{`{"type":"computer.click",` + second + `}`}, []uint32{2}, "", ""},
		{"a move, and a click there", []string{`{"type":"computer.move",` + second + `}`, `{"type":"computer.click"}`}, []uint32{2}, "", ""},
		{"a move alone", []string{`{"type":"computer.move",` + second + `}`}, nil, "", ""},
		{"a second click", []string{`{"type":"computer.click",` + second + `}`, `{"type":"computer.click"}`}, []uint32{2}, "left+1@100,100 left-1@100,100", ""},
		{"a second click after a move", []string{`{"type":"computer.move",` + second + `}`, `{"type":"computer.click"}`, `{"type":"computer.click"}`}, []uint32{2}, "left+1@100,100 left-1@100,100", ""},
		{"a move away before it", []string{`{"type":"computer.move",` + second + `}`, `{"type":"computer.move","x":576,"y":328}`, `{"type":"computer.click"}`}, nil, "left+1@960,540 left-1@960,540", ""},
		{"a key before it", []string{`{"type":"computer.move",` + second + `}`, `{"type":"computer.press","key":"return"}`, `{"type":"computer.click"}`}, []uint32{2}, "36+ 36-", ""},
		{"below them all", []string{`{"type":"computer.click","x":1200,"y":640}`}, nil, "", "execution_failed"},
		{"above them all", []string{`{"type":"computer.click","x":1200,"y":1}`}, nil, "", "execution_failed"},
		{"a drag to one", []string{`{"type":"computer.drag",` + second + `}`}, nil, "", "execution_failed"},
		{"scrolling there", []string{`{"type":"computer.move",` + second + `}`, `{"type":"computer.scroll","dy":3}`}, nil, "", "execution_failed"},
		{"a button held there", []string{`{"type":"computer.move",` + second + `}`, `{"type":"computer.hold","button":"left"}`}, nil, "", "execution_failed"},
		{"a button held on the way", []string{`{"type":"computer.hold","button":"left"}`, `{"type":"computer.move",` + second + `}`}, nil, "left+1@100,100", "execution_failed"},
		{"a little further", []string{`{"type":"computer.move",` + second + `}`, `{"type":"computer.move","x":{"relative":5},"y":{"relative":5}}`}, nil, "", "execution_failed"},
	} {
		d := &desk{x: 100, y: 100}
		e := executor(d)
		e.Frame = func(time.Time) Frame { return s.frame }
		e.Thumb = func(_ time.Time, x, y float64) (uint32, bool) {
			if !s.frame.InStrip(x, y) {
				return 0, false
			}
			id, _ := s.thumbAt(s.frame, y)
			return id, true
		}
		var turns []uint32
		e.Turn = func(id uint32) error { turns = append(turns, id); return nil }
		var err error
		for i, raw := range c.raw {
			if err = e.Run(context.Background(), command(t, raw)); err != nil && i < len(c.raw)-1 {
				t.Errorf("%s: %s came to %v", c.name, raw, err)
			}
		}
		code := ""
		if ce, _ := err.(*CommandError); ce != nil {
			code = ce.Code
		} else if err != nil {
			code = err.Error()
		}
		if got := d.take(); got != c.did || code != c.code || !slices.Equal(turns, c.turns) {
			t.Errorf("%s: did %q, turned to %v and came to %q", c.name, got, turns, code)
		}
		if d.moves > 0 && c.did == "" {
			t.Errorf("%s: the Mac's own pointer moved", c.name)
		}
	}
}

// told is everything that was said of the result of id.
func (p *play) told(id string) map[string]any {
	p.result(id)
	for _, v := range p.wire.all("computer.command.results") {
		for _, r := range v["results"].([]any) {
			if r := r.(map[string]any); r["command_id"] == id {
				return r
			}
		}
	}
	return nil
}

// besides is what the picture was last begun with.
func (p *play) besides() (Frame, []Thumb) {
	defer p.box.lock()()
	return p.box.frame, p.box.beside
}

// sees is what the next picture says of the displays: which is shown, which
// has the pointer.
func (p *play) sees() []byte {
	p.wire.mu.Lock()
	p.wire.video = ""
	p.wire.mu.Unlock()
	p.Picture(slices.Concat(sps, pps, idr), true, p.clock())
	_, said := units(p.T, []byte(p.shown()))
	for _, s := range said {
		if bytes.HasPrefix(s, sviewID[:]) {
			return s[16:18]
		}
	}
	return nil
}

// The model goes from one display to another by itself, and on with what it
// was doing.
func TestAnotherDisplayByItsSmallPicture(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	if b := p.last("offer").Body; !strings.Contains(b, "2=(1920,0,2920,2000) SIZE=12.8") {
		t.Errorf("offered %s", b)
	}
	if f, b := p.besides(); f.W != 1280 || f.Side != 128 || len(b) != 2 || !b[0].On || b[1].On {
		t.Errorf("begun as %+v with %+v", f, b)
	}
	p.Do(Order{Do: "text", Text: "open Notes"})
	if got := p.sees(); !bytes.Equal(got, []byte{1, 1}) {
		t.Errorf("the picture says %v", got)
	}
	words := p.wire.texts()
	p.box.takes(nil)
	old := p.clock()
	p.pass(time.Second)
	ids := p.model(`{"type":"computer.move","x":1200,"y":120}`, `{"type":"computer.click"}`)
	for _, id := range ids {
		if r := p.told(id); r["status"] != "succeeded" || r["timestamp"] != nil {
			t.Errorf("told %v", r)
		}
	}
	if s := p.box.shots(); len(s) != 2 || s[1].X != 1920 {
		t.Fatalf("shows %v", s)
	}
	if f, b := p.besides(); f.W != 768 || f.H != 1280 || len(b) != 2 || b[0].On || !b[1].On {
		t.Errorf("begun as %+v with %+v", f, b)
	}
	if got := p.sees(); !bytes.Equal(got, []byte{2, 1}) {
		t.Errorf("the picture says %v", got)
	}
	if got := p.box.take(); strings.Contains(got, "@") {
		t.Errorf("did %q", got)
	}
	if got := p.wire.texts(); got != words {
		t.Errorf("told %q of what it did itself", got)
	}
	// a point of the picture before is another place now; a key is a key
	ids = p.modelAt(old, `{"type":"computer.click"}`, `{"type":"computer.scroll","delta_y":100}`, `{"type":"computer.hold","button":"left"}`,
		`{"type":"computer.click","x":576,"y":328}`, `{"type":"computer.press","key":"return"}`)
	for i, want := range []string{tooOld, tooOld, tooOld, tooOld, "succeeded"} {
		if a := p.result(ids[i]); a != want {
			t.Errorf("told %s of %d", a, i)
		}
	}
	if got := p.box.take(); strings.Contains(got, "@") {
		t.Errorf("did %q for the picture before", got)
	}
	ids = p.model(`{"type":"computer.click","x":320,"y":640}`)
	if a, got := p.result(ids[0]), p.box.take(); a != "succeeded" || !strings.HasSuffix(got, "left+1@2420,1000 left-1@2420,1000") {
		t.Errorf("told %s, did %q", a, got)
	}
	p.state(Working)
	// back, and to one that is gone by then
	ids = p.model(`{"type":"computer.click","x":700,"y":20}`)
	if a, s := p.told(ids[0]), p.box.shots(); a["status"] != "succeeded" || s[len(s)-1].X != 0 {
		t.Errorf("told %v, shows %v", a, s)
	}
	p.box.arrange(builtIn, left)
	ids = p.model(`{"type":"computer.click","x":1200,"y":120}`)
	if a, s := p.result(ids[0]), p.box.shots(); a != "execution_failed" || s[len(s)-1].X != 0 {
		t.Errorf("told %s, shows %v", a, s)
	}
}

// The display the user chose is all that is shown, and that there are others
// isn't said.
func TestOnlyTheDisplayChosen(t *testing.T) {
	p := started(t, Config{Speed: Fast, Display: 2})
	if b := p.last("offer").Body; strings.Contains(b, "thumbnail") || !strings.Contains(b, "which is 640 by 1280.") {
		t.Errorf("offered %s", b)
	}
	if f, b := p.besides(); f.Side != 0 || b != nil {
		t.Errorf("begun as %+v with %+v", f, b)
	}
	p.Do(Order{Do: "text", Text: "open Notes"})
	if got := p.sees(); got != nil {
		t.Errorf("the picture says %v", got)
	}
	ids := p.model(`{"type":"computer.click","x":639,"y":20}`)
	if a, s := p.told(ids[0]), p.box.shots(); a["status"] != "succeeded" || a["timestamp"] == nil || len(s) != 1 {
		t.Errorf("told %v, shows %v", a, s)
	}
	// all of them, from here on
	p.Do(Order{Do: "display"})
	p.until("beside it", func() bool { f, _ := p.besides(); return f.Side > 0 })
	p.until("told", func() bool { return strings.Contains(p.wire.texts(), "2=(1920,0,2920,2000)") })
	if s := p.box.shots(); s[len(s)-1].X != 1920 {
		t.Errorf("shows %v", s)
	}
}

// A display that isn't shown now is in the strip, so its being elsewhere, or
// gone, is a change of the picture too.
func TestAnotherOfThemMoves(t *testing.T) {
	p := started(t, Config{})
	o := beside
	o.X = -1000
	p.box.arrange(builtIn, o)
	p.Arranged()
	if s := p.box.shots(); len(s) != 2 || s[1].X != 0 {
		t.Errorf("shows %v", s)
	}
	p.box.arrange(builtIn)
	p.Arranged()
	if f, b := p.besides(); f.Side != 0 || b != nil {
		t.Errorf("begun as %+v with %+v", f, b)
	}
	p.Do(Order{Do: "text", Text: "go"})
	if s := p.wire.texts(); !strings.Contains(s, "which is 1280 by 720.") {
		t.Errorf("told %q", s)
	}
}

// Where the model had its pointer in the strip is forgotten once the user has
// used the mouse: its next click is where that is.
func TestUserAfterAMoveOntoASmallPicture(t *testing.T) {
	p := started(t, Config{Speed: Fast})
	p.Do(Order{Do: "text", Text: "go"})
	p.result(p.model(`{"type":"computer.move","x":1200,"y":120}`)[0])
	p.Input(UserInput{Kind: UserClicked, X: 30, Y: 40})
	p.state(Yielding)
	p.pass(5 * time.Second)
	p.box.take()
	id := p.model(`{"type":"computer.click"}`)[0]
	if a, got := p.result(id), p.box.take(); a != "succeeded" || !strings.Contains(got, "left+1@") || len(p.box.shots()) != 1 {
		t.Errorf("told %s, did %q, shows %v", a, got, p.box.shots())
	}
}

// What is taken closer has the strip too, as much larger.
func TestInspectWithTheStrip(t *testing.T) {
	p := newPlay(t)
	p.wait = time.Hour
	big, other := builtIn, beside
	big.Pixels, other.Pixels = 2, 2
	p.box.arrange(big, other)
	p.box.takes(func(b []byte, key bool, _ time.Time) { p.Picture(b, key, p.clock()) })
	closer := make(chan Frame, 4)
	p.box.closer = func(f Frame) ([]byte, time.Time, error) {
		closer <- f
		return slices.Concat(sps, pps, idr), p.clock(), nil
	}
	p.Do(Order{Do: "start", Config: &Config{Speed: Fast}})
	p.until("offered", func() bool { return p.last("offer").Body != "" })
	p.Do(Order{Do: "answer", Status: 201, Body: `{"transport":{"sdp":"v=0 answer"}}`})
	p.until("answered", p.wire.answered)
	p.wire.on.Message([]byte(`{"type":"session.created"}`))
	p.state(Ready)
	p.Do(Order{Do: "text", Text: "read it"})
	p.wire.mu.Lock()
	p.wire.video = ""
	p.wire.mu.Unlock()
	before := p.clock()
	p.pass(100 * time.Millisecond)
	id := p.model(`{"type":"computer.inspect"}`)[0]
	p.until("shown closer", func() bool { return p.shown() != "" })
	<-closer
	_, said := units(t, []byte(p.shown()))
	if len(said) != 2 || !bytes.HasPrefix(said[1], sviewID[:]) {
		t.Errorf("it says % x", said)
	}
	f, _ := InspectFor(big, FrameBeside(big.Rect))
	p.box.desk.mu.Lock()
	b := p.box.besideCloser
	p.box.desk.mu.Unlock()
	if f.Side <= strip || f.W > inspectSide || len(b) != 2 || b[0].X < f.W-f.Side || b[1].Y+b[1].H > f.H {
		t.Errorf("%+v with %+v", f, b)
	}
	at := p.clock()
	p.pass(100 * time.Millisecond)
	p.has(at)
	if got := p.result(id); got != "succeeded" {
		t.Fatalf("came to %s", got)
	}
	// a point of the closer one's strip is that display
	id = p.modelAt(at, `{"type":"computer.click","x":`+num(b[1].X+b[1].W/2)+`,"y":`+num(b[1].Y+4)+`}`)[0]
	if a, s := p.told(id), p.box.shots(); a["status"] != "succeeded" || s[len(s)-1].X != 1920 {
		t.Errorf("told %v, shows %v", a, s)
	}
	// the closer one was of the display before, and is what no point is of now
	if f := p.frameAt(p.clock()); f.Display.X != 1920 || f.W != 768 {
		t.Errorf("a point is read as of %+v", f)
	}
	// asked for along with the click, so before either closer one was seen
	p.modelAt(before, `{"type":"computer.inspect"}`)
	select {
	case f := <-closer:
		if f.Display.X != 1920 {
			t.Errorf("shown closer is %+v", f)
		}
	case <-time.After(5 * time.Second):
		t.Error("the closer one of the display before was taken for this one's")
	}
}

func num(n int) string { b, _ := json.Marshal(n); return string(b) }
